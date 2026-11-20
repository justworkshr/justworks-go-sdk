// Inspect an unpublished source-module zip. This never contacts a module proxy.
package main

import (
	"archive/zip"
	"bytes"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/justworkshr/justworks-go-sdk/tools/internal/privatefile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
	modzip "golang.org/x/mod/zip"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	versionFlag := flag.String("version", "v0.0.0-preview", "module semantic version")
	output := flag.String("output", "", "optional destination for the validated module zip")
	flag.Parse()
	if flag.NArg() != 1 {
		return fmt.Errorf("usage: checkzip [-version v1.0.0-rc.1] [-output file.zip] <source-directory>")
	}
	if !semver.IsValid(*versionFlag) || semver.Build(*versionFlag) != "" {
		return fmt.Errorf("use a module semantic version without build metadata")
	}
	source, e := filepath.Abs(flag.Arg(0))
	if e != nil {
		return e
	}
	var archive bytes.Buffer
	version := module.Version{Path: "github.com/justworkshr/justworks-go-sdk", Version: *versionFlag}
	if e = modzip.CreateFromDir(&archive, version, source); e != nil {
		return e
	}
	reader, e := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if e != nil {
		return e
	}
	prefix := version.Path + "@" + version.Version + "/"
	// Load only these literal source paths; archive entries never become disk paths.
	license, e := os.ReadFile(filepath.Join(source, "LICENSE"))
	if e != nil {
		return e
	}
	notice, e := os.ReadFile(filepath.Join(source, "NOTICE"))
	if e != nil {
		return e
	}
	expectedLicenses := map[string][]byte{"LICENSE": license, "NOTICE": notice}
	seen := map[string]bool{}
	for _, file := range reader.File {
		name, e := archiveName(file.Name, prefix)
		if e != nil {
			return e
		}
		seen[name] = true
		lower := strings.ToLower(name)
		if err := checkName(lower); err != nil {
			return fmt.Errorf("unexpected module content: %s", name)
		}
		if name == "LICENSE" || name == "NOTICE" {
			r, e := file.Open()
			if e != nil {
				return e
			}
			raw, e := io.ReadAll(r)
			r.Close()
			if e != nil {
				return e
			}
			if !bytes.Equal(raw, expectedLicenses[name]) {
				return fmt.Errorf("license content mismatch")
			}
		}
	}
	for _, required := range []string{"LICENSE", "NOTICE", "go.mod", "go.sum", "client.go", "oauth.go", "models.gen.go", "resources.gen.go", "openapi/public-api.yaml", "examples/pto-report/main.go", "webhooks.go", "webhook_models.gen.go", "rate_limits.go", "openapi/webhooks.json", "testdata/webhooks/vectors.json", "testdata/rate-limit-vectors.json", "examples/webhook-receiver/receiver.go", "examples/rate-limits/main.go"} {
		if !seen[required] {
			return fmt.Errorf("module omitted %s", required)
		}
	}
	if *output != "" {
		if err := privatefile.WriteFile(*output, archive.Bytes()); err != nil {
			return err
		}
	}
	fmt.Printf("Validated %d source-module files (%d bytes); restricted paths excluded, LICENSE/NOTICE intact\n", len(reader.File), archive.Len())
	return nil
}

func checkName(name string) error {
	for _, component := range strings.Split(name, "/") {
		if component == "tools" || component == ".git" || component == ".env" || strings.HasPrefix(component, ".env.") || strings.HasSuffix(component, ".env") || strings.HasSuffix(component, ".pem") || strings.HasSuffix(component, ".key") || (strings.Contains(component, "token") && strings.HasSuffix(component, ".json")) || component == "reports" || strings.HasSuffix(component, ".csv") {
			return fmt.Errorf("unexpected module content: %s", name)
		}
	}
	return nil
}

// Module archives use slash-separated relative names under one exact module prefix.
func archiveName(name, prefix string) (string, error) {
	relative, ok := strings.CutPrefix(name, prefix)
	if !ok || !fs.ValidPath(relative) || relative == "." || strings.ContainsAny(relative, "\\:\x00") {
		return "", fmt.Errorf("invalid module archive path: %q", name)
	}
	return relative, nil
}
