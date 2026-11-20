// Inventory compiled third-party modules and original license/NOTICE hashes.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/justworkshr/justworks-go-sdk/tools/internal/privatefile"
)

type licenseFile struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}
type entry struct {
	Area         string        `json:"area"`
	Module       string        `json:"module"`
	Version      string        `json:"version"`
	Platforms    []string      `json:"platforms"`
	LicenseFiles []licenseFile `json:"license_files"`
}
type inventory struct {
	Scope   string  `json:"scope"`
	Modules []entry `json:"modules"`
}

func main() {
	root := flag.String("root", "..", "SDK root")
	check := flag.Bool("check", false, "compare committed inventory")
	flag.Parse()
	if err := run(*root, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(root string, check bool) error {
	entries := map[string]*entry{}
	for _, area := range []string{"runtime", "generator"} {
		platforms := []string{"darwin", "linux", "windows"}
		dir := root
		if area == "generator" {
			platforms = []string{"linux"}
			dir = filepath.Join(root, "tools")
		}
		for _, platform := range platforms {
			cmd := exec.Command("go", "list", "-deps", "-json", "./...")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOOS="+platform, "GOARCH=amd64", "CGO_ENABLED=0")
			output, err := cmd.Output()
			if err != nil {
				return fmt.Errorf("inventory %s/%s: %w", area, platform, err)
			}
			decoder := json.NewDecoder(bytes.NewReader(output))
			for {
				var pkg struct {
					Module *struct {
						Path, Version, Dir string
						Main               bool
					}
				}
				err := decoder.Decode(&pkg)
				if err == io.EOF {
					break
				}
				if err != nil {
					return err
				}
				m := pkg.Module
				if m == nil || m.Main {
					continue
				}
				key := area + ":" + m.Path
				existing := entries[key]
				if existing == nil {
					existing = &entry{Area: area, Module: m.Path, Version: m.Version}
					entries[key] = existing
					files, err := os.ReadDir(m.Dir)
					if err != nil {
						return err
					}
					for _, file := range files {
						name := file.Name()
						upper := strings.ToUpper(name)
						if file.IsDir() || (!strings.HasPrefix(upper, "LICENSE") && !strings.HasPrefix(upper, "COPYING") && !strings.HasPrefix(upper, "NOTICE")) {
							continue
						}
						raw, err := os.ReadFile(filepath.Join(m.Dir, name))
						if err != nil {
							return err
						}
						existing.LicenseFiles = append(existing.LicenseFiles, licenseFile{Name: name, SHA256: fmt.Sprintf("%x", sha256.Sum256(raw))})
					}
				}
				found := false
				for _, known := range existing.Platforms {
					if known == platform {
						found = true
					}
				}
				if !found {
					existing.Platforms = append(existing.Platforms, platform)
				}
			}
		}
	}
	result := inventory{Scope: "Compiled runtime dependencies across darwin/linux/windows amd64 with CGO disabled; compiled generator/release-tool dependencies on linux/amd64. Excludes dependency-test-only modules, Go toolchain and one-off audit tools; release SBOMs supplement this inventory."}
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		result.Modules = append(result.Modules, *entries[key])
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := filepath.Join(root, "docs/dependency-inventory.json")
	if check {
		existing, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(existing, data) {
			return fmt.Errorf("dependency inventory drift; run go -C tools run ./cmd/inventory -root .. from SDK root")
		}
		return nil
	}
	return privatefile.WriteFile(path, data)
}
