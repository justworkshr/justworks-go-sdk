package justworks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateMetadataUnknownZeroAndOverflow(t *testing.T) {
	now := time.Unix(1794225600, 0)
	for _, raw := range []string{"", "-1", "nope", "9223372036854775808", "1.5", "+1"} {
		h := http.Header{"X-Ratelimit-Limit": {raw}, "X-Ratelimit-Remaining": {raw}, "X-Ratelimit-Reset": {raw}}
		m := ParseRateLimit(h, now)
		if m.Limit != nil || m.Remaining != nil || m.Reset != nil {
			t.Fatalf("invalid interpreted as known: %q", raw)
		}
	}
	h := http.Header{}
	h.Set("X-RateLimit-Limit", "50")
	h.Set("X-RateLimit-Remaining", "0")
	h.Set("X-RateLimit-Reset", strconv.FormatInt(now.Add(-time.Minute).Unix(), 10))
	h.Set("Retry-After", now.Add(time.Minute).UTC().Format(http.TimeFormat))
	m := ParseRateLimit(h, now)
	if m.Limit == nil || *m.Limit != 50 || m.Remaining == nil || *m.Remaining != 0 || m.Reset == nil || !m.Reset.Before(now) || m.RetryAfter == nil || *m.RetryAfter != time.Minute {
		t.Fatal("lost typed metadata")
	}
	h.Add("X-RateLimit-Limit", "51")
	if ParseRateLimit(h, now).Limit != nil {
		t.Fatal("ambiguous duplicate header")
	}
	for _, raw := range []string{"9223372036854775808", "999999999999999999999999999999999999999999"} {
		d, ok := parseRetryAfter(raw, now)
		if !ok || d != time.Duration(1<<63-1) {
			t.Fatal("overflow must fail closed")
		}
	}
	h.Set("X-RateLimit-Reset", "9223372036854775807")
	if ParseRateLimit(h, now).Reset != nil {
		t.Fatal("unrepresentable reset accepted")
	}
}
func TestTypedMetadataOnSuccessErrorsAndHooks(t *testing.T) {
	for _, status := range []int{200, 429} {
		var events []RequestEvent
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-RateLimit-Limit", "123")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{}`))
		}, WithRetryPolicy(RetryPolicy{}), WithRequestHook(func(e RequestEvent) { events = append(events, e) }))
		result, err := c.Company.Get(context.Background())
		var m RateLimitMetadata
		if status == 200 {
			if err != nil {
				t.Fatal(err)
			}
			m = result.RateLimit
		} else {
			var api *APIError
			var limited *RateLimitError
			if !errors.As(err, &api) || !errors.As(err, &limited) {
				t.Fatal("missing typed rate error")
			}
			m = api.RateLimit
		}
		if m.Limit == nil || *m.Limit != 123 || len(events) != 1 || events[0].RateLimit.Remaining == nil || events[0].Operation != "company.get" || events[0].Attempt != 0 {
			t.Fatal("metadata not exposed")
		}
	}
}
func TestRetryAfterMinimumIgnoresBackoffCap(t *testing.T) {
	var n atomic.Int32
	var first time.Time
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			first = time.Now()
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		if time.Since(first) < time.Second {
			t.Error("retried early")
		}
		_, _ = w.Write([]byte(`{}`))
	}, WithRetryPolicy(RetryPolicy{1, time.Millisecond, 2 * time.Millisecond, 3 * time.Second}))
	if _, err := c.Company.Get(context.Background()); err != nil || n.Load() != 2 {
		t.Fatal("valid minimum inside budget must wait", err)
	}
}
func TestRetryAfterOverflowBudgetDeadlineAndNoUnsafeReplay(t *testing.T) {
	for _, header := range []string{"9223372036854775808", "99999999999999999999999999999999", "2"} {
		var n atomic.Int32
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			n.Add(1)
			w.Header().Set("Retry-After", header)
			w.WriteHeader(429)
		}, WithRetryPolicy(RetryPolicy{2, time.Millisecond, time.Second, time.Second}))
		_, err := c.Company.Get(context.Background())
		var limited *RateLimitError
		if !errors.As(err, &limited) || limited.APIError.RateLimit.RetryAfter == nil || n.Load() != 1 {
			t.Fatal("unserviceable minimum replayed", err)
		}
	}
	var n atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(429)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Company.Get(ctx)
	var limited *RateLimitError
	if !errors.As(err, &limited) || !errors.Is(err, context.DeadlineExceeded) || n.Load() != 1 || time.Since(start) > 20*time.Millisecond {
		t.Fatal("deadline must return immediately with metadata", err)
	}
	for _, method := range []string{"POST", "PATCH", "PUT", "DELETE"} {
		before := n.Load()
		_, err = c.Request(context.Background(), method, "/v1/company", nil, nil)
		if err == nil || n.Load() != before+1 {
			t.Fatal("unsafe replay")
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(429)
	}))
	defer s.Close()
	o, err := NewOAuthClient(appConfig(s.URL))
	if err != nil {
		t.Fatal(err)
	}
	before := n.Load()
	_, err = o.Refresh(context.Background(), "synthetic-refresh")
	if err == nil || n.Load() != before+1 {
		t.Fatal("refresh replayed")
	}
	before = n.Load()
	err = o.Revoke(context.Background(), "synthetic-token")
	if err == nil || n.Load() != before+1 {
		t.Fatal("revoke replayed")
	}
	p, err := o.Authorize("https://partner.example/callback")
	if err != nil {
		t.Fatal(err)
	}
	before = n.Load()
	_, err = o.ExchangeCallback(context.Background(), p, "https://partner.example/callback?state="+p.State+"&code=synthetic-code")
	if err == nil || n.Load() != before+1 {
		t.Fatal("exchange replayed")
	}
}
func TestSharedCoordinatorConcurrencyCancellationAndMetadata(t *testing.T) {
	coordinator, err := NewSharedCoordinator(1)
	if err != nil {
		t.Fatal(err)
	}
	release, err := coordinator.Acquire(context.Background(), "shared-app")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = coordinator.Acquire(ctx, "shared-app"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	other, err := coordinator.Acquire(context.Background(), "other-confirmed-scope")
	if err != nil {
		t.Fatal(err)
	}
	other(ResponseObservation{})
	after := 100 * time.Millisecond
	release(ResponseObservation{StatusCode: 429, RateLimit: RateLimitMetadata{RetryAfter: &after}})
	release(ResponseObservation{}) // idempotent completion
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err = coordinator.Acquire(ctx, "shared-app"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("shared minimum ignored")
	}
	stale := time.Now().Add(-time.Second)
	zero := int64(0)
	r, err := coordinator.Acquire(context.Background(), "stale")
	if err != nil {
		t.Fatal(err)
	}
	r(ResponseObservation{RateLimit: RateLimitMetadata{Remaining: &zero, Reset: &stale}})
	r, err = coordinator.Acquire(context.Background(), "stale")
	if err != nil {
		t.Fatal(err)
	}
	r(ResponseObservation{})
}
func TestCoordinatorSharedAcrossClientsAndHookRetries(t *testing.T) {
	coordinator, _ := NewSharedCoordinator(1)
	var active, maxActive atomic.Int32
	var mu sync.Mutex
	var events []RequestEvent
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := active.Add(1)
		defer active.Add(-1)
		for old := maxActive.Load(); current > old && !maxActive.CompareAndSwap(old, current); old = maxActive.Load() {
		}
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer s.Close()
	options := []Option{WithRequestCoordinator("confirmed-shared-app", coordinator), WithRequestHook(func(e RequestEvent) { mu.Lock(); defer mu.Unlock(); events = append(events, e) })}
	a, _ := New(Config{BaseURL: s.URL, AccessToken: "synthetic-a"}, options...)
	b, _ := New(Config{BaseURL: s.URL, AccessToken: "synthetic-b"}, options...)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Go(func() {
			if _, err := a.Company.Get(context.Background()); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := b.Company.Get(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if maxActive.Load() != 1 || len(events) != 12 {
		t.Fatal("budget not shared across clients")
	}
}

func TestSharedRateLimitVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/rate-limit-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Now   int64 `json:"now_unix"`
		Cases []struct {
			Name     string
			Headers  map[string]string
			Expected struct {
				Limit, Remaining, Reset *int64
				Retry                   *int64 `json:"retry_after_seconds"`
				Unserviceable           bool   `json:"retry_after_unserviceable"`
			}
		}
	}
	if err = json.Unmarshal(raw, &bundle); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range bundle.Cases {
		t.Run(fixture.Name, func(t *testing.T) {
			h := http.Header{}
			for name, value := range fixture.Headers {
				h[name] = []string{value}
			}
			got := ParseRateLimit(h, time.Unix(bundle.Now, 0))
			expected := fixture.Expected
			same := func(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
			if !same(got.Limit, expected.Limit) || !same(got.Remaining, expected.Remaining) {
				t.Fatal("limit/remaining mismatch")
			}
			if expected.Reset != nil {
				if got.Reset == nil || got.Reset.Unix() != *expected.Reset {
					t.Fatal("reset mismatch")
				}
			} else if got.Reset != nil {
				t.Fatal("unexpected reset")
			}
			if expected.Unserviceable {
				if got.RetryAfter == nil || *got.RetryAfter != time.Duration(1<<63-1) {
					t.Fatal("oversized delay did not fail closed")
				}
			} else if expected.Retry == nil {
				if got.RetryAfter != nil {
					t.Fatal("unexpected retry")
				}
			} else if got.RetryAfter == nil || *got.RetryAfter != time.Duration(*expected.Retry)*time.Second {
				t.Fatal("retry mismatch")
			}
		})
	}
}

func TestRetryWaitCancellationAndHookAttempts(t *testing.T) {
	first := make(chan struct{}, 1)
	var n atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(429)
	}, WithRequestHook(func(RequestEvent) { first <- struct{}{} }))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := c.Company.Get(ctx); done <- err }()
	<-first
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || n.Load() != 1 {
			t.Fatal("wait not canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("retry wait hung")
	}
	var events []RequestEvent
	n.Store(0)
	c = testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}, WithRetryPolicy(RetryPolicy{1, time.Millisecond, time.Millisecond, time.Second}), WithRequestHook(func(e RequestEvent) { events = append(events, e) }))
	if _, err := c.Company.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Attempt != 0 || events[0].StatusCode != 429 || events[1].Attempt != 1 || events[1].StatusCode != 200 {
		t.Fatal("retry attempts not observed")
	}
}

func TestServiceUnavailableRetryAfterBeyondBudgetRetainsRateError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "120"); w.WriteHeader(503) })
	_, err := c.Company.Get(context.Background())
	var limited *RateLimitError
	if !errors.As(err, &limited) || limited.APIError.StatusCode != 503 || limited.APIError.RateLimit.RetryAfter == nil {
		t.Fatal("unserviceable server minimum lost", err)
	}
}
