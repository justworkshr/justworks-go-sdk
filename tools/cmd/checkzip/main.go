// Inspect an unpublished source-module zip. This never contacts a module proxy.
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"golang.org/x/mod/module"
	modzip "golang.org/x/mod/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: checkzip <source-directory>")
	}
	source, e := filepath.Abs(os.Args[1])
	if e != nil {
		return e
	}
	var archive bytes.Buffer
	version := module.Version{Path: "github.com/justworks-petri/justworks-go-sdk", Version: "v0.0.0-preview"}
	if e = modzip.CreateFromDir(&archive, version, source); e != nil {
		return e
	}
	reader, e := zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
	if e != nil {
		return e
	}
	prefix := version.Path + "@" + version.Version + "/"
	seen := map[string]bool{}
	for _, file := range reader.File {
		name := strings.TrimPrefix(file.Name, prefix)
		seen[name] = true
		lower := strings.ToLower(name)
		if strings.HasPrefix(name, "tools/") || strings.HasPrefix(name, ".git/") || strings.HasSuffix(lower, ".env") || strings.Contains(lower, "tokens.json") || strings.HasSuffix(lower, ".csv") {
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
			expected, e := os.ReadFile(filepath.Join(source, name))
			if e != nil {
				return e
			}
			if !bytes.Equal(raw, expected) {
				return fmt.Errorf("license content mismatch")
			}
		}
	}
	for _, required := range []string{"LICENSE", "NOTICE", "go.mod", "go.sum", "client.go", "oauth.go", "models.gen.go", "resources.gen.go", "openapi/public-api.yaml", "examples/pto-report/main.go"} {
		if !seen[required] {
			return fmt.Errorf("module omitted %s", required)
		}
	}
	fmt.Printf("Validated %d source-module files (%d bytes); tools/secrets excluded, LICENSE/NOTICE intact\n", len(reader.File), archive.Len())
	return nil
}
