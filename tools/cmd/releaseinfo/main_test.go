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
	for _, dir := range []string{"openapi", "contracts", "testdata/webhooks"} {
		if err := os.MkdirAll(filepath.Join(source, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	spec := []byte("synthetic contract")
	files := map[string][]byte{
		"client.go":                            []byte("package justworks\nconst Version = \"1.0.0-rc.1\"\n"),
		"operations.gen.go":                    []byte(fmt.Sprintf("package justworks\nconst APIVersion = \"example\"\nconst SpecSHA256 = \"%x\"\n", sha256.Sum256(spec))),
		"openapi/public-api.yaml":              spec,
		"contracts/contracts.json":             []byte(fmt.Sprintf(`{"webhook":{"fixture_sha256":"%x","event_schema_sha256":"%x"}}`, sha256.Sum256([]byte("fixture")), sha256.Sum256([]byte("schema")))),
		"testdata/webhooks/vectors.json":       []byte("fixture"),
		"contracts/webhook-event-schemas.json": []byte("schema"),
		"testdata/rate-limit-vectors.json":     []byte("rates"),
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
	if len(got.Contracts) == 0 || got.ContractManifestSHA256 == "" || got.RateFixtureSHA256 == "" {
		t.Fatal("contract identity missing")
	}
	if got.Commit != commit || got.APIVersion != "example" || len(got.Artifacts) != 1 || got.Artifacts[0].SHA256 != fmt.Sprintf("%x", sha256.Sum256(artifactData)) {
		t.Fatal("manifest lost source/artifact identity")
	}
	if err := os.WriteFile(filepath.Join(source, "testdata/webhooks/vectors.json"), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepare("v1.0.0-rc.1", commit, source, t.TempDir()); err == nil || !strings.Contains(err.Error(), "receiving contract hash mismatch") {
		t.Fatal("tampered vector evidence accepted", err)
	}
	if err := os.WriteFile(filepath.Join(source, "testdata/webhooks/vectors.json"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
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

func TestSBOMReleaseBindingPreservesDependencyEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sbom.cdx.json")
	raw := `{"metadata":{"component":{"name":"github.com/justworkshr/justworks-go-sdk","bom-ref":"pkg:golang/sdk?type=module","purl":"pkg:golang/sdk?goos=linux&type=module"}},"components":[{"name":"dependency","version":"v2","evidence":{"licenses":[{"license":{"id":"MIT"}}]}}],"dependencies":[{"ref":"pkg:golang/sdk?type=module","dependsOn":["dep"]},{"ref":"dep","dependsOn":["pkg:golang/sdk?type=module"]}]}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := bindSBOM(path, "v1.0.0-rc.1", strings.Repeat("a", 40)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var bom map[string]any
	if err := json.Unmarshal(got, &bom); err != nil {
		t.Fatal(err)
	}
	component := bom["metadata"].(map[string]any)["component"].(map[string]any)
	if component["version"] != "v1.0.0-rc.1" || component["purl"] != "pkg:golang/sdk@v1.0.0-rc.1?goos=linux&type=module" {
		t.Fatal("SBOM root version absent")
	}
	dependencies := bom["dependencies"].([]any)
	if dependencies[0].(map[string]any)["ref"] != component["bom-ref"] || dependencies[1].(map[string]any)["dependsOn"].([]any)[0] != component["bom-ref"] {
		t.Fatal("broken SBOM references")
	}
	if !strings.Contains(string(got), `"MIT"`) || !strings.Contains(string(got), `"version": "v2"`) {
		t.Fatal("third-party evidence changed")
	}
}
