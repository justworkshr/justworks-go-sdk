package justworks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestManualConsentAfterBrowserFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenWire(w, "manual-access", "manual-refresh")
	}))
	defer server.Close()
	cfg := appConfig(server.URL)
	cfg.RedirectURI = freeCallback(t)
	announced := make(chan string, 1)
	c, err := New(cfg, WithTokenStore(&MemoryTokenStore{}), WithBrowser(func(raw string) error {
		u, _ := url.Parse(raw)
		q := u.Query()
		announced <- q.Get("redirect_uri") + "?" + url.Values{"state": {q.Get("state")}, "code": {"manual-code"}}.Encode()
		return errors.New("opener unavailable")
	}), WithAnnounce(func(string) {}))
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Login(ctx) }()
	select {
	case callback := <-announced:
		response, err := http.Get(callback)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatal("manual callback rejected")
		}
	case <-ctx.Done():
		t.Fatal("consent instructions unavailable")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestManagedSeedPersistedBeforeUse(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			var reads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reads.Add(1); writeJSON(w, map[string]any{}) }))
			defer server.Close()
			cfg := appConfig(server.URL)
			cfg.AccessToken, cfg.RefreshToken = "seed-access", "seed-refresh"
			cfg.ExpiresAt = time.Now().Add(time.Hour)
			store := &failingStore{}
			if fail {
				store.failOn = 1
			}
			c, err := New(cfg, WithTokenStore(store))
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseIdleConnections()
			_, err = c.Company.Get(context.Background())
			if fail {
				requireError[*StorageError](t, err)
				if reads.Load() != 0 {
					t.Fatal("unpersisted credential used")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			record, err := store.Load(context.Background(), c.config.binding())
			if err != nil || record == nil || record.Token.RefreshToken != "seed-refresh" {
				t.Fatal("seed not persisted", err)
			}
			if err := c.ClearTokens(context.Background()); err != nil {
				t.Fatal("seeded managed client could not reset", err)
			}
		})
	}
}

func TestScopeInheritance(t *testing.T) {
	for _, tc := range []struct {
		granted, requested string
		want               bool
	}{
		{"company.detail:read", "company.basic:read", true},
		{"member.detail:read", "member.basic:read", true},
		{"deductions:write", "deductions:read", true},
		{"company.basic:read", "company.detail:read", false},
		{"time_off:write", "time_off:read", false},
		{"*", "member.basic:read", false},
	} {
		if got := hasScopes(tc.granted, []string{tc.requested}); got != tc.want {
			t.Errorf("%q grants %q: %v", tc.granted, tc.requested, got)
		}
	}
}

func TestIteratorCancellationWithinPage(t *testing.T) {
	var requests atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		writeJSON(w, map[string]any{"items": []any{map[string]any{"id": "one"}, map[string]any{"id": "two"}}, "next_cursor": "more"})
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	items, failures := 0, 0
	for _, err := range c.Members.All(ctx, nil) {
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			failures++
			continue
		}
		items++
		cancel()
	}
	if items != 1 || failures != 1 || requests.Load() != 1 {
		t.Fatal("iterator continued after cancellation", items, failures, requests.Load())
	}
}

func TestReleaseConfigurationBoundaries(t *testing.T) {
	for _, cfg := range []Config{
		{ClientSecret: "orphan-secret"}, {RefreshToken: "orphan-refresh"},
		{Scopes: []string{"two scopes"}}, {Scopes: []string{""}}, {Scopes: []string{"bad\nvalue"}},
	} {
		if _, err := New(cfg); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
	if _, err := New(Config{}, nil); err == nil {
		t.Fatal("nil option accepted")
	}
	if _, err := New(Config{}, WithMaxResponseBytes(math.MaxInt64)); err == nil {
		t.Fatal("overflowing response limit accepted")
	}
	p := RetryPolicy{MaxRetries: 10, InitialDelay: time.Duration(math.MaxInt64), MaxDelay: time.Duration(math.MaxInt64), RetryBudget: time.Duration(math.MaxInt64)}
	for attempt := 0; attempt <= 10; attempt++ {
		if delay := retryDelay(p, attempt); delay < 0 || delay > p.MaxDelay || delay < p.MaxDelay/2 {
			t.Fatal("backoff overflow", delay)
		}
	}
	cause := &url.Error{Op: "Post", URL: "https://example.invalid?client_secret=secret-value", Err: errors.New("secret-value")}
	err := &TransportError{cause: cause}
	for _, format := range []string{"%v", "%+v", "%#v"} {
		if strings.Contains(fmt.Sprintf(format, err), "secret-value") {
			t.Fatal("transport error leaked credential")
		}
	}
	if !errors.Is(err, cause) {
		t.Fatal("transport cause unavailable for inspection")
	}
}

func TestRetryBudgetCannotOverflow(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "9999999999")
		w.WriteHeader(http.StatusServiceUnavailable)
	}, WithRetryPolicy(RetryPolicy{
		MaxRetries: 1, InitialDelay: time.Second,
		MaxDelay: time.Duration(math.MaxInt64), RetryBudget: time.Second,
	}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := c.Company.Get(ctx)
	if got := requireError[*APIError](t, err); got.StatusCode != http.StatusServiceUnavailable {
		t.Fatal("out-of-budget Retry-After was retried")
	}
}
