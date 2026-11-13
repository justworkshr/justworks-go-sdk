package justworks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStatelessCompleteTokenRecordAndConfiguredFile(t *testing.T) {
	wire := `{"access_token":"synthetic-access","refresh_token":"synthetic-refresh","token_type":"bearer","expires_at":null,"expires_in":3600,"scope":"time_off:read","future_extension":{"null":null,"big":9007199254740993},"future_null":null,"response":{"collision":true}}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(wire)) }))
	defer s.Close()
	path := filepath.Join(t.TempDir(), "absent", "tokens.json")
	cfg := appConfig(s.URL)
	cfg.TokenFile = path
	o, err := NewOAuthClient(cfg, WithBrowser(func(string) error { t.Fatal("browser used"); return nil }))
	if err != nil {
		t.Fatal(err)
	}
	if o.client.store != nil {
		t.Fatal("stateless helper constructed store")
	}
	pending, err := o.Authorize("https://partner.example/callback")
	if err != nil {
		t.Fatal(err)
	}
	for _, refresh := range []bool{false, true} {
		var token Token
		if refresh {
			token, err = o.Refresh(context.Background(), "synthetic-refresh")
		} else {
			token, err = o.ExchangeCallback(context.Background(), pending, "https://partner.example/callback?state="+pending.State+"&code=synthetic-code")
		}
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(token)
		if err != nil {
			t.Fatal(err)
		}
		var restored Token
		if err = json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		var expected map[string]json.RawMessage
		_ = json.Unmarshal([]byte(wire), &expected)
		for key, want := range expected {
			if string(restored.Response[key]) != string(want) {
				t.Fatalf("wire field lost %s", key)
			}
		}
		if restored.AccessToken != "synthetic-access" || restored.ExpiresAt.Before(time.Now().Add(59*time.Minute)) {
			t.Fatal("normalized fields lost")
		}
	}
	if o.client.store != nil {
		t.Fatal("helper constructed managed store")
	}
	if _, err = os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("stateless disk side effect")
	}
	for _, cfg := range []Config{{BaseURL: s.URL, AccessToken: "synthetic-token", TokenFile: path}, {BaseURL: s.URL, APIKey: "synthetic-key", TokenFile: path}} {
		c, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Company.Get(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if c.store != nil {
			t.Fatal("external auth constructed store")
		}
	}
	c, err := New(Config{BaseURL: s.URL, TokenFile: path}, WithTokenProvider(TokenProviderFunc(func(context.Context) (string, error) { return "synthetic-provider", nil })))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Company.Get(context.Background())
	if err != nil || c.store != nil {
		t.Fatal("provider touched storage", err)
	}
}
