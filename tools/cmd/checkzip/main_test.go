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

func TestArchiveNameRejectsPathsOutsideModule(t *testing.T) {
	prefix := "github.com/justworkshr/justworks-go-sdk@v1.0.0/"
	for _, name := range []string{
		"LICENSE", "other@v1.0.0/LICENSE", prefix, prefix + ".",
		prefix + "../LICENSE", prefix + "docs/../../NOTICE", prefix + "/etc/passwd",
		prefix + "docs//LICENSE", prefix + "docs/./LICENSE", prefix + "docs/",
		prefix + `..\LICENSE`, prefix + `C:\LICENSE`, prefix + "file:stream", prefix + "bad\x00name",
	} {
		if _, err := archiveName(name, prefix); err == nil {
			t.Errorf("allowed %q", name)
		}
	}
	for _, name := range []string{"LICENSE", "NOTICE", "docs/usage.md"} {
		got, err := archiveName(prefix+name, prefix)
		if err != nil || got != name {
			t.Errorf("valid path %q: %q, %v", name, got, err)
		}
	}
}
