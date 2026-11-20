# Security

Report suspected SDK vulnerabilities or credential exposure privately to
[security-notifications@justworks.com](mailto:security-notifications@justworks.com),
the contact published in [Justworks' security.txt](https://www.justworks.com/.well-known/security.txt).
Follow the [Justworks vulnerability disclosure policy](https://www.justworks.com/security/vdp).
Do not include tokens, app secrets, employee data, callback URLs or raw HTTP traces
in public issues or discussions. Start with a redacted description and synthetic
reproduction; coordinate sensitive evidence directly with Security.

The SDK verifies TLS, disables redirects, binds managed caches to explicit
connections, and serializes rotating refresh with durable pending markers.
OS storage has no plaintext fallback. Explicit file storage is unencrypted and
POSIX-only. See [authentication](docs/authentication.md) for boundaries, provider
ownership, platform requirements and safe reset/reconnection.

Use current supported Go patches (Go 1.26.11+ or Go 1.27.4+), reviewed dependencies
and a trusted transport/proxy. Custom stores/providers, endpoint overrides, logging,
session persistence and distributed locks are integration responsibilities.
A network failure on a write or code/refresh exchange can have an unknown server
outcome; never blindly replay it.

Owned SDK code/examples use Apache-2.0. Public distribution remains subject to
SOL-22 review; repository privacy does not replace secret management. CI uses
fabricated OAuth/API fixtures. It does not prove real OS-vault or authenticated
staging acceptance. Review release gates in [releasing](docs/releasing.md).

## Build tooling scan findings

Generator and release-tool output files are written with owner-only Unix
permissions (`0600`), including files that already exist. Newly created fixture
directories use `0700`. These are local build permissions; Git source modes and
Go module archive readability are unchanged. Windows access remains governed by
its filesystem ACLs.

The module-zip check accepts only relative paths under the exact module/version
prefix and reads source LICENSE/NOTICE files using literal paths. It never
extracts archive entries or uses an archive entry as a filesystem path.

The data findings on `openapi/webhooks.json` are upstream documentation examples:
`Name.full_preferred_name.example` and `Address.postal_code.example` match
`api/v1/docs/member.yaml` and `api/v1/docs/address.yaml` at
[partner-api d0b7e60](https://github.com/justworkshr/partner-api/tree/d0b7e60c4d00ae4b15c0a9308cd3c19435edf826/api/v1/docs).
They are schema examples, not captured SDK responses. Retain the pinned contract;
any false-positive dismissal applies only to those two example locations, not
other names, addresses, fixtures, or future scan findings.
