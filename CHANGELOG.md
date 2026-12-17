# Changelog

## Unreleased

## v1.1.0

### Added

- Refresh the checksum-pinned public OpenAPI contract from 1.39.1 to 1.103.0;
  generate typed coverage for all 43 operations (15 added).
- Add benefits plans, offerings and enrollments; member creation and member benefits;
  time-off request reads, updates and cancellation; webhook listing, resume and simulation.
- Add `Members.UpdateAndGet` for the returned member and `TimeOff.BalancesReportPage`
  / `IterBalancesReportPage` for the newly paginated balance report.
- Preserve member-creation union discriminator, inherited fields and unknown JSON fields.

### Compatibility

- Retain v1.0.0 model names, field names, date/null representations and method signatures.
  `Members.Update` and `TimeOff.BalancesReport` remain available with their original signatures.
- Use a minor release for the added public API surface; API contract and SDK versions
  remain independent. Existing release tags are unchanged.

### Security

- Require patched Go 1.26.12+ / 1.27.5+ and update CI to address standard-library
  advisories GO-2026-7049, GO-2026-7051 and GO-2026-7052.

### Documentation

- Update public installation instructions and package-documentation links; GitHub
  authentication and `GOPRIVATE` are no longer required for this public module.


## v1.0.0

Initial v1 release of the internal Justworks Go SDK.
SDK versions are independent of the public API revision.

### Changes

- Lead documentation and executable examples with explicit `Config` / `New` setup.

- Add maintainer-invoked `make release-check`, `make release` and `make verify-release`
  targets using exact successful main CI artifacts, immutable version tags, optional
  Git signing and clean public/private consumption checks. CI stays read-only.

- Bound retry coordinator waits by the remaining retry budget and recheck before
  sending; retain prior response metadata/transport causes and release unused permits.
- Publish Justworks' existing private security-reporting contact and mark webhook
  receiving experimental until deployed signature compatibility is verified.

- Add webhook verification helpers, independently signed fixtures, typed receiving
  models and a durable receiver example. Deployed compatibility remains unverified.
- Add typed rate-limit metadata, shared cancelable coordination/hooks and correct
  server-minimum retry handling, including overflow fail-closed behavior.
- Preserve complete OAuth responses and avoid constructing managed stores in
  stateless helper/provider/static-token/API-key paths.
- Preserve arbitrary OAuth settings JSON numbers without float conversion.
- Include generator-input/fixture hashes in release artifacts and validate
  generator/dependency inventory drift.

### Contract and compatibility

- Pin public OpenAPI **1.39.1**, covering all **28 public operations**.
- PTO approval/decline now returns `Response[TimeOffRequest]` with authoritative
  status/review notes, matching the live API's 200 response. Adds optional private
  review notes and paystub compensated-minute fields.
- Removes `Company.Jurisdictions`, `Jurisdiction` and `ListJurisdictionsResponse`
  because that operation/schemas were removed from the public contract. This and
  the PTO response change break the earlier untagged alpha API before v1 freezes.
- Retains native models, future fields/enums, nullable values, lazy pagination,
  response metadata, context-aware transport and bounded eligible GET retries.

### Authentication and reliability

- Managed first-use state/S256 consent, platform storage and serialized rotating
  refresh; GET-only API keys and partner-owned token integrations remain supported.
- Scopes are optional: omit the OAuth `scope` parameter by default to use the
  authorization server's registered-app permissions. Explicit subsets remain
  supported and checked; existing grants retain their permissions until reconnect.
- Finishes the browser callback response before shutdown, fixing an intermittent
  first-consent connection reset.
- Keeps manual consent available after automatic browser-launch failure when
  instructions are enabled; canceled openers preserve the context error.
- Persists managed token seeds before use and permits explicit reset/reconnection
  for seeded managed clients. Documented scope inheritance avoids false re-consent.
- Handles cancellation within a fetched page, bounds retry arithmetic safely,
  rejects invalid scopes/options/limits, and redacts detailed transport formatting.
- Adds an explicit native credential-store acceptance probe using synthetic data.
- Requires patched Go 1.26.11+ / 1.27.4+ for GO-2026-6809 and GO-2026-6859;
  CI pins supported patched toolchains.

### Developer experience and delivery

- Go package documentation, executable examples, scoped-write/error/upgrade guides
  and separate consuming applications, including next-month PTO CSV.
- CI: four OS/Go jobs, runtime/tools race tests, vet, Staticcheck, gofmt, Actionlint,
  deterministic generation, module hygiene, vulnerability/secret scans and external
  consumption; one aggregate required check.
- Exact-source release candidate workflow with inspected/unpacked module tests,
  CycloneDX SBOMs, SHA256 manifest/checksums and retained review artifacts.
- Apache-2.0 LICENSE/NOTICE retained; repository access remains internal.
