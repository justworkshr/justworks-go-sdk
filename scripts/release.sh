#!/usr/bin/env bash
# Maintainer-invoked publishing. CI/PR workflows retain read-only permissions.
set -euo pipefail
cd "$(dirname "$0")/.."
task_mode=${1:-check}
[[ "$task_mode" == check || "$task_mode" == publish ]] || { echo 'Use check or publish' >&2; exit 1; }
task_version=${VERSION:?set VERSION=v1.0.0-rc.1}
task_commit=${COMMIT:?set COMMIT to the full reviewed main commit}
task_sign=${SIGN:-false}
task_repo=justworkshr/justworks-go-sdk
[[ "$task_version" =~ ^v1\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.(0|[1-9][0-9]*))?$ ]] || { echo 'Use a canonical v1 version' >&2; exit 1; }
[[ "$task_commit" =~ ^[0-9a-f]{40}$ ]] || { echo 'Use a full lowercase commit SHA' >&2; exit 1; }
[[ "$task_sign" == true || "$task_sign" == false ]] || { echo 'SIGN must be true or false' >&2; exit 1; }
for task_command in git gh go jq shasum; do
  command -v "$task_command" >/dev/null || { echo "Required command unavailable: $task_command" >&2; exit 1; }
done
[[ "$(git rev-parse HEAD)" == "$task_commit" ]] || { echo 'Check out the exact release commit first' >&2; exit 1; }
[[ -z "$(git status --porcelain)" ]] || { echo 'Release checkout must be clean' >&2; exit 1; }
case "$(git remote get-url --push --all origin)" in
  https://github.com/justworkshr/justworks-go-sdk|https://github.com/justworkshr/justworks-go-sdk.git|git@github.com:justworkshr/justworks-go-sdk.git|ssh://git@github.com/justworkshr/justworks-go-sdk.git) ;;
  *) echo 'origin must push to the official Justworks Go SDK repository' >&2; exit 1 ;;
esac
task_sdk_version=$(sed -n 's/^const Version = "\([^"]*\)"$/\1/p' client.go)
[[ "$task_version" == "v$task_sdk_version" ]] || { echo 'Tag and SDK Version differ; update Version through a PR' >&2; exit 1; }
git fetch --no-tags origin main
git merge-base --is-ancestor "$task_commit" FETCH_HEAD || { echo 'Only commits merged to main may be released' >&2; exit 1; }
if git show-ref --verify --quiet "refs/tags/$task_version"; then
  echo 'Version already exists locally; never overwrite a release tag' >&2
  exit 1
fi
task_remote_tags=$(git ls-remote --tags origin "refs/tags/$task_version")
[[ -z "$task_remote_tags" ]] || { echo 'Version already exists remotely; never overwrite a release tag' >&2; exit 1; }
task_run=$(gh run list --repo "$task_repo" --workflow ci.yml --branch main --event push --commit "$task_commit" --limit 1 --json databaseId,status,conclusion --jq '.[0] | select(.status == "completed" and .conclusion == "success") | .databaseId')
[[ "$task_run" =~ ^[0-9]+$ ]] || { echo 'The latest main CI run for this exact commit must finish successfully' >&2; exit 1; }
task_dir=${RELEASE_DIR:-"$PWD/dist/$task_version"}
[[ "$task_dir" == /* ]] || { echo 'RELEASE_DIR must be absolute' >&2; exit 1; }
# Always compare against a fresh download from the successful CI run, so cached
# local files or a previous build cannot replace the reviewed CI assets.
task_temp=$(mktemp -d)
trap 'rm -rf "$task_temp"' EXIT
gh run download "$task_run" --repo "$task_repo" --name "go-sdk-candidate-$task_commit" --dir "$task_temp/candidate"
./scripts/check-release-candidate.sh "$task_temp/candidate" "$task_version" "$task_commit"
./scripts/release-notes.sh "$task_version" "$task_temp/candidate/CHANGELOG.md" > "$task_temp/notes.md"
if [[ -e "$task_dir" ]]; then
  ./scripts/check-release-candidate.sh "$task_dir" "$task_version" "$task_commit"
  cmp "$task_temp/candidate/SHA256SUMS" "$task_dir/SHA256SUMS" || { echo 'Local candidate differs from CI; use a new RELEASE_DIR and review it' >&2; exit 1; }
else
  mkdir -p "$(dirname "$task_dir")"
  cp -R "$task_temp/candidate" "$task_dir"
fi
printf 'Verified %s from %s using CI run %s\n' "$task_version" "$task_commit" "$task_run"
if [[ "$task_mode" == check ]]; then
  echo 'No tags or releases created. Run make release with the same VERSION and COMMIT after release approval.'
  exit 0
fi
# All local and CI validation finishes before the first publishing operation.
# No force push, automatic tag removal, credential creation or visibility change.
if [[ "$task_sign" == true ]]; then
  git tag -s "$task_version" "$task_commit" -m "Justworks Go SDK $task_version ($task_commit)"
  git verify-tag "$task_version"
else
  git -c tag.gpgSign=false tag -a "$task_version" "$task_commit" -m "Justworks Go SDK $task_version ($task_commit)"
fi
# The server enforces Solutions ownership and immutable tags.
if ! git -c push.followTags=false push origin "refs/tags/$task_version:refs/tags/$task_version"; then
  echo 'Tag push failed. Inspect local/remote state and permissions; no tag was deleted or replaced.' >&2
  exit 1
fi
task_flags=(--verify-tag --title "Justworks Go SDK $task_version" --notes-file "$task_temp/notes.md")
if [[ "$task_version" == *-* ]]; then
  task_flags+=(--prerelease --latest=false)
else
  task_flags+=(--latest=true)
fi
if ! gh release create "$task_version" --repo "$task_repo" "${task_flags[@]}" "$task_temp/candidate/"*; then
  echo 'The tag was pushed, but GitHub release creation failed. Keep the tag; follow docs/releasing.md to finish the release without retagging.' >&2
  exit 1
fi
./scripts/verify-release.sh
