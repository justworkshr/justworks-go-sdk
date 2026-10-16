# Go SDK implementation

Private standalone module for SOL-12, following the
[Public SDKs PRD](https://justworks.atlassian.net/wiki/spaces/PerfMgmt/pages/6406373455).
Apache-2.0 for owned SDK code/examples. Source publication and registry/proxy
distribution remain subject to SOL-22 review.

- Go 1.26.9+ (CI: 1.26/1.27), context-aware net/http, typed calls for all 29 public operations.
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
