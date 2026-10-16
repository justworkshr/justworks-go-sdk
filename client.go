// Package justworks provides a typed, context-aware Justworks Public API client.
package justworks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const Version = "0.1.0-alpha.1"

// Response pairs typed data with a copy of the server's response metadata.
type Response[T any] struct {
	Data       T
	StatusCode int
	Header     http.Header
	RequestID  string
}
type TokenProvider interface {
	Token(context.Context) (string, error)
}
type TokenProviderFunc func(context.Context) (string, error)

func (f TokenProviderFunc) Token(ctx context.Context) (string, error) { return f(ctx) }

type Option func(*Client) error
type Client struct {
	config           Config
	http             *http.Client
	store            TokenStore
	provider         TokenProvider
	browser          func(context.Context, string) error
	announce         func(string)
	retry            RetryPolicy
	maxResponseBytes int64
	Company          *CompanyService
	Members          *MembersService
	Payrolls         *PayrollsService
	Paystubs         *PaystubsService
	Deductions       *DeductionsService
	Subscriptions    *SubscriptionsService
	TimeOff          *TimeOffService
	OAuth            *OAuthService
}

func New(config Config, options ...Option) (*Client, error) {
	cfg, err := normalizeConfig(config)
	if err != nil {
		return nil, err
	}
	c := &Client{config: cfg, http: &http.Client{Timeout: 30 * time.Second}, retry: defaultRetry(), maxResponseBytes: 16 << 20, browser: openBrowser, announce: defaultAnnounce}
	for _, opt := range options {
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
	if c.store == nil {
		if cfg.TokenFile != "" {
			c.store = NewFileTokenStore(cfg.TokenFile)
		} else {
			c.store = &KeyringTokenStore{}
		}
	}
	clone := *c.http
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.http = &clone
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
func WithTokenProvider(p TokenProvider) Option {
	return func(c *Client) error {
		if p == nil {
			return &ConfigurationError{"Token provider must not be nil"}
		}
		c.provider = p
		return nil
	}
}
func WithTokenStore(s TokenStore) Option {
	return func(c *Client) error {
		if s == nil {
			return &ConfigurationError{"Token store must not be nil"}
		}
		c.store = s
		return nil
	}
}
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
func WithAnnounce(f func(string)) Option { return func(c *Client) error { c.announce = f; return nil } }
func WithRetryPolicy(p RetryPolicy) Option {
	return func(c *Client) error {
		if p.MaxRetries < 0 || p.MaxRetries > 10 || p.InitialDelay < 0 || p.MaxDelay < 0 || p.RetryBudget < 0 {
			return &ConfigurationError{"Invalid retry limits"}
		}
		c.retry = p
		return nil
	}
}
func WithMaxResponseBytes(n int64) Option {
	return func(c *Client) error {
		if n <= 0 {
			return &ConfigurationError{"Response limit must be positive"}
		}
		c.maxResponseBytes = n
		return nil
	}
}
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
	out := &Response[T]{StatusCode: status, Header: header, RequestID: header.Get("X-Request-ID")}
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
	for attempt := 0; ; attempt++ {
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
		resp, requestErr := c.http.Do(req)
		var payload []byte
		var headers http.Header
		status := 0
		if resp != nil {
			status = resp.StatusCode
			headers = resp.Header.Clone()
			payload, e = io.ReadAll(io.LimitReader(resp.Body, c.maxResponseBytes+1))
			resp.Body.Close()
			if int64(len(payload)) > c.maxResponseBytes {
				return nil, status, headers, &ResponseError{"Response exceeds configured size limit"}
			}
			if e != nil {
				requestErr = e
			}
		}
		eligible := requestErr != nil || status == 408 || status == 429 || status == 500 || status == 502 || status == 503 || status == 504
		delay := min(c.retry.MaxDelay, time.Duration(float64(c.retry.InitialDelay)*float64(uint64(1)<<attempt)*(0.5+rand.Float64()/2)))
		if resp != nil {
			if after, ok := retryAfter(headers.Get("Retry-After")); ok {
				delay = max(delay, after)
			}
		}
		if method != "GET" || !eligible || attempt >= c.retry.MaxRetries || delay > c.retry.MaxDelay || time.Since(start)+delay >= c.retry.RetryBudget {
			if requestErr != nil {
				if ctx.Err() != nil {
					return nil, 0, nil, ctx.Err()
				}
				return nil, 0, nil, &TransportError{requestErr}
			}
			if status < 200 || status >= 300 {
				return nil, status, headers, apiError(status, headers, payload)
			}
			return payload, status, headers, nil
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, 0, nil, ctx.Err()
		case <-timer.C:
		}
	}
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
	return &APIError{status, header.Get("X-Request-ID"), header.Clone(), body.Error, body.Reason, header.Get("Retry-After")}
}
func retryAfter(s string) (time.Duration, bool) {
	if s == "" {
		return 0, false
	}
	seconds, err := strconv.ParseInt(s, 10, 64)
	if err == nil && seconds >= 0 {
		if seconds > 86400*365 {
			return time.Duration(1<<63 - 1), true
		}
		return time.Duration(seconds) * time.Second, true
	}
	t, err := http.ParseTime(s)
	if err != nil {
		return 0, false
	}
	return max(0, time.Until(t)), true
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
