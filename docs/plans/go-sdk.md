# Go SDK implementation

Private standalone module for SOL-12, following the
[Public SDKs PRD](https://justworks.atlassian.net/wiki/spaces/PerfMgmt/pages/6406373455).
Apache-2.0 for owned SDK code/examples. Source publication and registry/proxy
distribution remain subject to SOL-22 review.

- Go 1.26.12+ / Go 1.27.5+ (CI: both supported branches), context-aware net/http, typed calls for all 28 public operations.
- Pinned unmodified public OpenAPI, pinned oapi-codegen, deterministic model,
  operation and lazy iterator generation, unknown fields/enums retained.
- Exclusive GET-only keys or OAuth, automatic admin consent and rotating refresh,
  OS credential store by default, explicit restricted plaintext store, injectable
  stores/providers and partner authorization/exchange/refresh/revoke helpers.
- Company/app/environment isolation, cross-process refresh coordination,
  interrupted rotation fails closed; headless operation, explicit reset/login.
- Structured errors/metadata, bounded GET retries, no blind write/token replay,
  cancellation/deadlines, secure origin/redirect handling and no default telemetry.
- Separate PTO consumer example, clean module consumption, race tests, vet,
  deterministic generation, vulnerability checks and supported-runtime CI.

Fixtures do not establish live API-key availability or authenticated acceptance.
Verify public metadata/spec without credentials; live synthetic reads/writes need
the real registered app, intended company and user consent. No tags/public release
or customer data as part of this implementation. Leave the Python SDK/demo intact.

## v1 candidate — October 20, 2026

Prepare `1.0.0-rc.1` against the current 1.39.1 public contract (28 operations).
Before freezing v1, align PTO write responses and remove the no-longer-public
jurisdictions operation. Harden consent fallback, token-seed persistence, scope
inheritance, iterator cancellation and retry/error boundaries with regressions.

Add package/executable usage docs and honest compatibility guidance. Enforce tests,
races, vet/Staticcheck, gofmt, workflow lint, generation, dependency/secret scanning
and module consumption through GitHub CI. Build exact-source candidate artifacts,
SBOMs and checksums without publication authority. Complete the native-store probe
and live metadata checks; keep authenticated synthetic staging, remaining native
platforms, maintainer/protection setup and named SOL-22 decisions as explicit
release gates. See [release procedure](../releasing.md) and [acceptance](../acceptance.md).
