package justworks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

func (c *Client) accessToken(ctx context.Context) (string, error) {
	if c.provider != nil {
		token, e := c.provider.Token(ctx)
		if e != nil {
			return "", e
		}
		if !validToken(token) {
			return "", &ConfigurationError{"Token provider returned an invalid bearer token"}
		}
		return token, nil
	}
	if c.config.AccessToken != "" && c.config.RefreshToken == "" {
		if !c.config.ExpiresAt.IsZero() && time.Until(c.config.ExpiresAt) <= 30*time.Second {
			return "", &OAuthRequiredError{"Externally managed access token expired; supply a replacement"}
		}
		return c.config.AccessToken, nil
	}
	if c.config.ClientID == "" {
		return "", &ConfigurationError{"Set OAuth app credentials or a bearer token/provider"}
	}
	token, err := c.cachedToken(ctx)
	var required *OAuthRequiredError
	if err == nil || !errors.As(err, &required) {
		return token, err
	}
	if c.config.ClientID == "" {
		return "", &ConfigurationError{"Set JUSTWORKS_CLIENT_ID and JUSTWORKS_CLIENT_SECRET; preserve app configuration when resetting tokens"}
	}
	if c.config.Headless {
		return "", err
	}
	unlock, err := c.managedStore().Lock(ctx, c.config.binding(), "login")
	if err != nil {
		return "", err
	}
	defer unlock()
	token, err = c.cachedToken(ctx)
	if err == nil {
		return token, nil
	}
	if !errors.As(err, &required) {
		return "", err
	}
	if err = c.login(ctx); err != nil {
		return "", err
	}
	return c.cachedToken(ctx)
}
func (c *Client) cachedToken(ctx context.Context) (string, error) {
	binding := c.config.binding()
	unlock, err := c.managedStore().Lock(ctx, binding, "refresh")
	if err != nil {
		return "", err
	}
	defer unlock()
	record, err := c.managedStore().Load(ctx, binding)
	if err != nil {
		return "", err
	}
	seeded := record == nil
	if seeded {
		if c.config.RefreshToken == "" {
			return "", &OAuthRequiredError{"Company consent is required; run interactively or explicitly Login once"}
		}
		record = &StoredToken{Binding: binding, Token: Token{AccessToken: c.config.AccessToken, RefreshToken: c.config.RefreshToken, ExpiresAt: c.config.ExpiresAt}}
	}
	if record.Binding != binding {
		return "", &ConfigurationError{"Token store returned another company/app/environment connection"}
	}
	if record.Pending {
		return "", &OAuthRequiredError{"Previous refresh did not finish safely; authorize again"}
	}
	token := record.Token
	if token.Scope != "" && !hasScopes(token.Scope, c.config.Scopes) {
		return "", &OAuthRequiredError{"Requested scopes changed; authorize again"}
	}
	if token.AccessToken != "" && (token.ExpiresAt.IsZero() || time.Until(token.ExpiresAt) > 30*time.Second) {
		if !validToken(token.AccessToken) {
			return "", &StorageError{"Token store returned invalid credentials"}
		}
		if seeded {
			if err := c.managedStore().Save(ctx, binding, *record); err != nil {
				return "", err
			}
		}
		return token.AccessToken, nil
	}
	if token.RefreshToken == "" {
		return "", &OAuthRequiredError{"Access token expired; authorize again"}
	}
	record.Pending = true
	if err = c.managedStore().Save(ctx, binding, *record); err != nil {
		return "", err
	}
	fresh, err := c.postToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token.RefreshToken}})
	if err != nil {
		var api *APIError
		if errors.As(err, &api) && api.Code == "invalid_grant" {
			return "", &OAuthRequiredError{"Company grant expired or was revoked; authorize again"}
		}
		return "", err
	}
	if fresh.RefreshToken == "" || fresh.ExpiresAt.IsZero() {
		return "", &ResponseError{"Refresh omitted replacement token/expiry; authorize again"}
	}
	if fresh.Scope == "" {
		fresh.Scope = token.Scope
	}
	if fresh.Scope != "" && !hasScopes(fresh.Scope, c.config.Scopes) {
		return "", &OAuthRequiredError{"Required scopes were lost during refresh; authorize again"}
	}
	if err = c.managedStore().Save(ctx, binding, StoredToken{Binding: binding, Token: fresh}); err != nil {
		return "", err
	}
	return fresh.AccessToken, nil
}
func hasScopes(granted string, requested []string) bool {
	set := map[string]bool{}
	for _, s := range strings.Fields(granted) {
		set[s] = true
	}
	// Only inherit relationships explicitly documented in the pinned API's
	// OAuth Scopes table. Do not infer write->read or wildcard permissions.
	for parent, child := range map[string]string{
		"company.detail:read": "company.basic:read",
		"member.detail:read":  "member.basic:read",
		"deductions:write":    "deductions:read",
	} {
		if set[parent] {
			set[child] = true
		}
	}
	for _, s := range requested {
		if !set[s] {
			return false
		}
	}
	return true
}
func (c *Client) postToken(ctx context.Context, form url.Values) (Token, error) {
	if c.config.ClientID == "" {
		return Token{}, &ConfigurationError{"OAuth code exchange/refresh requires client_id"}
	}
	form.Set("client_id", c.config.ClientID)
	if c.config.ClientSecret != "" {
		form.Set("client_secret", c.config.ClientSecret)
	}
	raw, _, _, err := c.send(ctx, "POST", "/oauth/token", nil, form, false)
	if err != nil {
		return Token{}, err
	}
	var wire struct {
		Access    string      `json:"access_token"`
		Refresh   string      `json:"refresh_token"`
		Scope     string      `json:"scope"`
		Type      string      `json:"token_type"`
		ExpiresAt string      `json:"expires_at"`
		ExpiresIn json.Number `json:"expires_in"`
	}
	if json.Unmarshal(raw, &wire) != nil || !validToken(wire.Access) || (wire.Refresh != "" && !validToken(wire.Refresh)) || (wire.Type != "" && !strings.EqualFold(wire.Type, "bearer")) {
		return Token{}, &ResponseError{"OAuth server returned an invalid bearer token response"}
	}
	token := Token{AccessToken: wire.Access, RefreshToken: wire.Refresh, Scope: wire.Scope}
	if json.Unmarshal(raw, &token.Response) != nil {
		return Token{}, &ResponseError{"Invalid OAuth token record"}
	}
	if wire.ExpiresAt != "" {
		token.ExpiresAt, err = time.Parse(time.RFC3339Nano, wire.ExpiresAt)
	} else if wire.ExpiresIn != "" {
		var seconds int64
		seconds, err = wire.ExpiresIn.Int64()
		if seconds <= 0 || seconds > 315360000 {
			err = fmt.Errorf("invalid expiry")
		}
		if err == nil {
			token.ExpiresAt = time.Now().Add(time.Duration(seconds) * time.Second)
		}
	}
	if err != nil || (!token.ExpiresAt.IsZero() && !token.ExpiresAt.After(time.Now())) {
		return Token{}, &ResponseError{"OAuth server returned an invalid or expired expiry"}
	}
	return token, nil
}

// PendingAuthorization contains secrets. Persist it server-side with short expiry
// and session binding; consume it once before ExchangeCallback. URL goes to the user.
type PendingAuthorization struct {
	URL         string    `json:"url"`
	State       string    `json:"state"`
	Verifier    string    `json:"verifier"`
	RedirectURI string    `json:"redirect_uri"`
	Binding     string    `json:"binding"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func (PendingAuthorization) String() string     { return "justworks.PendingAuthorization{redacted}" }
func (p PendingAuthorization) GoString() string { return p.String() }
func (c *Client) authorization(redirect string) (*PendingAuthorization, error) {
	if c.config.ClientID == "" {
		return nil, &ConfigurationError{"Set client_id before authorizing"}
	}
	if err := validateURL(redirect); err != nil {
		return nil, err
	}
	random := func() (string, error) {
		b := make([]byte, 48)
		if _, err := rand.Read(b); err != nil {
			return "", &ConfigurationError{"Cannot create secure OAuth transaction"}
		}
		return base64.RawURLEncoding.EncodeToString(b), nil
	}
	state, err := random()
	if err != nil {
		return nil, err
	}
	verifier, err := random()
	if err != nil {
		return nil, err
	}
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {c.config.ClientID}, "redirect_uri": {redirect}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}
	if len(c.config.Scopes) > 0 {
		q.Set("scope", strings.Join(c.config.Scopes, " "))
	}
	return &PendingAuthorization{c.config.AuthorizeURL + "?" + q.Encode(), state, verifier, redirect, c.config.binding(), time.Now().Add(3 * time.Minute)}, nil
}
func (c *Client) exchangeCallback(ctx context.Context, p *PendingAuthorization, callback string) (Token, error) {
	if p == nil || p.Binding != c.config.binding() || !p.ExpiresAt.After(time.Now()) || len(p.State) < 32 || len(p.Verifier) < 43 {
		return Token{}, &OAuthRequiredError{"Authorization transaction belongs to another app/environment/connection"}
	}
	u, err := url.Parse(callback)
	if e := validateURL(p.RedirectURI); e != nil {
		return Token{}, &OAuthRequiredError{"Invalid saved OAuth redirect"}
	}
	redirect, _ := url.Parse(p.RedirectURI)
	if err != nil || u.User != nil || u.Scheme != redirect.Scheme || u.Host != redirect.Host || u.Path != redirect.Path || u.Fragment != "" {
		return Token{}, &OAuthRequiredError{"Invalid OAuth callback target"}
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(p.State)) != 1 || (q.Has("iss") && (len(q["iss"]) != 1 || q.Get("iss") != c.config.BaseURL)) {
		return Token{}, &OAuthRequiredError{"Invalid OAuth callback state or issuer"}
	}
	if q.Has("error") {
		return Token{}, &OAuthRequiredError{"Authorization was declined; no tokens saved"}
	}
	if len(q["code"]) != 1 || q.Get("code") == "" {
		return Token{}, &OAuthRequiredError{"OAuth callback must contain one code"}
	}
	token, err := c.postToken(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "redirect_uri": {p.RedirectURI}, "code_verifier": {p.Verifier}})
	if err != nil {
		return Token{}, err
	}
	if !hasScopes(token.Scope, c.config.Scopes) {
		return Token{}, &OAuthRequiredError{"Required scopes were not granted"}
	}
	return token, nil
}

// Login explicitly reconnects a managed script and atomically replaces its cache.
// ctx controls the consent timeout/cancellation. Default maximum is three minutes.
func (c *Client) Login(ctx context.Context) error {
	if c.config.APIKey != "" || c.provider != nil || (c.config.AccessToken != "" && c.config.RefreshToken == "") {
		return &ConfigurationError{"Login requires managed app credentials"}
	}
	unlock, e := c.managedStore().Lock(ctx, c.config.binding(), "login")
	if e != nil {
		return e
	}
	defer unlock()
	return c.login(ctx)
}
func (c *Client) login(ctx context.Context) error {
	if c.config.Headless {
		return &OAuthRequiredError{"Headless clients cannot launch interactive consent"}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	redirect, e := url.Parse(c.config.RedirectURI)
	if e != nil || redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1" || redirect.Port() == "" || redirect.User != nil || redirect.RawQuery != "" || redirect.Fragment != "" {
		return &ConfigurationError{"Managed login requires a registered http://127.0.0.1:PORT/callback"}
	}
	p, e := c.authorization(c.config.RedirectURI)
	if e != nil {
		return e
	}
	// Check the store before requesting a grant; pending rotation is recoverable.
	unlock, e := c.managedStore().Lock(ctx, c.config.binding(), "refresh")
	if e != nil {
		return e
	}
	_, e = c.managedStore().Load(ctx, c.config.binding())
	unlock()
	var required *OAuthRequiredError
	if e != nil && !errors.As(e, &required) {
		return e
	}
	listener, e := net.Listen("tcp4", redirect.Host)
	if e != nil {
		return &ConfigurationError{"Cannot bind registered loopback callback port"}
	}
	result := make(chan string, 1)
	var received atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		q, e := url.ParseQuery(r.URL.RawQuery)
		if r.Method != "GET" || r.URL.Path != redirect.Path || r.Host != redirect.Host || e != nil || len(q["state"]) != 1 || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(p.State)) != 1 || (q.Has("iss") && (len(q["iss"]) != 1 || q.Get("iss") != c.config.BaseURL)) || (!q.Has("error") && (len(q["code"]) != 1 || q.Get("code") == "")) {
			http.Error(w, "Invalid OAuth callback", http.StatusBadRequest)
			return
		}
		if !received.CompareAndSwap(false, true) {
			http.Error(w, "This transaction already received a callback", http.StatusConflict)
			return
		}
		io.WriteString(w, "Authorization received. Return to your terminal.")
		result <- p.RedirectURI + "?" + r.URL.RawQuery
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: time.Second, MaxHeaderBytes: 16 << 10}
	defer server.Close()
	go func() { _ = server.Serve(listener) }()
	if c.announce != nil {
		c.announce("Authorize your company in the browser. If needed, open:\n" + p.URL)
	}
	if c.browser(ctx, p.URL) != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if c.announce == nil {
			return &OAuthRequiredError{"Could not open browser; configure WithBrowser or enable consent instructions"}
		}
		c.announce("Could not open the browser automatically. Open the URL above; waiting for consent.")
	}
	var callback string
	select {
	case callback = <-result:
	case <-ctx.Done():
		return ctx.Err()
	}
	// Finish the browser's response before closing its connection. Closing
	// immediately after the channel receive races the handler's final flush.
	if e = server.Shutdown(ctx); e != nil {
		return e
	}
	token, e := c.exchangeCallback(ctx, p, callback)
	if e != nil {
		return e
	}
	if token.RefreshToken == "" || token.ExpiresAt.IsZero() {
		return &ResponseError{"Login response omitted refresh token/expiry; cannot persist managed grant"}
	}
	unlock, e = c.managedStore().Lock(ctx, c.config.binding(), "refresh")
	if e != nil {
		return e
	}
	defer unlock()
	if e = c.managedStore().Save(ctx, c.config.binding(), StoredToken{Binding: c.config.binding(), Token: token}); e != nil {
		return e
	}
	if c.announce != nil {
		c.announce("Connected. Tokens saved in the configured credential store.")
	}
	return nil
}

// ClearTokens forgets only the managed local connection, without remote revocation.
func (c *Client) ClearTokens(ctx context.Context) error {
	if c.provider != nil || (c.config.AccessToken != "" && c.config.RefreshToken == "") || c.config.APIKey != "" {
		return &ConfigurationError{"Externally managed credentials must be cleared by their owner"}
	}
	unlock, e := c.managedStore().Lock(ctx, c.config.binding(), "login")
	if e != nil {
		return e
	}
	defer unlock()
	release, e := c.managedStore().Lock(ctx, c.config.binding(), "refresh")
	if e != nil {
		return e
	}
	defer release()
	return c.managedStore().Delete(ctx, c.config.binding())
}
func defaultAnnounce(s string) { fmt.Fprintln(os.Stderr, s) }
func openBrowser(ctx context.Context, raw string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.CommandContext(ctx, "open", raw)
	case "windows":
		command = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", raw)
	default:
		command = exec.CommandContext(ctx, "xdg-open", raw)
	}
	return command.Run()
}

// OAuthClient supplies explicit helpers for partner applications. It does not
// open a browser or persist tokens. Caller owns callback sessions and rotation.
type OAuthClient struct{ client *Client }

func NewOAuthClient(config Config, options ...Option) (*OAuthClient, error) {
	if config.APIKey != "" || config.AccessToken != "" || config.RefreshToken != "" || config.ClientID == "" {
		return nil, &ConfigurationError{"OAuth helpers require app credentials only"}
	}
	c, e := New(config, options...)
	if e != nil {
		return nil, e
	}
	if c.provider != nil {
		return nil, &ConfigurationError{"OAuth helpers cannot use token providers"}
	}
	return &OAuthClient{c}, nil
}
func (o *OAuthClient) Authorize(redirectURI string) (*PendingAuthorization, error) {
	if redirectURI == "" {
		redirectURI = o.client.config.RedirectURI
	}
	return o.client.authorization(redirectURI)
}
func (o *OAuthClient) ExchangeCallback(ctx context.Context, pending *PendingAuthorization, callbackURL string) (Token, error) {
	return o.client.exchangeCallback(ctx, pending, callbackURL)
}
func (o *OAuthClient) Refresh(ctx context.Context, refreshToken string) (Token, error) {
	if !validToken(refreshToken) {
		return Token{}, &ConfigurationError{"Supply a valid refresh token"}
	}
	return o.client.postToken(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
}
func (o *OAuthClient) Revoke(ctx context.Context, token string) error {
	if !validToken(token) {
		return &ConfigurationError{"Supply a valid token to revoke"}
	}
	form := url.Values{"client_id": {o.client.config.ClientID}, "token": {token}}
	if s := o.client.config.ClientSecret; s != "" {
		form.Set("client_secret", s)
	}
	_, _, _, e := o.client.send(ctx, "POST", "/v1/oauth/revoke", nil, form, false)
	return e
}
func (o *OAuthClient) CloseIdleConnections() { o.client.CloseIdleConnections() }
