# Go module delivery

The module path is `github.com/justworks-petri/justworks-go-sdk`; the root package
is `justworks`. Go distributes source modules from Git tags/commits, rather than
uploading a wheel or publishing an npm archive. Generated code, go.mod/go.sum,
LICENSE and NOTICE ship with the module. The nested tools module is excluded.

## Private preview

Keep the repository private pending SOL-22. Set `GOPRIVATE=github.com/justworks-petri/*`
and configure authenticated Git before fetching; this bypasses public proxies and
the public checksum service for the private path. Consumers should pin a reviewed
full commit SHA (`go get github.com/justworks-petri/justworks-go-sdk@<commit>`),
which resolves to a reproducible pseudo-version. No tags/releases are created by
CI and no public proxy or pkg.go.dev request is part of this preview.

A local clean-consumer test can instead use `go mod edit -replace` with the checkout
path, followed by `go mod tidy` and `go run .` from a different temporary module.
`go -C tools run ./cmd/checkzip <source-dir>` validates a source module zip without
publishing it. CI exercises both on each supported runtime.

## Before public distribution

Record named Security/Legal approval (SOL-22) for this repository, embedded
OpenAPI/API documentation, ownership, Apache-2.0 text, NOTICE, dependency license
inventory, examples and contribution policy. Apache-2.0 source licensing does not
establish approval to change repository visibility or release packages. Do not
claim that the API contract or third-party dependencies are relicensed by NOTICE.

Verify first-run/repeat/headless/revoked consent against a registered synthetic
staging company, intended-company identity, scopes, pagination, an authorized
synthetic write, and real supported OS credential stores. Company-key support
needs separate backend availability and authenticated acceptance. Fixtures and
`doctor` do not complete these gates.

For a reviewed release, rerun tests/race/vet, deterministic generation, runtime
and tools vulnerability checks, license/SBOM review, source-zip content and clean
module consumption. Record source SHA, API version/hash, dependency inventory and
provenance. Review the source-history export before making anything public.

Protect main and the `v*` tag namespace with organization-controlled reviewers,
release identity and least privilege. Release a reviewed immutable annotated/
signed `v0.x.y` prerelease tag first; do not move published tags. Once public,
Go proxies/checksum services may retain module content indefinitely. Source or
credentials cannot be recalled by deleting a GitHub tag.

The v0/v1 import path has no major suffix. A breaking v2 release requires a `/v2`
module and matching import/tag convention. Use semver/changelogs, compatibility
review and a documented deprecation policy. Yank/retraction guidance can use
`retract` in a later go.mod; it does not erase cached code. Security incidents
require credential rotation/revocation, a patched immutable release and an advisory.

No automatic public publishing workflow is installed. Branch/tag protections,
SBOM/provenance release automation and public contribution operations must be
configured and verified as part of the approved release plan.
