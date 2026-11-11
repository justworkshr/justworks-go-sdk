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
