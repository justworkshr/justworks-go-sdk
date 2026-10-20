package main

import "testing"

func TestPrivateMaterialRejected(t *testing.T) {
	for _, name := range []string{".env", ".env.local", "config/staging.env", "secrets/app.key", "secrets/cert.pem", "connection-tokens.json", "reports/out.txt", "pto.csv", "tools/main.go", ".git/config"} {
		if err := checkName(name); err == nil {
			t.Errorf("allowed %s", name)
		}
	}
	for _, name := range []string{"oauth.go", "docs/authentication.md", "testdata/operations.json", "LICENSE", "NOTICE", "go.sum"} {
		if err := checkName(name); err != nil {
			t.Errorf("rejected %s", name)
		}
	}
}
