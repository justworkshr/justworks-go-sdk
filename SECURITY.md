# Security

This is a private v1 release candidate. Report suspected credential exposure or SDK security
issues through Justworks' internal Security process. Do not put tokens, app
secrets, employee data, callback URLs or raw HTTP traces in an issue or chat.

The SDK verifies TLS, disables redirects, binds managed caches to explicit
connections, and serializes rotating refresh with durable pending markers.
OS storage has no plaintext fallback. Explicit file storage is unencrypted and
POSIX-only. See [authentication](docs/authentication.md) for boundaries, provider
ownership, platform requirements and safe reset/reconnection.

Use current supported Go patches (Go 1.26.10+ or Go 1.27.3+), reviewed dependencies
and a trusted transport/proxy. Custom stores/providers, endpoint overrides, logging,
session persistence and distributed locks are integration responsibilities.
A network failure on a write or code/refresh exchange can have an unknown server
outcome; never blindly replay it.

Owned SDK code/examples use Apache-2.0. Public distribution remains subject to
SOL-22 review; repository privacy does not replace secret management. CI uses
fabricated OAuth/API fixtures. It does not prove real OS-vault or authenticated
staging acceptance. Review release gates in [releasing](docs/releasing.md).
