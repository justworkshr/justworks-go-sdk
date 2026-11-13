package justworks

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RateLimitMetadata retains unknown values as nil. Reset is an absolute Unix
// timestamp; an expired reset never grants a fresh local allowance by itself.
type RateLimitMetadata struct {
	Limit, Remaining *int64
	Reset            *time.Time
	RetryAfter       *time.Duration
}

// ParseRateLimit parses response hints without assuming a quota or budget scope.
// The Response/APIError retain the original headers for explicit diagnostics.
func ParseRateLimit(h http.Header, now time.Time) RateLimitMetadata {
	integer := func(name string) *int64 {
		values := headerValues(h, name)
		if len(values) != 1 {
			return nil
		}
		s := strings.TrimSpace(values[0])
		if !decimal(s) {
			return nil
		}
		n, e := strconv.ParseInt(s, 10, 64)
		if e != nil {
			return nil
		}
		return &n
	}
	m := RateLimitMetadata{Limit: integer("X-RateLimit-Limit"), Remaining: integer("X-RateLimit-Remaining")}
	if n := integer("X-RateLimit-Reset"); n != nil && *n <= 253402300799 {
		t := time.Unix(*n, 0)
		m.Reset = &t
	}
	if values := headerValues(h, "Retry-After"); len(values) == 1 {
		if d, ok := parseRetryAfter(values[0], now); ok {
			m.RetryAfter = &d
		}
	}
	return m
}
func decimal(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
func parseRetryAfter(s string, now time.Time) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	if decimal(s) {
		n, e := strconv.ParseUint(s, 10, 64)
		if e != nil || n > uint64((1<<63-1)/int64(time.Second)) {
			return time.Duration(1<<63 - 1), true
		}
		return time.Duration(n) * time.Second, true
	}
	t, e := http.ParseTime(s)
	if e != nil {
		return 0, false
	}
	return max(0, t.Sub(now)), true
}

// RateLimitError reports a 429, or a server minimum delay that cannot fit the
// caller deadline. It unwraps APIError and, when applicable, the deadline error.
// Never print raw headers, server reasons or request bodies implicitly.
type RateLimitError struct {
	APIError *APIError
	cause    error
}

func (e *RateLimitError) Error() string {
	return "Justworks retry unavailable; inspect rate-limit metadata and retry with application coordination"
}
func (e *RateLimitError) GoString() string { return e.Error() }
func (e *RateLimitError) Unwrap() []error {
	var out []error
	if e.APIError != nil {
		out = append(out, e.APIError)
	}
	if e.cause != nil {
		out = append(out, e.cause)
	}
	return out
}

// RequestEvent contains bounded, nonsensitive SDK metadata. Attempt starts at0.
// Operation is a pinned method name, never a raw path/employee ID or URL.
type RequestEvent struct {
	Method, Operation   string
	StatusCode, Attempt int
	Duration            time.Duration
	RequestID           string
	RateLimit           RateLimitMetadata
}
type ResponseObservation struct {
	StatusCode int
	RateLimit  RateLimitMetadata
}

// RequestCoordinator owns a confirmed server budget scope. Acquire must honor
// cancellation; its release callback must be concurrency-safe and called once.
// Applications provide distributed coordination across processes when needed.
type RequestCoordinator interface {
	Acquire(context.Context, string) (func(ResponseObservation), error)
}

func WithRequestCoordinator(scope string, coordinator RequestCoordinator) Option {
	return func(c *Client) error {
		if strings.TrimSpace(scope) == "" || coordinator == nil {
			return &ConfigurationError{"Coordinator requires an explicit shared budget scope"}
		}
		c.budgetScope = scope
		c.coordinator = coordinator
		return nil
	}
}

// WithRequestHook observes exchanges synchronously. It must be concurrency-safe,
// fast and must not panic. No logging or external telemetry is enabled by default.
func WithRequestHook(hook func(RequestEvent)) Option {
	return func(c *Client) error {
		if hook == nil {
			return &ConfigurationError{"Request hook must not be nil"}
		}
		c.observe = hook
		return nil
	}
}
func operationName(method, path string) string {
	for _, op := range operations {
		if op.Method != method {
			continue
		}
		parts, want := strings.Split(path, "/"), strings.Split(op.Path, "/")
		if len(parts) != len(want) {
			continue
		}
		match := true
		for i, p := range want {
			if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
				continue
			}
			if parts[i] != p {
				match = false
				break
			}
		}
		if match {
			return op.SDKName
		}
	}
	return "custom"
}

// SharedCoordinator is an optional in-process conservative coordinator. Share
// the same instance and scope across clients using the same server allowance.
// It limits concurrency and pauses on Retry-After or an exhausted future reset.
// Without trustworthy reset hints it does not invent a refill rate. No timers,
// background requests or persistent state exist outside active Acquire calls.
type SharedCoordinator struct {
	mu            sync.Mutex
	scopes        map[string]*coordinatorScope
	maxConcurrent int
}
type coordinatorScope struct {
	active  int
	until   time.Time
	changed chan struct{}
}

func NewSharedCoordinator(maxConcurrent int) (*SharedCoordinator, error) {
	if maxConcurrent < 1 {
		return nil, &ConfigurationError{"Concurrency must be positive"}
	}
	return &SharedCoordinator{maxConcurrent: maxConcurrent, scopes: map[string]*coordinatorScope{}}, nil
}
func (s *SharedCoordinator) Acquire(ctx context.Context, scope string) (func(ResponseObservation), error) {
	if s == nil || s.maxConcurrent < 1 {
		return nil, &ConfigurationError{"Construct a coordinator with NewSharedCoordinator"}
	}
	if strings.TrimSpace(scope) == "" {
		return nil, &ConfigurationError{"Budget scope must be explicit"}
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		state := s.scopes[scope]
		if state == nil {
			state = &coordinatorScope{changed: make(chan struct{})}
			s.scopes[scope] = state
		}
		delay := time.Until(state.until)
		if state.active < s.maxConcurrent && delay <= 0 {
			state.active++
			s.mu.Unlock()
			var once sync.Once
			return func(result ResponseObservation) {
				once.Do(func() {
					s.mu.Lock()
					defer s.mu.Unlock()
					state.active--
					now := time.Now()
					until := now
					if result.RateLimit.RetryAfter != nil && result.StatusCode == 429 {
						until = now.Add(*result.RateLimit.RetryAfter)
					}
					if result.RateLimit.Remaining != nil && *result.RateLimit.Remaining == 0 && result.RateLimit.Reset != nil && result.RateLimit.Reset.After(until) {
						until = *result.RateLimit.Reset
					}
					if until.After(state.until) {
						state.until = until
					}
					close(state.changed)
					state.changed = make(chan struct{})
				})
			}, nil
		}
		changed := state.changed
		s.mu.Unlock()
		var timer *time.Timer
		var wake <-chan time.Time
		if delay > 0 {
			timer = time.NewTimer(delay)
			wake = timer.C
		}
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return nil, ctx.Err()
		case <-changed:
		case <-wake:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

var _ error = (*RateLimitError)(nil)

// Header maps supplied by frameworks may not have canonicalized their keys.
func headerValues(h http.Header, name string) []string {
	var values []string
	for key, list := range h {
		if strings.EqualFold(key, name) {
			values = append(values, list...)
		}
	}
	return values
}
