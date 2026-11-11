#!/usr/bin/env bash
# Check real versioned consumption with no local replacement or SDK API traffic.
set -euo pipefail
cd "$(dirname "$0")/.."
task_version=${VERSION:?set VERSION}
task_commit=${COMMIT:?set COMMIT}
[[ "$task_version" =~ ^v1\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$ && "$task_commit" =~ ^[0-9a-f]{40}$ ]] || { echo 'Use a v1 version and full commit SHA' >&2; exit 1; }
task_repo=justworkshr/justworks-go-sdk
task_module=github.com/$task_repo
task_remote=$(git ls-remote origin "refs/tags/$task_version^{}")
[[ "${task_remote%%[[:space:]]*}" == "$task_commit" ]] || { echo 'Remote annotated tag does not point at the expected commit' >&2; exit 1; }
task_visibility=$(gh api "repos/$task_repo" --jq .visibility)
case "$task_visibility" in
  public)
    export GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org GOPRIVATE= GONOPROXY= GONOSUMDB=
    ;;
  private|internal)
    # Never disclose an internal module/version to public proxies or checksum services.
    export GOPROXY=direct GOSUMDB=off GOPRIVATE="$task_module" GONOPROXY="$task_module" GONOSUMDB="$task_module"
    ;;
  *) echo 'Cannot determine repository visibility; no module fetch attempted' >&2; exit 1 ;;
esac
task_temp=$(mktemp -d)
trap 'rm -rf "$task_temp"' EXIT
export GOENV=off GOFLAGS= GOTOOLCHAIN=auto GOWORK=off GOMODCACHE="$task_temp/module-cache"
cd "$task_temp"
go mod init example.com/justworks-release-check
# Proxies may need time to observe a new tag. A failure never removes the release.
task_fetched=false
for task_attempt in 1 2 3; do
  if go get "$task_module@$task_version"; then
    task_fetched=true
    break
  fi
  if [[ "$task_attempt" != 3 ]]; then sleep 10; fi
done
[[ "$task_fetched" == true ]] || { echo 'Version published but installation could not be verified; rerun make verify-release. Do not retag.' >&2; exit 1; }
go list -m -json "$task_module" | jq -e --arg version "$task_version" '.Version == $version and .Replace == null' >/dev/null
cat > main.go <<'GO'
package main
import (
    "fmt"
    jw "github.com/justworkshr/justworks-go-sdk"
)
func main() { fmt.Print(jw.Version) }
GO
[[ "$(go run .)" == "${task_version#v}" ]] || { echo 'Installed SDK Version differs from tag' >&2; exit 1; }
printf 'Verified clean %s consumption of %s at %s\n' "$task_visibility" "$task_version" "$task_commit"
