// Package justworks provides a typed, context-aware Justworks Public API client.
package justworks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"time"
)

// Version is the SDK version, independent of the pinned public APIVersion.
const Version = "1.1.0"

// Response pairs typed data with a copy of the server's response metadata.
type Response[T any] struct {
	Data       T
	StatusCode int
	Header     http.Header
	RequestID  string
	RateLimit  RateLimitMetadata
}

// TokenProvider supplies a bare bearer token for one company. Implementations
// must support concurrent calls and own expiry, refresh and durable persistence.
type TokenProvider interface {
	Token(context.Context) (string, error)
}

// TokenProviderFunc adapts a function to TokenProvider.
type TokenProviderFunc func(context.Context) (string, error)

func (f TokenProviderFunc) Token(ctx context.Context) (string, error) { return f(ctx) }

// Option configures a Client at construction time.
type Option func(*Client) error

// Client is a reusable Justworks Public API client. Once constructed, its
// resource services may be used concurrently. Do not replace service fields.
// Injected transports, token providers, stores and callbacks must also be safe
// for concurrent use. CloseIdleConnections releases idle transport connections.
type Client struct {
	config           Config
	http             *http.Client
	store            TokenStore
	storeOnce        sync.Once
	coordinator      RequestCoordinator
	budgetScope      string
	observe          func(RequestEvent)
	provider         TokenProvider
	browser          func(context.Context, string) error
	announce         func(string)
	retry            RetryPolicy
	maxResponseBytes int64
	Benefits         *BenefitsService
	Webhooks         *WebhooksService
	Company          *CompanyService
	Members          *MembersService
	Payrolls         *PayrollsService
	Paystubs         *PaystubsService
	Deductions       *DeductionsService
	Subscriptions    *SubscriptionsService
	TimeOff          *TimeOffService
	OAuth            *OAuthService
}

// New constructs a client without making network requests or opening a browser.
// It uses only the supplied Config; JUSTWORKS_* environment variables are ignored.
// Managed OAuth consent is deferred until the first authenticated resource call.
func New(config Config, options ...Option) (*Client, error) {
	cfg, err := normalizeConfig(config)
	if err != nil {
		return nil, err
	}
	c := &Client{config: cfg, http: &http.Client{Timeout: 30 * time.Second}, retry: defaultRetry(), maxResponseBytes: 16 << 20, browser: openBrowser, announce: defaultAnnounce}
	for _, opt := range options {
		if opt == nil {
			return nil, &ConfigurationError{"Client option must not be nil"}
		}
		if err := opt(c); err != nil {
			return nil, err
		}
	}
	if c.provider != nil && (cfg.APIKey != "" || cfg.AccessToken != "" || cfg.RefreshToken != "" || cfg.ClientID != "" || cfg.ClientSecret != "") {
		return nil, &ConfigurationError{"Token provider must be the only credential source"}
	}
	if c.provider != nil && c.store != nil {
		return nil, &ConfigurationError{"Token provider owns storage; do not supply a token store"}
	}
	clone := *c.http
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http = &clone
	c.Benefits = &BenefitsService{c}
	c.Webhooks = &WebhooksService{c}
	c.Company = &CompanyService{c}
	c.Members = &MembersService{c}
	c.Payrolls = &PayrollsService{c}
	c.Paystubs = &PaystubsService{c}
	c.Deductions = &DeductionsService{c}
	c.Subscriptions = &SubscriptionsService{c}
	c.TimeOff = &TimeOffService{c}
	c.OAuth = &OAuthService{c}
	return c, nil
}

// FromEnv explicitly opts into JUSTWORKS_* environment configuration.
// Use New with a Config when your application supplies its own settings.
func FromEnv(options ...Option) (*Client, error) {
	cfg, err := ConfigFromEnv()
	if err != nil {
		return nil, err
	}
	return New(cfg, options...)
}

// WithHTTPClient preserves the supplied transport and timeout. Redirects remain
// disabled on the SDK's private copy; the caller's client is not mutated.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) error {
		if h == nil {
			return &ConfigurationError{"HTTP client must not be nil"}
		}
		c.http = h
		return nil
	}
}

// WithTokenProvider delegates authentication to the caller and bypasses managed
// consent and storage. It is exclusive of other credentials and token stores.
func WithTokenProvider(p TokenProvider) Option {
	return func(c *Client) error {
		if p == nil {
			return &ConfigurationError{"Token provider must not be nil"}
		}
		c.provider = p
		return nil
	}
}

// WithTokenStore replaces the default platform credential store.
func WithTokenStore(s TokenStore) Option {
	return func(c *Client) error {
		if s == nil {
			return &ConfigurationError{"Token store must not be nil"}
		}
		c.store = s
		return nil
	}
}

// WithBrowser replaces the browser opener. Use WithBrowserContext when the
// opener can block, so it can honor cancellation.
func WithBrowser(f func(string) error) Option {
	return func(c *Client) error {
		if f == nil {
			return &ConfigurationError{"Browser function must not be nil"}
		}
		c.browser = func(_ context.Context, raw string) error { return f(raw) }
		return nil
	}
}

// WithBrowserContext allows an injected opener to honor login cancellation.
func WithBrowserContext(f func(context.Context, string) error) Option {
	return func(c *Client) error {
		if f == nil {
			return &ConfigurationError{"Browser function must not be nil"}
		}
		c.browser = f
		return nil
	}
}

// WithAnnounce routes consent instructions to f. The default writes to stderr;
// nil suppresses instructions. Messages include the sensitive authorization URL.
func WithAnnounce(f func(string)) Option { return func(c *Client) error { c.announce = f; return nil } }

// WithRetryPolicy configures bounded retries of eligible GET failures. The zero
// policy disables retries. Other methods and token exchanges are never replayed.
func WithRetryPolicy(p RetryPolicy) Option {
	return func(c *Client) error {
		if p.MaxRetries < 0 || p.MaxRetries > 10 || p.InitialDelay < 0 || p.MaxDelay < 0 || p.RetryBudget < 0 {
			return &ConfigurationError{"Invalid retry limits"}
		}
		c.retry = p
		return nil
	}
}

// WithMaxResponseBytes bounds in-memory response buffering (default 16 MiB).
func WithMaxResponseBytes(n int64) Option {
	return func(c *Client) error {
		if n <= 0 || n == 1<<63-1 {
			return &ConfigurationError{"Response limit is out of range"}
		}
		c.maxResponseBytes = n
		return nil
	}
}

// CloseIdleConnections closes idle connections; it does not cancel active calls.
// Clients sharing an injected transport also share its idle connection pool.
func (c *Client) CloseIdleConnections() { c.http.CloseIdleConnections() }

func call[T any](ctx context.Context, c *Client, method, path string, query url.Values, body any, authenticated, binary bool, statuses []int) (*Response[T], error) {
	data, status, header, err := c.send(ctx, method, path, query, body, authenticated)
	if err != nil {
		return nil, err
	}
	found := false
	for _, s := range statuses {
		if s == status {
			found = true
		}
	}
	if !found {
		return nil, &ResponseError{"Successful HTTP status is not in the pinned contract"}
	}
	out := &Response[T]{StatusCode: status, Header: header, RequestID: header.Get("X-Request-ID"), RateLimit: ParseRateLimit(header, time.Now())}
	if binary {
		*any(&out.Data).(*[]byte) = data
		return out, nil
	}
	if _, void := any(out.Data).(struct{}); void {
		return out, nil
	}
	if status == http.StatusNoContent {
		return out, nil
	}
	if len(data) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return nil, &ResponseError{"Expected a JSON response"}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&out.Data); err != nil {
		return nil, &ResponseError{"Response does not match the pinned public contract"}
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return nil, &ResponseError{"Invalid trailing response JSON"}
	}
	return out, nil
}

// Request is a JSON escape hatch for relative /v1/ resource paths. It applies
// the same auth, read retries and errors, and returns raw JSON deliberately.
func (c *Client) Request(ctx context.Context, method, path string, query url.Values, body any) (*Response[json.RawMessage], error) {
	return call[json.RawMessage](ctx, c, method, path, query, body, true, false, []int{200, 201, 202, 204})
}
func (c *Client) send(ctx context.Context, method, path string, query url.Values, body any, authenticated bool) ([]byte, int, http.Header, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, nil, err
	}
	method = strings.ToUpper(method)
	parsed, e := url.Parse(path)
	if e != nil || parsed.IsAbs() || parsed.Host != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, 0, nil, &ConfigurationError{"Use a relative API path and query parameters separately"}
	}
	decoded, e := url.PathUnescape(parsed.Path)
	if e != nil {
		return nil, 0, nil, &ConfigurationError{"Invalid API path"}
	}
	for _, part := range strings.Split(strings.ReplaceAll(decoded, "\\", "/"), "/") {
		if part == ".." || part == "." {
			return nil, 0, nil, &ConfigurationError{"API path must not contain traversal"}
		}
	}
	allowed := strings.HasPrefix(path, "/v1/") || (!authenticated && (path == "/oauth/token" || strings.HasPrefix(path, "/images/oauth/applications/")))
	if !allowed {
		return nil, 0, nil, &ConfigurationError{"Unsupported API path"}
	}
	endpoint := c.config.BaseURL + path
	if path == "/oauth/token" {
		endpoint = c.config.TokenURL
	}
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var content []byte
	contentType := "application/json"
	if form, ok := body.(url.Values); ok {
		content = []byte(form.Encode())
		contentType = "application/x-www-form-urlencoded"
	} else if body != nil {
		content, e = json.Marshal(body)
		if e != nil {
			return nil, 0, nil, &ConfigurationError{"Cannot serialize request body"}
		}
	}
	credential := ""
	if authenticated {
		if c.config.APIKey != "" {
			if method != "GET" {
				return nil, 0, nil, &OAuthRequiredError{"API keys support GET only; use the OAuth app issued for write scopes"}
			}
			credential = c.config.APIKey
		} else {
			credential, e = c.accessToken(ctx)
			if e != nil {
				return nil, 0, nil, e
			}
		}
	}
	start := time.Now()
	retryDeadline := start.Add(c.retry.RetryBudget)
	var stopRetry func(error) ([]byte, int, http.Header, error)
	for attempt := 0; ; attempt++ {
		if attempt > 0 && (ctx.Err() != nil || !time.Now().Before(retryDeadline)) {
			return stopRetry(ctx.Err())
		}
		req, e := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(content))
		if e != nil {
			return nil, 0, nil, &ConfigurationError{"Cannot construct API request"}
		}
		// net/http must not retry an ambiguous write on a reused connection.
		if method != "GET" {
			req.GetBody = nil
		}
		req.Header.Set("Accept", "application/json")
		if strings.HasPrefix(path, "/images/oauth/applications/") {
			req.Header.Set("Accept", "image/*")
		}
		req.Header.Set("User-Agent", "justworks-go-sdk/"+Version)
		if body != nil {
			req.Header.Set("Content-Type", contentType)
		}
		if authenticated {
			if c.config.APIKey != "" {
				req.Header.Set("X-API-Key", credential)
			} else {
				req.Header.Set("Authorization", "Bearer "+credential)
			}
		}
		var release func(ResponseObservation)
		if c.coordinator != nil {
			acquireCtx := ctx
			cancel := func() {}
			if attempt > 0 {
				acquireCtx, cancel = context.WithDeadline(ctx, retryDeadline)
			}
			release, e = c.coordinator.Acquire(acquireCtx, c.budgetScope)
			acquireErr := acquireCtx.Err()
			cancel()
			if attempt > 0 && (acquireErr != nil || ctx.Err() != nil || !time.Now().Before(retryDeadline)) {
				if release != nil {
					release(ResponseObservation{})
				}
				return stopRetry(ctx.Err())
			}
			if e != nil {
				return nil, 0, nil, e
			}
			if release == nil {
				return nil, 0, nil, &ConfigurationError{"Coordinator must return a release function"}
			}
		}
		exchangeStart := time.Now()
		resp, requestErr := c.http.Do(req)
		var payload []byte
		var headers http.Header
		status := 0
		if resp != nil {
			status = resp.StatusCode
			headers = resp.Header.Clone()
			payload, e = io.ReadAll(io.LimitReader(resp.Body, c.maxResponseBytes+1))
			resp.Body.Close()
			if e != nil {
				requestErr = e
			}
		}
		metadata := ParseRateLimit(headers, time.Now())
		observation := ResponseObservation{StatusCode: status, RateLimit: metadata}
		if release != nil {
			release(observation)
		}
		if c.observe != nil {
			c.observe(RequestEvent{Method: method, Operation: operationName(method, path), StatusCode: status, Duration: time.Since(exchangeStart), Attempt: attempt, RequestID: headers.Get("X-Request-ID"), RateLimit: metadata})
		}
		if int64(len(payload)) > c.maxResponseBytes {
			return nil, status, headers, &ResponseError{"Response exceeds configured size limit"}
		}
		eligible := requestErr != nil || status == 408 || status == 429 || status == 500 || status == 502 || status == 503 || status == 504
		delay := retryDelay(c.retry, attempt)
		if metadata.RetryAfter != nil {
			delay = max(delay, *metadata.RetryAfter)
		}
		remaining := c.retry.RetryBudget - time.Since(start)
		if method != "GET" || !eligible || attempt >= c.retry.MaxRetries || remaining <= 0 || delay >= remaining {
			if requestErr != nil {
				if ctx.Err() != nil {
					return nil, 0, nil, ctx.Err()
				}
				return nil, 0, nil, &TransportError{requestErr}
			}
			if status < 200 || status >= 300 {
				api := apiError(status, headers, payload)
				if status == http.StatusTooManyRequests || (method == "GET" && metadata.RetryAfter != nil && (remaining <= 0 || delay >= remaining)) {
					return nil, status, headers, &RateLimitError{APIError: api}
				}
				return nil, status, headers, api
			}
			return payload, status, headers, nil
		}
		if deadline, ok := ctx.Deadline(); ok && metadata.RetryAfter != nil && delay >= time.Until(deadline) {
			api := apiError(status, headers, payload)
			return nil, status, headers, &RateLimitError{APIError: api, cause: context.DeadlineExceeded}
		}
		// Capture only the preceding error/metadata, not its response body. Retry
		// queueing shares the budget, but a started exchange keeps the caller's
		// context and the normal HTTP timeout.
		if requestErr != nil {
			stopRetry = func(cause error) ([]byte, int, http.Header, error) {
				return nil, 0, nil, &TransportError{errors.Join(requestErr, cause)}
			}
		} else {
			api := apiError(status, headers, payload)
			stopRetry = func(cause error) ([]byte, int, http.Header, error) {
				return nil, status, headers, &RateLimitError{APIError: api, cause: cause}
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return stopRetry(ctx.Err())
		case <-timer.C:
		}
	}
}

// Saturate before multiplying durations: large caller-supplied policies must
// never overflow into negative delays and turn backoff into a tight retry loop.
func retryDelay(p RetryPolicy, attempt int) time.Duration {
	delay := min(p.InitialDelay, p.MaxDelay)
	for range attempt {
		if delay > p.MaxDelay/2 {
			delay = p.MaxDelay
			break
		}
		delay *= 2
	}
	return delay/2 + time.Duration(rand.Int64N(int64(delay-delay/2)+1))
}
func apiError(status int, header http.Header, data []byte) *APIError {
	var body struct {
		Error       string `json:"error"`
		Reason      any    `json:"reason"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(data, &body)
	if body.Reason == nil && body.Description != "" {
		body.Reason = body.Description
	}
	return &APIError{StatusCode: status, RequestID: header.Get("X-Request-ID"), Header: header.Clone(), Code: body.Error, Reason: body.Reason, RetryAfter: header.Get("Retry-After"), RateLimit: ParseRateLimit(header, time.Now())}
}
func (c *Client) managedStore() TokenStore {
	c.storeOnce.Do(func() {
		if c.store == nil {
			if c.config.TokenFile != "" {
				c.store = NewFileTokenStore(c.config.TokenFile)
			} else {
				c.store = &KeyringTokenStore{}
			}
		}
	})
	return c.store
}
func replacePath(path, key, value string) string {
	return strings.ReplaceAll(path, "{"+key+"}", url.PathEscape(value))
}
func queryValues(params any) (url.Values, error) {
	values := url.Values{}
	if params == nil {
		return values, nil
	}
	v := reflect.ValueOf(params)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return values, nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil, &ConfigurationError{"Query must be a parameter struct"}
	}
	for i := 0; i < v.NumField(); i++ {
		field := v.Field(i)
		if field.Kind() == reflect.Pointer {
			if field.IsNil() {
				continue
			}
			field = field.Elem()
		}
		tag := strings.Split(v.Type().Field(i).Tag.Get("form"), ",")[0]
		if tag == "" {
			tag = strings.Split(v.Type().Field(i).Tag.Get("json"), ",")[0]
		}
		if tag == "" || tag == "-" {
			continue
		}
		var text string
		if marshaler, ok := field.Interface().(json.Marshaler); ok {
			b, e := marshaler.MarshalJSON()
			if e != nil {
				return nil, &ConfigurationError{"Invalid query value"}
			}
			if json.Unmarshal(b, &text) != nil {
				text = string(b)
			}
		} else {
			text = fmt.Sprint(field.Interface())
		}
		if tag == "limit" {
			var n int
			if _, err := fmt.Sscan(text, &n); err != nil || n < 1 || n > 100 {
				return nil, &ConfigurationError{"limit must be between 1 and 100"}
			}
		}
		values.Set(tag, text)
	}
	return values, nil
}
func formValues(body any) (url.Values, error) {
	raw, e := json.Marshal(body)
	if e != nil {
		return nil, &ConfigurationError{"Cannot serialize form"}
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil, &ConfigurationError{"Expected form object"}
	}
	v := url.Values{}
	for key, value := range m {
		switch x := value.(type) {
		case string:
			v.Set(key, x)
		case nil:
		default:
			return nil, &ConfigurationError{"Form values must be strings"}
		}
	}
	return v, nil
}
