#!/usr/bin/env bash
# Build review artifacts from a clean, exact Git commit. Never tag or publish.
set -euo pipefail
cd "$(dirname "$0")/.."
task_tag=${1:?usage: prepare-release.sh v1.0.0-rc.1 FULL_COMMIT ABSOLUTE_OUTPUT_DIR}
task_commit=${2:?supply the reviewed full commit}
task_output=${3:?supply a new absolute output directory}
[[ "$task_tag" =~ ^v1\.[0-9]+\.[0-9]+(-(alpha|beta|rc)\.[0-9]+)?$ ]] || { echo 'Use a canonical v1 release tag' >&2; exit 1; }
[[ "$task_commit" =~ ^[0-9a-f]{40}$ ]] || { echo 'Use a full source commit' >&2; exit 1; }
[[ "$(git rev-parse HEAD)" == "$task_commit" ]] || { echo 'Source commit is not HEAD' >&2; exit 1; }
[[ -z "$(git status --porcelain)" ]] || { echo 'Commit source changes before preparing a release' >&2; exit 1; }
[[ "$task_output" == /* && ! -e "$task_output" ]] || { echo 'Use a new absolute artifact directory' >&2; exit 1; }
task_sdk_version=$(sed -n 's/^const Version = "\([^"]*\)"$/\1/p' client.go)
[[ "$task_tag" == "v$task_sdk_version" ]] || { echo 'Tag and SDK Version differ' >&2; exit 1; }
task_temp=$(mktemp -d)
trap 'rm -rf "$task_temp"' EXIT
mkdir "$task_output" "$task_temp/source" "$task_temp/bin" "$task_temp/unpacked"
# Only tracked source can enter the artifact, even when ignored credentials exist.
git archive "$task_commit" | tar -x -C "$task_temp/source"
go -C tools run ./cmd/checkzip -version "$task_tag" -output "$task_output/module.zip" "$task_temp/source"
unzip -q "$task_output/module.zip" -d "$task_temp/unpacked"
task_module="$task_temp/unpacked/github.com/justworks-petri/justworks-go-sdk@$task_tag"
(cd "$task_module" && go test ./... && bash ./scripts/check-consumer.sh)
# Build the audit tool for the host before selecting target platforms.
GOBIN="$task_temp/bin" go install github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@v1.12.0
for task_target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  task_os=${task_target%/*}
  task_arch=${task_target#*/}
  GOOS="$task_os" GOARCH="$task_arch" "$task_temp/bin/cyclonedx-gomod" mod -licenses -std -type library -json -output "$task_output/sbom-$task_os-$task_arch.cdx.json" "$task_module"
done
"$task_temp/bin/cyclonedx-gomod" mod -licenses -std -test -type application -json -output "$task_output/sbom-tools.cdx.json" "$task_temp/source/tools"
cp "$(go env GOROOT)/LICENSE" "$task_output/GO-LICENSE"
cp "$task_temp/source/LICENSE" "$task_temp/source/NOTICE" "$task_temp/source/CHANGELOG.md" "$task_output/"
go -C tools run ./cmd/releaseinfo -version "$task_tag" -commit "$task_commit" -source "$task_temp/source" -dir "$task_output"
printf 'Prepared %s from %s in %s\n' "$task_tag" "$task_commit" "$task_output"
