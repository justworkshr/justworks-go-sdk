#!/usr/bin/env bash
# Extract exactly one version section; never include Unreleased or other versions.
set -euo pipefail
task_version=${1:?supply version}
task_changelog=${2:-CHANGELOG.md}
[[ "$task_version" =~ ^v1\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$ ]] || { echo 'Use a canonical v1 version' >&2; exit 1; }
awk -v target="## $task_version" '
  /^## / { active = ($0 == target); if (active) count++; next }
  active { notes = notes $0 "\n" }
  END {
    if (count != 1 || notes !~ /[^[:space:]]/) {
      print "Changelog needs exactly one nonempty " target " section" > "/dev/stderr"
      exit 1
    }
    sub(/^\n+/, "", notes)
    sub(/\n+$/, "", notes)
    print notes
  }
' "$task_changelog"
