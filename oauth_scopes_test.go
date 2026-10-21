package justworks

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestOptionalOAuthScopes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		requested []string
		granted   string
		denied    bool
	}{
		{name: "app defaults", granted: "time_off:read"},
		{name: "empty list", requested: []string{}, granted: "time_off:read"},
		{name: "server omits scope"},
		{name: "explicit subset", requested: []string{"time_off:read"}, granted: "time_off:read"},
		{name: "multiple explicit scopes", requested: []string{"time_off:read", "time_off:write"}, granted: "time_off:write time_off:read"},
		{name: "explicit scope denied", requested: []string{"time_off:write"}, granted: "time_off:read", denied: true},
		{name: "explicit grant omits scope", requested: []string{"time_off:read"}, denied: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				response := map[string]any{"access_token": "synthetic-access", "refresh_token": "synthetic-refresh", "expires_in": 3600}
				if tc.granted != "" {
					response["scope"] = tc.granted
				}
				writeJSON(w, response)
			}))
			defer server.Close()
			cfg := appConfig(server.URL)
			cfg.Scopes = tc.requested
			o, err := NewOAuthClient(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer o.CloseIdleConnections()
			pending, err := o.Authorize("https://partner.example/callback")
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(pending.URL)
			if err != nil {
				t.Fatal(err)
			}
			query := u.Query()
			if query.Has("scope") != (len(tc.requested) > 0) || query.Get("scope") != strings.Join(tc.requested, " ") {
				t.Fatal("authorization must omit scope for app defaults and preserve explicit scopes")
			}
			callback := "https://partner.example/callback?" + url.Values{"state": {pending.State}, "code": {"synthetic-code"}}.Encode()
			token, err := o.ExchangeCallback(context.Background(), pending, callback)
			if tc.denied {
				requireError[*OAuthRequiredError](t, err)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if token.Scope != tc.granted {
				t.Fatal("server grant was changed")
			}
		})
	}
}

func TestManagedAppDefaultScopesFirstUseCacheAndRefresh(t *testing.T) {
	var browsers, exchanges, refreshes, reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			if r.Form.Has("scope") {
				t.Error("code exchange or refresh must not request broader scopes")
			}
			if r.Form.Get("grant_type") == "authorization_code" {
				exchanges.Add(1)
				tokenWire(w, "managed-access", "managed-refresh")
			} else {
				refreshes.Add(1)
				if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "managed-refresh" {
					t.Error("unexpected refresh")
				}
				// An omitted scope retains the existing grant during refresh.
				writeJSON(w, map[string]any{"access_token": "refreshed-access", "refresh_token": "refreshed-refresh", "expires_in": 3600})
			}
			return
		}
		reads.Add(1)
		expected := "Bearer managed-access"
		if refreshes.Load() > 0 {
			expected = "Bearer refreshed-access"
		}
		if r.URL.Path != "/v1/time-off/requests" || r.Header.Get("Authorization") != expected {
			t.Error("unexpected resource request")
		}
		writeJSON(w, map[string]any{"items": []any{}})
	}))
	defer server.Close()
	cfg := appConfig(server.URL)
	cfg.Scopes = nil
	cfg.RedirectURI = freeCallback(t)
	store := &MemoryTokenStore{}
	browser := func(raw string) error {
		browsers.Add(1)
		u, err := url.Parse(raw)
		if err != nil {
			return err
		}
		q := u.Query()
		if q.Has("scope") {
			t.Error("default consent must use the app's server-configured scopes")
		}
		res, err := http.Get(q.Get("redirect_uri") + "?" + url.Values{"state": {q.Get("state")}, "code": {"synthetic-code"}}.Encode())
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, err = io.Copy(io.Discard, res.Body)
		if res.StatusCode != http.StatusOK {
			t.Error("consent callback failed")
		}
		return err
	}
	c, err := New(cfg, WithTokenStore(store), WithBrowser(browser), WithAnnounce(nil))
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	ctx := context.Background()
	for range 2 {
		if _, err := c.TimeOff.Requests(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	record, err := store.Load(ctx, c.config.binding())
	if err != nil || record == nil {
		t.Fatal("missing cached grant", err)
	}
	record.Token.ExpiresAt = time.Now().Add(-time.Minute)
	seed(t, c, store, record.Token)
	if _, err := c.TimeOff.Requests(ctx, nil); err != nil {
		t.Fatal(err)
	}
	record, err = store.Load(ctx, c.config.binding())
	if err != nil || record == nil || record.Token.Scope != "time_off:read" {
		t.Fatal("refresh did not retain the server-granted scope", err)
	}
	if browsers.Load() != 1 || exchanges.Load() != 1 || refreshes.Load() != 1 || reads.Load() != 3 {
		t.Fatal("default scopes disrupted first-use consent, cache reuse or refresh")
	}
}

func TestOptionalScopesFromEnv(t *testing.T) {
	for _, name := range []string{
		"ENVIRONMENT", "BASE_URL", "AUTHORIZE_URL", "TOKEN_URL", "REDIRECT_URI",
		"CLIENT_ID", "CLIENT_SECRET", "API_KEY", "ACCESS_TOKEN", "REFRESH_TOKEN",
		"CONNECTION_ID", "TOKEN_FILE", "INTERACTIVE", "EXPIRES_AT",
	} {
		t.Setenv("JUSTWORKS_"+name, "")
	}
	for _, tc := range []struct {
		name, value string
		unset       bool
		want        string
	}{
		{name: "unset", unset: true},
		{name: "empty"},
		{name: "whitespace", value: " \t "},
		{name: "explicit", value: "time_off:read time_off:write", want: "time_off:read time_off:write"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("JUSTWORKS_SCOPES", tc.value)
			if tc.unset {
				if err := os.Unsetenv("JUSTWORKS_SCOPES"); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := ConfigFromEnv()
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(cfg.Scopes, " ") != tc.want {
				t.Fatal("environment scopes must remain optional and preserve explicit values")
			}
		})
	}
}
