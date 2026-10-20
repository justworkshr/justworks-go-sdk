#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
# Include generated code and the separate generator module.
task_unformatted=$(git ls-files -z '*.go' | xargs -0 gofmt -l)
if [[ -n "$task_unformatted" ]]; then
  printf 'Run gofmt on these files:\n%s\n' "$task_unformatted" >&2
  exit 1
fi
