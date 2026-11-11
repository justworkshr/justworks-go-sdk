package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// Exercise real Git tags against a temporary local bare remote. GitHub and Go
// fetching are replaced at the process boundary: no production writes/network.
type releaseFixture struct {
	repo, remote, candidate, calls, commit, git, version, payload string
	changelog                                                     string
	env                                                           []string
}

func releaseCommand(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newReleaseFixture(t *testing.T, versions ...string) *releaseFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("manual release scripts support macOS/Linux; runtime SDK CI still covers Windows")
	}
	for _, command := range []string{"bash", "jq", "shasum"} {
		if _, err := exec.LookPath(command); err != nil {
			t.Fatal(err)
		}
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "release fixture")
	f := &releaseFixture{repo: filepath.Join(base, "repo"), remote: filepath.Join(base, "origin.git"), candidate: filepath.Join(base, "candidate"), calls: filepath.Join(base, "calls"), git: git}
	f.payload = "synthetic"
	f.version = "v1.0.0-rc.1"
	if len(versions) != 0 {
		f.version = versions[0]
	}
	bin := filepath.Join(base, "bin")
	for _, dir := range []string{f.repo, f.candidate, bin, filepath.Join(f.repo, "scripts")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, data string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"release.sh", "verify-release.sh", "check-release-candidate.sh", "release-notes.sh"} {
		data, err := os.ReadFile(filepath.Join("..", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(f.repo, "scripts", name), string(data), 0755)
	}
	makefile, err := os.ReadFile(filepath.Join("..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(f.repo, "Makefile"), string(makefile), 0644)
	write(filepath.Join(f.repo, "client.go"), "package justworks\nconst Version = \""+strings.TrimPrefix(f.version, "v")+"\"\n", 0644)
	releaseCommand(t, f.repo, nil, git, "init", "--bare", f.remote)
	releaseCommand(t, f.repo, nil, git, "init", "-b", "main")
	for key, value := range map[string]string{"user.name": "Release Fixture", "user.email": "release@example.invalid", "commit.gpgsign": "false", "tag.gpgsign": "false"} {
		releaseCommand(t, f.repo, nil, git, "config", key, value)
	}
	releaseCommand(t, f.repo, nil, git, "add", ".")
	releaseCommand(t, f.repo, nil, git, "commit", "-m", "synthetic source")
	f.commit = releaseCommand(t, f.repo, nil, git, "rev-parse", "HEAD")
	releaseCommand(t, f.repo, nil, git, "remote", "add", "origin", f.remote)
	releaseCommand(t, f.repo, nil, git, "push", "-u", "origin", "main")
	write(filepath.Join(bin, "git"), `#!/usr/bin/env bash
set -eu
if [[ "$1 $2" == 'remote get-url' ]]; then
  echo "${JW_TEST_ORIGIN:-https://github.com/justworkshr/justworks-go-sdk.git}"
  exit 0
fi
if [[ "$1" == ls-remote && "${JW_TEST_LSREMOTE_FAIL:-false}" == true ]]; then exit 128; fi
exec "$JW_TEST_GIT" "$@"
`, 0755)
	write(filepath.Join(bin, "gh"), `#!/usr/bin/env bash
set -eu
case "$1 $2" in
  'run list') [[ "${JW_TEST_CI:-success}" != success ]] || echo 123 ;;
  'run download')
    while [[ "$1" != --dir ]]; do shift; done
    mkdir -p "$2"
    cp "$JW_TEST_CANDIDATE/"* "$2/"
    ;;
  'release create')
    printf 'release %s\n' "$*" >> "$JW_TEST_CALLS"
    while [[ "$1" != --notes-file ]]; do shift; done
    cat "$2" >> "$JW_TEST_CALLS"
    [[ "${JW_TEST_RELEASE_FAIL:-false}" != true ]]
    ;;
  'api repos/justworkshr/justworks-go-sdk') echo "${JW_TEST_VISIBILITY:-internal}" ;;
  *) echo 'unexpected gh command' >&2; exit 90 ;;
esac
`, 0755)
	write(filepath.Join(bin, "go"), `#!/usr/bin/env bash
set -eu
printf 'go %s proxy=%s sumdb=%s private=%s\n' "$*" "$GOPROXY" "$GOSUMDB" "$GOPRIVATE" >> "$JW_TEST_CALLS"
if [[ "$1" == get && "${JW_TEST_GET_FAIL:-false}" == true ]]; then exit 1; fi
case "$1 $2" in
  'list -m') printf '{"Version":"%s"}\n' "$VERSION" ;;
  'run .') printf '%s' "${VERSION#v}" ;;
esac
`, 0755)
	write(filepath.Join(bin, "sleep"), "#!/bin/sh\nexit 0\n", 0755)
	f.env = []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "VERSION=" + f.version, "COMMIT=" + f.commit, "RELEASE_DIR=" + filepath.Join(base, "downloaded"), "SIGN=false", "JW_TEST_GIT=" + git, "JW_TEST_CANDIDATE=" + f.candidate, "JW_TEST_CALLS=" + f.calls}
	f.writeCandidate(t, f.commit)
	return f
}

func (f *releaseFixture) writeCandidate(t *testing.T, commit string) {
	t.Helper()
	names := []string{"CHANGELOG.md", "GO-LICENSE", "LICENSE", "NOTICE", "module.zip", "sbom-darwin-amd64.cdx.json", "sbom-darwin-arm64.cdx.json", "sbom-linux-amd64.cdx.json", "sbom-linux-arm64.cdx.json", "sbom-tools.cdx.json", "sbom-windows-amd64.cdx.json", "sbom-windows-arm64.cdx.json"}
	type item struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	}
	var artifacts []item
	for _, name := range names {
		data := []byte(f.payload + " " + name)
		if name == "CHANGELOG.md" {
			data = []byte("# Changelog\n\n## Unreleased\n\n- FUTURE_CHANGE\n\n## " + f.version + "\n\n### Fixed\n\n- RELEASED_CHANGE\n\n## v0.9.0\n\n- OLD_CHANGE\n")
			if f.changelog != "" {
				data = []byte(f.changelog)
			}
		}
		if err := os.WriteFile(filepath.Join(f.candidate, name), data, 0644); err != nil {
			t.Fatal(err)
		}
		artifacts = append(artifacts, item{name, fmt.Sprintf("%x", sha256.Sum256(data))})
	}
	manifest := map[string]any{"schema_version": 2, "module": "github.com/justworkshr/justworks-go-sdk", "version": f.version, "source_commit": commit, "artifacts": artifacts}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.candidate, "manifest.json"), data, 0644); err != nil {
		t.Fatal(err)
	}
	artifacts = append(artifacts, item{"manifest.json", fmt.Sprintf("%x", sha256.Sum256(data))})
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Name < artifacts[j].Name })
	var sums strings.Builder
	for _, a := range artifacts {
		fmt.Fprintf(&sums, "%s  %s\n", a.SHA256, a.Name)
	}
	if err := os.WriteFile(filepath.Join(f.candidate, "SHA256SUMS"), []byte(sums.String()), 0644); err != nil {
		t.Fatal(err)
	}
}

func (f *releaseFixture) run(t *testing.T, success bool, args ...string) string {
	t.Helper()
	cmd := exec.Command("bash", args...)
	cmd.Dir, cmd.Env = f.repo, append(os.Environ(), f.env...)
	out, err := cmd.CombinedOutput()
	if (err == nil) != success {
		t.Fatalf("success=%v, got %v\n%s", success, err, out)
	}
	return string(out)
}

func (f *releaseFixture) remoteTag(t *testing.T) string {
	t.Helper()
	return releaseCommand(t, f.repo, nil, f.git, "ls-remote", "origin", "refs/tags/"+f.version+"^{}")
}

func TestReleaseCheckAndPublish(t *testing.T) {
	for _, tc := range []struct{ visibility, version string }{{"internal", "v1.0.0-rc.1"}, {"public", "v1.0.0-rc.1"}, {"public", "v1.0.0"}} {
		t.Run(tc.visibility+tc.version, func(t *testing.T) {
			f := newReleaseFixture(t, tc.version)
			f.env = append(f.env, "JW_TEST_VISIBILITY="+tc.visibility, "GOPROXY=https://unused.invalid", "GOPRIVATE=*", "GOSUMDB=off")
			f.run(t, true, "scripts/release.sh", "check")
			if f.remoteTag(t) != "" {
				t.Fatal("check published a tag")
			}
			f.run(t, true, "scripts/release.sh", "publish")
			if !strings.HasPrefix(f.remoteTag(t), f.commit+"\t") {
				t.Fatal("tag did not bind exact commit")
			}
			log, err := os.ReadFile(f.calls)
			if err != nil {
				t.Fatal(err)
			}
			want := "proxy=direct sumdb=off private=github.com/justworkshr/justworks-go-sdk"
			if tc.visibility == "public" {
				want = "proxy=https://proxy.golang.org sumdb=sum.golang.org private="
			}
			if !strings.Contains(string(log), "RELEASED_CHANGE") || strings.Contains(string(log), "FUTURE_CHANGE") || strings.Contains(string(log), "OLD_CHANGE") {
				t.Fatal("published notes contain the wrong changelog sections")
			}
			if !strings.Contains(string(log), want) || !strings.Contains(string(log), "--verify-tag") {
				t.Fatalf("incorrect publishing/installation behavior: %s", log)
			}
			if strings.Contains(tc.version, "-") {
				if !strings.Contains(string(log), "--prerelease") || !strings.Contains(string(log), "--latest=false") {
					t.Fatal("prerelease marked stable/latest")
				}
			} else if strings.Contains(string(log), "--prerelease") || !strings.Contains(string(log), "--latest=true") {
				t.Fatal("stable release not marked latest")
			}
			f.run(t, false, "scripts/release.sh", "publish")
		})
	}
}

func TestReleaseRejectsBeforeTagging(t *testing.T) {
	for _, scenario := range []string{"dirty", "unmerged", "ci-failed", "remote-check-failed", "version", "origin", "local-tag", "remote-tag", "hash", "wrong-source", "unexpected-asset", "missing-notes", "empty-notes", "duplicate-notes"} {
		t.Run(scenario, func(t *testing.T) {
			f := newReleaseFixture(t)
			switch scenario {
			case "dirty":
				if err := os.WriteFile(filepath.Join(f.repo, "untracked"), []byte("dirty"), 0644); err != nil {
					t.Fatal(err)
				}
			case "unmerged":
				releaseCommand(t, f.repo, nil, f.git, "commit", "--allow-empty", "-m", "unmerged")
				f.env = append(f.env, "COMMIT="+releaseCommand(t, f.repo, nil, f.git, "rev-parse", "HEAD"))
			case "remote-check-failed":
				f.env = append(f.env, "JW_TEST_LSREMOTE_FAIL=true")
			case "ci-failed":
				f.env = append(f.env, "JW_TEST_CI=failure")
			case "version":
				f.env = append(f.env, "VERSION=v1.2.3")
			case "origin":
				f.env = append(f.env, "JW_TEST_ORIGIN=https://github.com/example/fork.git")
			case "local-tag", "remote-tag":
				releaseCommand(t, f.repo, nil, f.git, "tag", "-a", "v1.0.0-rc.1", "-m", "existing")
				if scenario == "remote-tag" {
					releaseCommand(t, f.repo, nil, f.git, "push", "origin", "refs/tags/v1.0.0-rc.1")
					releaseCommand(t, f.repo, nil, f.git, "tag", "-d", "v1.0.0-rc.1")
				}
			case "hash":
				if err := os.WriteFile(filepath.Join(f.candidate, "module.zip"), []byte("altered"), 0644); err != nil {
					t.Fatal(err)
				}
			case "wrong-source":
				f.writeCandidate(t, strings.Repeat("a", 40))
			case "missing-notes", "empty-notes", "duplicate-notes":
				f.changelog = "# Changelog\n\n## Unreleased\n\n- pending\n"
				if scenario == "empty-notes" {
					f.changelog += "\n## " + f.version + "\n  \n"
				}
				if scenario == "duplicate-notes" {
					f.changelog += "\n## " + f.version + "\nfirst\n\n## " + f.version + "\nsecond\n"
				}
				f.writeCandidate(t, f.commit)
			case "unexpected-asset":
				if err := os.WriteFile(filepath.Join(f.candidate, "extra.txt"), []byte("unexpected"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			f.run(t, false, "scripts/release.sh", "publish")
			if scenario != "remote-tag" && f.remoteTag(t) != "" {
				t.Fatal("rejected release published a tag")
			}
			if _, err := os.Stat(f.calls); !os.IsNotExist(err) {
				t.Fatal("rejected release reached GitHub publishing or module fetching")
			}
		})
	}
}

func TestReleaseKeepsTagAfterGitHubFailure(t *testing.T) {
	f := newReleaseFixture(t)
	f.env = append(f.env, "JW_TEST_RELEASE_FAIL=true")
	out := f.run(t, false, "scripts/release.sh", "publish")
	if !strings.Contains(out, "Keep the tag") || !strings.HasPrefix(f.remoteTag(t), f.commit+"\t") {
		t.Fatal("interrupted publishing lost immutable tag or recovery guidance")
	}
	f.run(t, false, "scripts/release.sh", "publish")
}

func TestReleaseOptionalSigning(t *testing.T) {
	f := newReleaseFixture(t)
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(t.TempDir(), "fixture-signing-key")
	releaseCommand(t, f.repo, nil, keygen, "-t", "ed25519", "-N", "", "-C", "release-test", "-f", key)
	public, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	allowed := key + ".allowed"
	if err := os.WriteFile(allowed, []byte("release@example.invalid "+string(public)), 0600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"gpg.format": "ssh", "user.signingkey": key, "gpg.ssh.allowedSignersFile": allowed} {
		releaseCommand(t, f.repo, nil, f.git, "config", k, v)
	}
	f.env = append(f.env, "SIGN=true")
	f.run(t, true, "scripts/release.sh", "publish")
	releaseCommand(t, f.repo, nil, f.git, "verify-tag", "v1.0.0-rc.1")
}

func TestReleaseRejectsResealedLocalCandidate(t *testing.T) {
	f := newReleaseFixture(t)
	f.run(t, true, "scripts/release.sh", "check")
	forged := *f
	forged.candidate = filepath.Join(filepath.Dir(f.candidate), "downloaded")
	forged.payload = "forged"
	forged.writeCandidate(t, f.commit)
	out := f.run(t, false, "scripts/release.sh", "publish")
	if f.remoteTag(t) != "" || !strings.Contains(out, "Local candidate differs from CI") {
		t.Fatal("locally resealed assets replaced CI artifacts")
	}
}

func TestReleaseVerificationFailureKeepsPublishedTag(t *testing.T) {
	for _, scenario := range []string{"visibility-unknown", "install-failed"} {
		t.Run(scenario, func(t *testing.T) {
			f := newReleaseFixture(t)
			if scenario == "visibility-unknown" {
				f.env = append(f.env, "JW_TEST_VISIBILITY=unknown")
			} else {
				f.env = append(f.env, "JW_TEST_GET_FAIL=true")
			}
			out := f.run(t, false, "scripts/release.sh", "publish")
			if !strings.HasPrefix(f.remoteTag(t), f.commit+"\t") {
				t.Fatal("verification failure removed tag")
			}
			log, err := os.ReadFile(f.calls)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "visibility-unknown" && strings.Contains(string(log), "go ") {
				t.Fatal("unknown visibility attempted module fetching")
			}
			if scenario == "install-failed" && (!strings.Contains(out, "rerun make verify-release") || strings.Count(string(log), "go get ") != 3) {
				t.Fatal("installation retries/recovery guidance lost")
			}
		})
	}
}

func TestReleaseMakeTargets(t *testing.T) {
	f := newReleaseFixture(t)
	releaseCommand(t, f.repo, f.env, "make", "release-check", "release", "verify-release")
	if !strings.HasPrefix(f.remoteTag(t), f.commit+"\t") {
		t.Fatal("make targets did not release exact fixture commit")
	}
}
