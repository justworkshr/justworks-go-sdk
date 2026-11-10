#!/usr/bin/env bash
# Validate a downloaded CI candidate before any tag or release is created.
set -euo pipefail
task_dir=${1:?supply candidate directory}
task_version=${2:?supply version}
task_commit=${3:?supply full commit}
cd "$task_dir"
# Only these ordinary release assets can be uploaded or used as checksum paths.
task_names='["CHANGELOG.md","GO-LICENSE","LICENSE","NOTICE","module.zip","sbom-darwin-amd64.cdx.json","sbom-darwin-arm64.cdx.json","sbom-linux-amd64.cdx.json","sbom-linux-arm64.cdx.json","sbom-tools.cdx.json","sbom-windows-amd64.cdx.json","sbom-windows-arm64.cdx.json"]'
if ! jq -e --arg version "$task_version" --arg commit "$task_commit" --argjson names "$task_names" '
  .schema_version == 2 and .module == "github.com/justworkshr/justworks-go-sdk" and
  .version == $version and .source_commit == $commit and
  ([.artifacts[].name] | sort) == ($names | sort) and
  all(.artifacts[]; .sha256 | test("^[0-9a-f]{64}$"))
' manifest.json >/dev/null; then
  echo 'Candidate identity or asset inventory does not match the requested version/commit' >&2
  exit 1
fi
for task_file in * .[!.]* ..?*; do
  [[ -e "$task_file" || -L "$task_file" ]] || continue
  [[ -f "$task_file" && ! -L "$task_file" ]] || { echo 'Candidate contains a non-regular file' >&2; exit 1; }
  if ! jq -e --arg name "$task_file" --argjson names "$task_names" '$name == "manifest.json" or $name == "SHA256SUMS" or ($names | index($name)) != null' <<< '{}' >/dev/null; then
    echo 'Candidate contains an unexpected asset' >&2
    exit 1
  fi
done
task_sums=$(mktemp)
trap 'rm -f "$task_sums"' EXIT
jq -r '.artifacts[] | .sha256 + "  " + .name' manifest.json > "$task_sums"
printf '%s  manifest.json\n' "$(shasum -a 256 manifest.json | cut -d ' ' -f 1)" >> "$task_sums"
LC_ALL=C sort -k2,2 "$task_sums" -o "$task_sums"
cmp "$task_sums" SHA256SUMS || { echo 'Candidate checksum inventory differs' >&2; exit 1; }
shasum -a 256 -c "$task_sums"
