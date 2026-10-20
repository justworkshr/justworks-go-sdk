package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestBindsExactSourceAndArtifact(t *testing.T) {
	source := t.TempDir()
	if err := os.Mkdir(filepath.Join(source, "openapi"), 0700); err != nil {
		t.Fatal(err)
	}
	spec := []byte("synthetic contract")
	files := map[string][]byte{
		"client.go":               []byte("package justworks\nconst Version = \"1.0.0-rc.1\"\n"),
		"operations.gen.go":       []byte(fmt.Sprintf("package justworks\nconst APIVersion = \"example\"\nconst SpecSHA256 = \"%x\"\n", sha256.Sum256(spec))),
		"openapi/public-api.yaml": spec,
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(source, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	commit := strings.Repeat("a", 40)
	for _, version := range []string{"v2.0.0", "v1.0.0", "v1.0.0-rc.1+metadata", "v1.00.0"} {
		if err := prepare(version, commit, source, t.TempDir()); err == nil {
			t.Errorf("accepted mismatched release %s", version)
		}
	}
	if err := prepare("v1.0.0-rc.1", "short", source, t.TempDir()); err == nil {
		t.Fatal("accepted short commit")
	}
	dir := t.TempDir()
	artifactData := []byte("synthetic module zip")
	if err := os.WriteFile(filepath.Join(dir, "module.zip"), artifactData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepare("v1.0.0-rc.1", commit, source, dir); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got manifest
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Commit != commit || got.APIVersion != "example" || len(got.Artifacts) != 1 || got.Artifacts[0].SHA256 != fmt.Sprintf("%x", sha256.Sum256(artifactData)) {
		t.Fatal("manifest lost source/artifact identity")
	}
	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sums), fmt.Sprintf("%x  manifest.json", sha256.Sum256(raw))) {
		t.Fatal("manifest missing from checksums")
	}
	if err := prepare("v1.0.0-rc.1", commit, source, dir); err == nil {
		t.Fatal("silently reused existing manifest")
	}
	if err := os.WriteFile(filepath.Join(source, "openapi/public-api.yaml"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepare("v1.0.0-rc.1", commit, source, t.TempDir()); err == nil {
		t.Fatal("accepted altered contract")
	}
}
