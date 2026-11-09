// Write a hash manifest for a source release candidate; never publish it.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

type artifact struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

type manifest struct {
	SchemaVersion          int             `json:"schema_version"`
	Module                 string          `json:"module"`
	Version                string          `json:"version"`
	Commit                 string          `json:"source_commit"`
	GoVersion              string          `json:"build_go_version"`
	APIVersion             string          `json:"api_version"`
	SpecSHA256             string          `json:"spec_sha256"`
	Artifacts              []artifact      `json:"artifacts"`
	Contracts              json.RawMessage `json:"contracts"`
	ContractManifestSHA256 string          `json:"contract_manifest_sha256"`
	RateFixtureSHA256      string          `json:"rate_fixture_sha256"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	version := flag.String("version", "", "module tag, e.g. v1.0.0-rc.1")
	commit := flag.String("commit", "", "full source commit")
	source := flag.String("source", "", "source directory")
	dir := flag.String("dir", "", "artifact directory")
	flag.Parse()
	return prepare(*version, *commit, *source, *dir)
}

func prepare(version, commit, source, dir string) error {
	if !semver.IsValid(version) || semver.Canonical(version) != version || semver.Major(version) != "v1" {
		return fmt.Errorf("release requires a canonical v1 module tag")
	}
	if raw, err := hex.DecodeString(commit); err != nil || len(raw) != 20 {
		return fmt.Errorf("release requires a full source commit")
	}
	sdk, err := constant(filepath.Join(source, "client.go"), "Version")
	if err != nil {
		return err
	}
	if sdk != strings.TrimPrefix(version, "v") {
		return fmt.Errorf("tag and SDK Version differ")
	}
	api, err := constant(filepath.Join(source, "operations.gen.go"), "APIVersion")
	if err != nil {
		return err
	}
	spec, err := constant(filepath.Join(source, "operations.gen.go"), "SpecSHA256")
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(filepath.Join(source, "openapi/public-api.yaml"))
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != spec {
		return fmt.Errorf("source contract hash mismatch")
	}
	contractRaw, err := os.ReadFile(filepath.Join(source, "contracts/contracts.json"))
	if err != nil {
		return err
	}
	var contract struct {
		Webhook struct {
			Fixture string `json:"fixture_sha256"`
			Schema  string `json:"event_schema_sha256"`
		}
	}
	if err = json.Unmarshal(contractRaw, &contract); err != nil {
		return err
	}
	for path, expected := range map[string]string{"testdata/webhooks/vectors.json": contract.Webhook.Fixture, "contracts/webhook-event-schemas.json": contract.Webhook.Schema} {
		data, e := os.ReadFile(filepath.Join(source, path))
		if e != nil {
			return e
		}
		if expected == "" || fmt.Sprintf("%x", sha256.Sum256(data)) != expected {
			return fmt.Errorf("receiving contract hash mismatch: %s", path)
		}
	}
	rateRaw, err := os.ReadFile(filepath.Join(source, "testdata/rate-limit-vectors.json"))
	if err != nil {
		return err
	}
	m := manifest{Contracts: contractRaw, ContractManifestSHA256: fmt.Sprintf("%x", sha256.Sum256(contractRaw)), RateFixtureSHA256: fmt.Sprintf("%x", sha256.Sum256(rateRaw)), SchemaVersion: 2, Module: "github.com/justworkshr/justworks-go-sdk", Version: version, Commit: commit, GoVersion: runtime.Version(), APIVersion: api, SpecSHA256: spec}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == "manifest.json" || entry.Name() == "SHA256SUMS" {
			return fmt.Errorf("artifact directory must contain only new release files")
		}
		if strings.HasPrefix(entry.Name(), "sbom-") && strings.HasSuffix(entry.Name(), ".cdx.json") {
			if err := bindSBOM(filepath.Join(dir, entry.Name()), version, commit); err != nil {
				return err
			}
		}
		f, err := os.Open(filepath.Join(dir, entry.Name()))
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		m.Artifacts = append(m.Artifacts, artifact{entry.Name(), hex.EncodeToString(h.Sum(nil))})
	}
	sort.Slice(m.Artifacts, func(i, j int) bool { return m.Artifacts[i].Name < m.Artifacts[j].Name })
	if len(m.Artifacts) == 0 {
		return fmt.Errorf("no release artifacts")
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0644); err != nil {
		return err
	}
	m.Artifacts = append(m.Artifacts, artifact{"manifest.json", fmt.Sprintf("%x", sha256.Sum256(data))})
	sort.Slice(m.Artifacts, func(i, j int) bool { return m.Artifacts[i].Name < m.Artifacts[j].Name })
	var sums strings.Builder
	for _, a := range m.Artifacts {
		fmt.Fprintf(&sums, "%s  %s\n", a.SHA256, a.Name)
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sums.String()), 0644)
}

// The source export has no .git directory. Bind the scanner's unversioned root
// component and its dependency references to this proposed release and exact
// source commit before computing artifact hashes. Third-party evidence is intact.
func bindSBOM(path, version, commit string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var bom map[string]any
	if err := json.Unmarshal(raw, &bom); err != nil {
		return err
	}
	metadata, _ := bom["metadata"].(map[string]any)
	component, _ := metadata["component"].(map[string]any)
	if component == nil || (component["name"] != "github.com/justworkshr/justworks-go-sdk" && component["name"] != "github.com/justworkshr/justworks-go-sdk/tools") {
		return fmt.Errorf("SBOM has an unexpected root module")
	}
	oldRef, _ := component["bom-ref"].(string)
	purl, _ := component["purl"].(string)
	if oldRef == "" || purl == "" {
		return fmt.Errorf("SBOM root needs a package URL and reference")
	}
	withVersion := func(value string) string {
		base, query, hasQuery := strings.Cut(value, "?")
		value = base + "@" + version
		if hasQuery {
			value += "?" + query
		}
		return value
	}
	newRef := withVersion(oldRef)
	component["version"], component["bom-ref"], component["purl"] = version, newRef, withVersion(purl)
	references, _ := component["externalReferences"].([]any)
	component["externalReferences"] = append(references, map[string]any{"type": "vcs", "url": "https://github.com/justworkshr/justworks-go-sdk/tree/" + commit})
	dependencies, _ := bom["dependencies"].([]any)
	for _, dependency := range dependencies {
		d, ok := dependency.(map[string]any)
		if !ok {
			return fmt.Errorf("invalid SBOM dependency")
		}
		if d["ref"] == oldRef {
			d["ref"] = newRef
		}
		refs, _ := d["dependsOn"].([]any)
		for i, ref := range refs {
			if ref == oldRef {
				refs[i] = newRef
			}
		}
	}
	raw, err = json.MarshalIndent(bom, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0644)
}

func constant(path, name string) (string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return "", err
	}
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, id := range value.Names {
				if id.Name == name && i < len(value.Values) {
					if literal, ok := value.Values[i].(*ast.BasicLit); ok {
						return strconv.Unquote(literal.Value)
					}
				}
			}
		}
	}
	return "", fmt.Errorf("missing %s constant", name)
}
