# Release a Go module

The root module is `github.com/justworkshr/justworks-go-sdk`, package
`justworks`. Go distributes source from immutable Git commits/tags. There is no
separate registry upload. Go proxies and checksum services can retain fetched
versions indefinitely. The v1 import path has no suffix; a breaking v2 requires
`/v2` in the module/import paths and matching tags.

## Current candidate

`v1.0.0-rc.1` prepares the first stable Go API against Public API **1.39.1**. The
repository is internal to Justworks, with no published tag. Apache-2.0 covers owned SDK
code/examples; public distribution still needs the named approvals in SOL-22.
Company API keys are fixture-tested until backend availability is confirmed.

While internal, set `GOPRIVATE=github.com/justworkshr/*` and authenticated Git
before fetching. Pin a full reviewed commit with `go get <module>@<commit>`;
Go resolves it to a pseudo-version. Do not query public proxies or pkg.go.dev for
the private path.

## CI and candidate delivery

Pull requests and main pushes run:

- Tests and race detection on Linux Go 1.26/1.27, macOS and Windows Go 1.27;
  generator/release-tool tests, builds and an independent consuming module.
- `gofmt`, `go vet`, pinned Staticcheck and Actionlint; both module locks must
  survive `go mod tidy -diff`, and generation must leave no diff.
- Runtime/generator vulnerability checks, a redacted full-history secret scan,
  and source-module/Apache LICENSE/NOTICE content checks with tested release artifacts.

The aggregate **CI checks** job fails if any required job fails or is skipped.
All jobs have timeouts; workflow permissions are read-only. Actions and audit tools
are pinned. PR jobs receive no API or publishing secrets. Configure branch rules
to require **CI checks**; a workflow file cannot enforce branch protection itself.

### Repository protections

The repository has active GitHub rulesets for:

- `main`: require pull requests, at least one approving review, dismissal of stale
  approvals after new commits, resolved review conversations, and the **CI checks**
  status check. Retain the organization CodeQL rule. Block force pushes/deletion.
- `v*` tags: only the `justworkshr/solutions` team can bypass the creation
  restriction. A separate ruleset prevents updates/deletion with no bypass actors,
  including that team. Solutions has repository write access; PR workflows have
  read-only permissions and no release authority.

The rulesets are **SDK main review and CI**, **SDK release tag creation**, and
**SDK immutable release tags**. The branch rule has no bypass actors. These controls
live in GitHub settings; source files do not enforce them. Verify the active rules
and team membership before the first tag or visibility change. If a version needs
a correction, ship a new version. Emergency rule changes require a repository
administrator and should be reviewed and recorded; do not move a published tag.

Run **Prepare release candidate** from the exact reviewed branch/commit with a
version matching `client.go`. It reuses the full CI workflow; its packaging job:

1. Requires a clean checkout and exact full source SHA; exports tracked Git files.
2. Builds and inspects a Go module zip; excludes the nested tools module and
   credential/report file patterns; verifies required runtime/license files.
3. Unpacks that actual zip and runs its tests and an external consumer.
4. Produces CycloneDX SBOMs for macOS/Linux/Windows on amd64/arm64, plus the
   separate build/tools module, including standard library and detected license
   evidence. Root components are bound to the candidate version/source commit; the
   toolchain LICENSE is included separately. Review license evidence and unknowns;
   automated detection is not approval.
5. Writes source/API identity, generator-input/fixture hashes, toolchain version and SHA256 hashes in a manifest
   and checksums, then uploads the candidate for 30 days.

PR/main CI also prepares these artifacts for every tested source revision. The
workflow creates no tags/releases, grants no publishing authority and does
not change repository visibility. Download/retain the reviewed artifact before
expiry. Its GitHub run ties the manifest to the source revision; this is build
traceability, not a cryptographically signed provenance attestation.

The same preparation runs locally after committing the candidate:

```sh
./scripts/prepare-release.sh v1.0.0-rc.1 "$(git rev-parse HEAD)" /absolute/new/candidate
cd /absolute/new/candidate
shasum -a 256 -c SHA256SUMS
```

Use a new output directory outside the checkout (or within ignored `dist/`).
Audit tools need network access; they are not SDK runtime dependencies.

## Approve and publish

Before creating a tag or changing visibility:

- Complete [live acceptance](acceptance.md), including an independent first-use
  pilot, intended-company checks, scoped synthetic reads/write restoration and
  supported native credential stores. Keep employee data and credentials out of
  review artifacts. `doctor` and fixtures do not establish authenticated access.
- Record Security/Legal approval in SOL-22 for the exact repository/source baseline,
  embedded OpenAPI/docs/examples, Apache-2.0/NOTICE, dependency licenses, package
  identity, publisher terms and contribution policy. Review all existing history,
  branches, issues and artifacts or publish a separately reviewed clean export.
- Name primary/backup maintainers, support/security reporting routes and account
  recovery owners. Configure/verify branch review and protected `v*` tags under
  company release ownership. No protections or approvals are inferred from CI.
- Review the candidate's hashes/SBOMs, source history scan and release notes.
  Resolve blockers under policy. Bind approval to the exact full commit; a later
  code change needs fresh validation. Configure signing/provenance under the
  approved company identity before claiming a signed or attested release.

## Version review

The change author proposes the version bump and describes exported API/behavior
changes in the release PR. A Solutions maintainer reviews compatibility with the
last published tag (or approves the initial API baseline for the first release).
The maintainer approves patch versions for compatible fixes, minor versions for
compatible additions, and a new major module path for breaking changes after v1.
Treat exported structs, method signatures, defaults and authentication behavior as
part of that review. Optional API-diff tools can help; passing tests alone does not
establish compatibility. The current publishing helper supports v1 tags only; a v2
requires a separately reviewed module-path and release-tooling change.

The targets check version syntax and agreement with `client.go`; they do not infer
SemVer compatibility or choose a bump from commits. Conventional Commits are not
required or enforced. Version selection remains a maintainer decision.

Before merging a release PR, move its entries from `Unreleased` into one nonempty
`## vX.Y.Z` section (including a prerelease suffix when applicable). `release-check`
requires that section. GitHub release notes include only its contents; the complete
changelog remains a supplementary asset. Git tags publish Go versions; a GitHub
release is supplementary, though the convenience target creates one.

## Publish from your machine

Publishing uses your existing Git/GitHub authentication and Solutions team access;
no release App, stored publishing token or write-enabled CI job is needed. Requires
macOS/Linux, Bash, Make, Git, GitHub CLI (`gh`), Go, `jq` and `shasum`. Authenticate
`gh` and Git for this repository before running the targets.

1. Update `Version` in `client.go` and the version-specific changelog section
   through a PR, complete the maintainer compatibility/version review, then merge it.
2. Check out that exact merged commit with a clean working tree. Wait for its main
   CI run to finish successfully and complete the release approvals above.
3. Review and publish using the full commit SHA:

```sh
make release-check VERSION=v1.0.0-rc.1 COMMIT=<full-reviewed-main-sha>
make release VERSION=v1.0.0-rc.1 COMMIT=<full-reviewed-main-sha>
```

`release-check` downloads the successful main CI run's exact-source candidate to
`dist/<version>/` and checks its source/version, asset inventory, all hashes and
version-specific changelog notes.
`release` repeats those checks against a fresh CI download, creates an annotated
Git tag, pushes only that tag, and creates the matching GitHub release with those
same CI assets. Prereleases are marked as such; stable releases become GitHub's
latest release. The commands reject dirty/unmerged source, mismatched versions,
failed/pending main CI and any existing local/remote version tag. `RELEASE_DIR` can
select a different absolute output directory; existing files must match CI. If CI
artifacts have expired, rerun that main CI run and review its new candidate.

For a signed tag, add `SIGN=true` to `make release`. This uses your existing Git
signing configuration and verifies the signature before pushing. Signing is
optional for Go modules; use the approved company identity if signing is required
by the release approval. The targets do not create or store keys, claim GitHub
signature verification, change visibility or record Legal/Security approval.

A tag makes the version available to Go, even before the GitHub release finishes.
The final check installs and compiles a clean consumer without local replacements
or API calls. Public repos use the real Go proxy/checksum service; internal/private
repos use authenticated direct Git without disclosing the module/version to public
services. Repository visibility stays unchanged.

### Recover an interrupted release

Never delete/move the tag to retry. If pushing failed, inspect local and remote tag
state first. If the tag exists remotely at the reviewed commit but GitHub release
creation failed, revalidate the retained candidate and finish only that step:

```sh
./scripts/check-release-candidate.sh dist/v1.0.0-rc.1 v1.0.0-rc.1 <full-reviewed-main-sha>
./scripts/release-notes.sh v1.0.0-rc.1 dist/v1.0.0-rc.1/CHANGELOG.md > /tmp/justworks-release-notes.md
gh release create v1.0.0-rc.1 --repo justworkshr/justworks-go-sdk --verify-tag \
  --prerelease --latest=false --title "Justworks Go SDK v1.0.0-rc.1" \
  --notes-file /tmp/justworks-release-notes.md dist/v1.0.0-rc.1/*
```

For a stable version, omit `--prerelease` and use `--latest=true`. If the GitHub
release already exists, do not recreate or replace its assets. For an interrupted
installation check or proxy propagation delay, rerun only:

```sh
make verify-release VERSION=v1.0.0-rc.1 COMMIT=<full-reviewed-main-sha>
```

After acceptance of the preview, change `Version` to `1.0.0` through a new PR and
repeat this process with `v1.0.0` and its new source SHA. Never reuse rc artifacts
for another version or source commit.

Once the first tag is actually available, update the README to lead with
`go get github.com/justworkshr/justworks-go-sdk@v1.0.0-rc.1` (or the actual released
version); keep commit-SHA installation as the pre-tag fallback. Do not advertise an
unpublished tag as installable.

After public publication, verify a clean `go get <module>@<tag>` through the real
Go proxy/checksum service, inspect the resulting version/sums/license metadata,
and run the examples outside this checkout. Record the tag/SHA, candidate digest,
approvals and installation result in the release record. Local/mock publication
tests do not establish a successful live release or consumer installation; only
recorded results from the first actual publication do. This private preparation
does not make any public proxy requests.

Never rewrite a published tag. Fix defects with a new immutable version; use a
later go.mod `retract` directive when needed. Retractions do not recall source
copies. Credential exposure also requires rotation/revocation, containment and an
advisory through the approved incident process.

## Webhook and rate-limit acceptance

Webhook helpers support the format described in [webhooks](webhooks.md); deployed
acceptance remains unverified. Rate quota/budget scope belongs to the Public API's
OpenAPI definition, not a parallel SDK policy file. This change does not update the
pinned API version. Candidate manifests record ordinary source/API/artifact identity
and hashes for receiving-model input and independent test fixtures. Run their tests
and receiver failure cases before release. Refresh the dependency inventory after
dependency changes; CI compares it deterministically. Record unexecuted platform,
hosted and live checks alongside the existing release approvals.
