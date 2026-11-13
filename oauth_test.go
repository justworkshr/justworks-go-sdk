package justworks

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

func appConfig(base string) Config {
	return Config{ClientID: "test-app", ClientSecret: "test-secret", BaseURL: base, AuthorizeURL: base + "/authorize", TokenURL: base + "/oauth/token", Scopes: []string{"time_off:read"}}
}
func tokenWire(w http.ResponseWriter, access, refresh string) {
	writeJSON(w, map[string]any{"access_token": access, "refresh_token": refresh, "scope": "time_off:read", "token_type": "bearer", "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339)})
}
func freeCallback(t *testing.T) string {
	t.Helper()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	address := l.Addr().String()
	l.Close()
	return "http://" + address + "/callback"
}
func seed(t *testing.T, c *Client, store TokenStore, token Token) {
	t.Helper()
	if e := store.Save(context.Background(), c.config.binding(), StoredToken{Binding: c.config.binding(), Token: token}); e != nil {
		t.Fatal(e)
	}
}
func expired() Token {
	return Token{AccessToken: "old-access", RefreshToken: "old-refresh", ExpiresAt: time.Now().Add(-time.Minute), Scope: "time_off:read"}
}

func TestManagedFirstUsePKCECacheAndReset(t *testing.T) {
	var exchanges, reads, browsers atomic.Int32
	var challenge string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			exchanges.Add(1)
			_ = r.ParseForm()
			if r.Method != "POST" || r.Form.Get("client_id") != "test-app" || r.Form.Get("client_secret") != "test-secret" || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("code") != "synthetic-code" {
				t.Error("bad code exchange")
			}
			digest := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(digest[:]) != challenge {
				t.Error("PKCE mismatch")
			}
			tokenWire(w, "managed-access", "managed-refresh")
		case "/v1/time-off/requests":
			reads.Add(1)
			if r.Header.Get("Authorization") != "Bearer managed-access" {
				t.Error("bearer")
			}
			writeJSON(w, map[string]any{"items": []any{}})
		default:
			t.Error("unexpected path")
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	cfg := appConfig(server.URL)
	cfg.RedirectURI = freeCallback(t)
	store := &MemoryTokenStore{}
	browser := func(raw string) error {
		browsers.Add(1)
		u, _ := url.Parse(raw)
		q := u.Query()
		if q.Get("response_type") != "code" || q.Get("scope") != "time_off:read" || q.Get("code_challenge_method") != "S256" || len(q.Get("state")) < 32 {
			t.Error("authorize query")
		}
		challenge = q.Get("code_challenge")
		// An unrelated callback must not consume the transaction.
		res, e := http.Get(q.Get("redirect_uri") + "?state=forged&code=bad")
		if e != nil {
			return e
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != 400 {
			t.Error("forged state accepted")
		}
		res, e = http.Get(q.Get("redirect_uri") + "?" + url.Values{"state": {q.Get("state")}, "code": {"synthetic-code"}, "iss": {server.URL}}.Encode())
		if e != nil {
			return e
		}
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" {
			t.Error("callback")
		}
		return nil
	}
	c, e := New(cfg, WithTokenStore(store), WithBrowser(browser), WithAnnounce(nil))
	if e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if _, e := c.TimeOff.Requests(context.Background(), &ListTimeOffRequestsParams{StartDate: "2026-11-01", EndDate: "2026-11-30"}); e != nil {
			t.Fatal(e)
		}
	}
	if browsers.Load() != 1 || exchanges.Load() != 1 || reads.Load() != 2 {
		t.Fatal("first-use/cache behavior")
	}
	record, e := store.Load(context.Background(), c.config.binding())
	if e != nil || record.Binding != c.config.binding() {
		t.Fatal("cache binding", e)
	}
	if e = c.ClearTokens(context.Background()); e != nil {
		t.Fatal(e)
	}
	if _, e = c.TimeOff.Requests(context.Background(), nil); e != nil {
		t.Fatal(e)
	}
	if browsers.Load() != 2 || exchanges.Load() != 2 {
		t.Fatal("reset did not restore first-use")
	}
}
func TestHeadlessAndConsentCancellation(t *testing.T) {
	cfg := appConfig("http://127.0.0.1:1")
	cfg.Headless = true
	c, e := New(cfg, WithTokenStore(&MemoryTokenStore{}), WithBrowser(func(string) error { t.Error("headless browser"); return nil }))
	if e != nil {
		t.Fatal(e)
	}
	_, e = c.Company.Get(context.Background())
	requireError[*OAuthRequiredError](t, e)
	requireError[*OAuthRequiredError](t, c.Login(context.Background()))
	cfg.Headless = false
	cfg.RedirectURI = freeCallback(t)
	c, e = New(cfg, WithTokenStore(&MemoryTokenStore{}), WithBrowser(func(string) error { return nil }), WithAnnounce(nil))
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if e = c.Login(ctx); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
	// Listener must close even when consent times out.
	u, _ := url.Parse(cfg.RedirectURI)
	l, e := net.Listen("tcp4", u.Host)
	if e != nil {
		t.Fatal("callback listener leaked", e)
	}
	l.Close()
}
func TestPartnerOAuthSessionsAndValidation(t *testing.T) {
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		_ = r.ParseForm()
		if r.URL.Path == "/v1/oauth/revoke" {
			if r.Form.Get("token") != "to-revoke" {
				t.Error("revoke body")
			}
			w.WriteHeader(204)
			return
		}
		tokenWire(w, "partner-access", "partner-refresh")
	}))
	defer server.Close()
	o, e := NewOAuthClient(appConfig(server.URL), WithTokenStore(&panicStore{}), WithBrowser(func(string) error { t.Error("partner browser"); return nil }))
	if e != nil {
		t.Fatal(e)
	}
	p, e := o.Authorize("https://partner.example/callback")
	if e != nil {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(p)
	var restored PendingAuthorization
	if e = json.Unmarshal(encoded, &restored); e != nil {
		t.Fatal(e)
	}
	callback := "https://partner.example/callback?" + url.Values{"code": {"code"}, "state": {p.State}, "iss": {server.URL}}.Encode()
	for _, bad := range []string{"https://other.example/callback?code=code&state=" + p.State, "https://partner.example/callback?code=code&state=forged", callback + "&code=duplicate", callback + "&iss=https://wrong.example", "https://partner.example/callback?error=access_denied&state=" + p.State} {
		_, e = o.ExchangeCallback(context.Background(), p, bad)
		requireError[*OAuthRequiredError](t, e)
	}
	if sends.Load() != 0 {
		t.Fatal("invalid callback reached exchange")
	}
	token, e := o.ExchangeCallback(context.Background(), &restored, callback)
	if e != nil || token.AccessToken != "partner-access" {
		t.Fatal(token, e)
	}
	if _, e = o.Refresh(context.Background(), "old-refresh"); e != nil {
		t.Fatal(e)
	}
	if e = o.Revoke(context.Background(), "to-revoke"); e != nil {
		t.Fatal(e)
	}
	p.ExpiresAt = time.Now().Add(-time.Second)
	_, e = o.ExchangeCallback(context.Background(), p, callback)
	requireError[*OAuthRequiredError](t, e)
	if strings.Contains(fmt.Sprintf("%v %#v", restored, restored), restored.Verifier) {
		t.Fatal("pending formatting leaked")
	}
}
func TestRotatingRefreshSerialized(t *testing.T) {
	var refreshes, reads atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			refreshes.Add(1)
			_ = r.ParseForm()
			if r.Form.Get("refresh_token") != "old-refresh" {
				t.Error("wrong rotation input")
			}
			tokenWire(w, "new-access", "new-refresh")
			return
		}
		reads.Add(1)
		if r.Header.Get("Authorization") != "Bearer new-access" {
			t.Error("did not use persisted replacement")
		}
		writeJSON(w, map[string]any{})
	}))
	defer s.Close()
	store := &MemoryTokenStore{}
	c, e := New(appConfig(s.URL), WithTokenStore(store))
	if e != nil {
		t.Fatal(e)
	}
	seed(t, c, store, expired())
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			if _, e := c.Company.Get(context.Background()); e != nil {
				t.Error(e)
			}
		})
	}
	wg.Wait()
	if refreshes.Load() != 1 || reads.Load() != 16 {
		t.Fatal("refresh not serialized", refreshes.Load(), reads.Load())
	}
	r, e := store.Load(context.Background(), c.config.binding())
	if e != nil || r.Pending || r.Token.RefreshToken != "new-refresh" {
		t.Fatal("replacement not saved", e)
	}
}

type failingStore struct {
	MemoryTokenStore
	saves  atomic.Int32
	failOn int32
}

func (s *failingStore) Save(ctx context.Context, b string, r StoredToken) error {
	if s.saves.Add(1) == s.failOn {
		return &StorageError{"injected persistence failure"}
	}
	return s.MemoryTokenStore.Save(ctx, b, r)
}
func TestRotationFailureDoesNotReplay(t *testing.T) {
	for _, scenario := range []string{"invalid-grant", "server-error", "malformed", "missing-replacement", "lost-scopes", "pending-save", "replacement-save"} {
		t.Run(scenario, func(t *testing.T) {
			var sends, reads atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/oauth/token" {
					reads.Add(1)
					writeJSON(w, map[string]any{})
					return
				}
				sends.Add(1)
				switch scenario {
				case "invalid-grant":
					w.WriteHeader(400)
					io.WriteString(w, `{"error":"invalid_grant"}`)
				case "server-error":
					w.WriteHeader(503)
				case "malformed":
					io.WriteString(w, `{"access_token":`)
				case "missing-replacement":
					tokenWire(w, "new-access", "")
				case "lost-scopes":
					writeJSON(w, map[string]any{"access_token": "new-access", "refresh_token": "new-refresh", "scope": "other:read", "expires_in": 3600})
				default:
					tokenWire(w, "new-access", "new-refresh")
				}
			}))
			defer s.Close()
			store := &failingStore{}
			if scenario == "pending-save" {
				store.failOn = 2
			}
			if scenario == "replacement-save" {
				store.failOn = 3
			}
			cfg := appConfig(s.URL)
			cfg.Headless = true
			c, e := New(cfg, WithTokenStore(store), WithBrowser(func(string) error { t.Error("headless browser"); return nil }))
			if e != nil {
				t.Fatal(e)
			}
			seed(t, c, store, expired())
			if _, e = c.Company.Get(context.Background()); e == nil {
				t.Fatal("rotation failure ignored")
			}
			if reads.Load() != 0 {
				t.Fatal("unpersisted token used")
			}
			if scenario != "pending-save" {
				if _, e = c.Company.Get(context.Background()); e == nil {
					t.Fatal("pending refresh reused")
				}
				if sends.Load() != 1 {
					t.Fatal("refresh replayed")
				}
			} else if sends.Load() != 0 {
				t.Fatal("exchange before durable pending")
			}
		})
	}
}
func TestFileStoreIsolationPermissionsAndLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file store intentionally unavailable")
	}
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "connection.json")
	s := NewFileTokenStore(path)
	if r, e := s.Load(ctx, "a"); e != nil || r != nil {
		t.Fatal(r, e)
	}
	if e := s.Save(ctx, "a", StoredToken{Token: Token{AccessToken: "secret"}}); e != nil {
		t.Fatal(e)
	}
	stat, _ := os.Stat(path)
	if stat.Mode().Perm() != 0600 {
		t.Fatal("file permissions")
	}
	if _, e := s.Load(ctx, "b"); e == nil {
		t.Fatal("cross-binding cache accepted")
	}
	if e := s.Delete(ctx, "b"); e == nil {
		t.Fatal("cross-binding deleted")
	}
	unlock, e := s.Lock(ctx, "a", "refresh")
	if e != nil {
		t.Fatal(e)
	}
	wait, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	_, e = s.Lock(wait, "a", "refresh")
	if !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
	unlock()
	os.Chmod(path, 0644)
	if _, e = s.Load(ctx, "a"); e == nil {
		t.Fatal("public cache accepted")
	}
	os.Chmod(path, 0600)
	link := path + ".link"
	if e = os.Symlink(path, link); e != nil {
		t.Fatal(e)
	}
	if _, e = NewFileTokenStore(link).Load(ctx, "a"); e == nil {
		t.Fatal("symlink cache accepted")
	}
	if e = s.Save(ctx, "a", StoredToken{Pending: true, Token: Token{AccessToken: "secret"}}); e != nil {
		t.Fatal(e)
	}
	_, e = s.Load(ctx, "a")
	requireError[*OAuthRequiredError](t, e)
	if e = s.Delete(ctx, "a"); e != nil {
		t.Fatal(e)
	}
}

type fakeVault struct {
	data string
	err  error
}

func (v *fakeVault) Get(string, string) (string, error) {
	if v.err != nil {
		return "", v.err
	}
	if v.data == "" {
		return "", keyring.ErrNotFound
	}
	return v.data, nil
}
func (v *fakeVault) Set(_, _, data string) error {
	if v.err != nil {
		return v.err
	}
	v.data = data
	return nil
}
func (v *fakeVault) Delete(string, string) error {
	if v.err != nil {
		return v.err
	}
	v.data = ""
	return nil
}
func TestOSStoreNoPlaintextFallback(t *testing.T) {
	vault := &fakeVault{}
	s := &KeyringTokenStore{backend: vault}
	ctx := context.Background()
	if e := s.Save(ctx, "a", StoredToken{Token: Token{AccessToken: "vault-secret"}}); e != nil {
		t.Fatal(e)
	}
	r, e := s.Load(ctx, "a")
	if e != nil || r.Token.AccessToken != "vault-secret" {
		t.Fatal(e)
	}
	vault.err = errors.New("backend echo vault-secret")
	_, e = s.Load(ctx, "a")
	if strings.Contains(e.Error(), "vault-secret") {
		t.Fatal("backend secret leaked")
	}
	requireError[*StorageError](t, e)
	if e = s.Save(ctx, "a", StoredToken{}); e == nil {
		t.Fatal("vault save failed open")
	}
	if e = s.Delete(ctx, "a"); e == nil {
		t.Fatal("vault delete failed open")
	}
}
func TestCrossProcessRefresh(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX store")
	}
	if os.Getenv("JW_TEST_REFRESH_CHILD") == "1" {
		cfg := appConfig(os.Getenv("JW_TEST_API"))
		cfg.Headless = true
		c, e := New(cfg, WithTokenStore(NewFileTokenStore(os.Getenv("JW_TEST_CACHE"))))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = c.Company.Get(context.Background()); e != nil {
			t.Fatal(e)
		}
		return
	}
	var refreshes atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			refreshes.Add(1)
			time.Sleep(40 * time.Millisecond)
			tokenWire(w, "new-access", "new-refresh")
			return
		}
		writeJSON(w, map[string]any{})
	}))
	defer s.Close()
	path := filepath.Join(t.TempDir(), "shared.json")
	store := NewFileTokenStore(path)
	c, e := New(appConfig(s.URL), WithTokenStore(store))
	if e != nil {
		t.Fatal(e)
	}
	seed(t, c, store, expired())
	commands := []*exec.Cmd{}
	for range 3 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCrossProcessRefresh$")
		cmd.Env = append(os.Environ(), "JW_TEST_REFRESH_CHILD=1", "JW_TEST_API="+s.URL, "JW_TEST_CACHE="+path)
		commands = append(commands, cmd)
		if e = cmd.Start(); e != nil {
			t.Fatal(e)
		}
	}
	for _, cmd := range commands {
		if e = cmd.Wait(); e != nil {
			t.Fatal("child refresh failed", e)
		}
	}
	if refreshes.Load() != 1 {
		t.Fatal("cross-process refresh replayed", refreshes.Load())
	}
}

func TestRevokedRefreshReauthorizesManagedScript(t *testing.T) {
	var refreshes, codes, browsers, reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth/token" {
			r.ParseForm()
			if r.Form.Get("grant_type") == "refresh_token" {
				refreshes.Add(1)
				w.WriteHeader(400)
				io.WriteString(w, `{"error":"invalid_grant"}`)
			} else {
				codes.Add(1)
				tokenWire(w, "reconnected-access", "reconnected-refresh")
			}
			return
		}
		reads.Add(1)
		if r.Header.Get("Authorization") != "Bearer reconnected-access" {
			t.Error("wrong bearer after consent")
		}
		writeJSON(w, map[string]any{})
	}))
	defer server.Close()
	cfg := appConfig(server.URL)
	cfg.RedirectURI = freeCallback(t)
	store := &MemoryTokenStore{}
	c, e := New(cfg, WithTokenStore(store), WithAnnounce(nil), WithBrowser(func(raw string) error {
		browsers.Add(1)
		u, _ := url.Parse(raw)
		q := u.Query()
		res, e := http.Get(q.Get("redirect_uri") + "?" + url.Values{"state": {q.Get("state")}, "code": {"replacement-code"}}.Encode())
		if e != nil {
			return e
		}
		io.Copy(io.Discard, res.Body)
		return res.Body.Close()
	}))
	if e != nil {
		t.Fatal(e)
	}
	seed(t, c, store, expired())
	if _, e = c.Company.Get(context.Background()); e != nil {
		t.Fatal(e)
	}
	if refreshes.Load() != 1 || codes.Load() != 1 || browsers.Load() != 1 || reads.Load() != 1 {
		t.Fatal("reconnection sequence")
	}
}
func TestCorruptPartnerSessionRejected(t *testing.T) {
	o, e := NewOAuthClient(appConfig("http://127.0.0.1:1"))
	if e != nil {
		t.Fatal(e)
	}
	p, e := o.Authorize("https://partner.example/callback")
	if e != nil {
		t.Fatal(e)
	}
	p.RedirectURI = "%invalid"
	_, e = o.ExchangeCallback(context.Background(), p, "https://partner.example/callback")
	requireError[*OAuthRequiredError](t, e)
}
