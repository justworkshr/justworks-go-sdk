package justworks

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestExplicitConfigIgnoresEnvironment(t *testing.T) {
	// Conflicting credentials and malformed opt-in values must not influence New.
	for key, value := range map[string]string{
		"JUSTWORKS_ENVIRONMENT":   "staging",
		"JUSTWORKS_BASE_URL":      "https://ignored.example",
		"JUSTWORKS_AUTHORIZE_URL": "https://ignored.example/authorize",
		"JUSTWORKS_TOKEN_URL":     "https://ignored.example/token",
		"JUSTWORKS_REDIRECT_URI":  "https://ignored.example/callback",
		"JUSTWORKS_API_KEY":       "environment-key",
		"JUSTWORKS_ACCESS_TOKEN":  "environment-token",
		"JUSTWORKS_REFRESH_TOKEN": "environment-refresh",
		"JUSTWORKS_CLIENT_ID":     "environment-app",
		"JUSTWORKS_CLIENT_SECRET": "environment-secret",
		"JUSTWORKS_SCOPES":        "time_off:write",
		"JUSTWORKS_CONNECTION_ID": "environment-company",
		"JUSTWORKS_TOKEN_FILE":    "/ignored/connection.json",
		"JUSTWORKS_INTERACTIVE":   "invalid-boolean",
		"JUSTWORKS_EXPIRES_AT":    "invalid-timestamp",
	} {
		t.Setenv(key, value)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "explicit-key" || r.Header.Get("Authorization") != "" {
			t.Error("environment credentials affected the request")
		}
		writeJSON(w, map[string]any{"display_name": "Synthetic Company"})
	}))
	defer server.Close()
	client, err := New(Config{BaseURL: server.URL, APIKey: "explicit-key"})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	company, err := client.Company.Get(context.Background())
	if err != nil || company.Data.DisplayName != "Synthetic Company" {
		t.Fatalf("explicit configuration did not control the request: %v", err)
	}
	if client.config.TokenFile != "" || client.config.ConnectionID != "default" || client.config.Headless {
		t.Fatal("environment settings affected explicit config defaults")
	}
	oauth, err := NewOAuthClient(Config{ClientID: "explicit-app", ClientSecret: "explicit-secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer oauth.client.CloseIdleConnections()
	pending, err := oauth.Authorize("")
	if err != nil {
		t.Fatal(err)
	}
	authorize, err := url.Parse(pending.URL)
	if err != nil {
		t.Fatal(err)
	}
	if authorize.Host != "payroll.justworks.com" || authorize.Query().Get("client_id") != "explicit-app" || authorize.Query().Has("scope") || pending.RedirectURI != "http://127.0.0.1:8765/callback" {
		t.Fatal("environment settings affected explicit OAuth authorization")
	}
}
