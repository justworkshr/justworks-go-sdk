package justworks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestDoctorNeverSendsCredentials(t *testing.T) {
	spec, e := os.ReadFile("openapi/public-api.yaml")
	if e != nil {
		t.Fatal(e)
	}
	var base string
	drift := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-API-Key") != "" {
			t.Error("diagnostics sent credentials")
		}
		if r.URL.Path == "/.well-known/oauth-authorization-server" {
			writeJSON(w, map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize", "token_endpoint": base + "/oauth/token", "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"client_secret_post"}})
		} else {
			if r.URL.RawQuery != "format=yaml" {
				t.Error("spec query")
			}
			if drift {
				w.Write([]byte("changed"))
			} else {
				w.Write(spec)
			}
		}
	}))
	defer server.Close()
	base = server.URL
	c, e := New(appConfig(base), WithTokenStore(&panicStore{}))
	if e != nil {
		t.Fatal(e)
	}
	out, e := c.Doctor(context.Background())
	if e != nil || !out.OAuthMetadataVerified {
		t.Fatal(out, e)
	}
	drift = true
	_, e = c.Doctor(context.Background())
	requireError[*ResponseError](t, e)
}
