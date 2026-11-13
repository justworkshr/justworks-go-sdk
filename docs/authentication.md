# Authentication and token ownership

Pass a `Config` to `New`; the SDK does not discover or merge `JUSTWORKS_*`
variables by default. Your application owns loading its settings and secrets.

Managed admin connections use one environment, registered app, and explicitly
named company connection. The cache binding hashes environment, API/consent/token
endpoints, client ID and `ConnectionID`. Use a different connection ID for each
company. The ID is a local namespace, not proof of which company was selected in
consent; verify the intended company during integration acceptance.

## Managed scripts

1. Configure the app credentials and registered loopback redirect. Scopes are
   optional; omit them to use the authorization server's registered-app defaults.
2. A resource call loads a valid cached grant, or opens browser consent when
   interactive. State and S256 PKCE protect the callback/code exchange.
3. The SDK stores tokens before using them. Near expiry, it takes a refresh lock,
   persists a pending marker, exchanges once, and durably stores the replacements.
4. An interrupted/failed rotation leaves the connection pending. The old refresh
   token cannot be replayed; interactive clients reauthorize on a later call,
   while headless clients require operator intervention.

With no `Config.Scopes` or `JUSTWORKS_SCOPES`, the SDK omits the authorization
request's `scope` parameter entirely. The authorization server must apply the
app's configured permissions, subject to company/admin consent. The SDK does not
discover permissions or request a wildcard. An explicit list requests a subset;
the SDK checks that the returned grant covers it, and the server enforces what
the app is allowed to request. API-key permissions are always set on the key.

Existing cached grants retain their permissions, even when SDK scopes are
omitted. Refresh preserves the grant without requesting broader scopes. After
changing app permissions, use `Login`/`jw login` to establish fresh consent.

Built-in stores coordinate refreshes and logins across processes on one host;
`MemoryTokenStore` coordinates only callers sharing the same instance. Distributed
services need their own `TokenStore` with distributed locks/atomic persistence,
or a `TokenProvider` that owns all of this. Token-store implementations must
isolate bindings and persist the pending marker before refresh. Do not call back
into the SDK while holding its connection locks.

`Login(ctx)` is an explicit reconnection tool. API responses with 401/403 never
trigger automatic consent/replay. Missing cache and `invalid_grant` during refresh
can lead to interactive consent; headless mode never opens a browser. If an
automatic browser launch fails while consent instructions are enabled, the SDK
keeps the callback open for manual URL consent until cancellation/timeout. With
`WithAnnounce(nil)`, an opener failure returns immediately.

## Stores

The default keyring backend uses platform facilities. Linux requires a working
Secret Service and session bus; OS prompts/availability are platform-dependent.
The macOS backend invokes the system credential utility without placing secret
values in argv. Backend errors are redacted and never fall back to a file.
Storage locks live under the user cache directory and contain no tokens.

The explicit POSIX `FileTokenStore` stores **unencrypted JSON**. Use an absolute
path in an existing owned parent that other users cannot write. Token files are
owner-only regular files; symlinks and unsafe permissions are rejected on load.
Replacement writes use a private temporary file, fsync, atomic rename and parent
fsync. Secure backups and filesystem access separately. Windows must use the OS
or a custom protected store; POSIX mode bits cannot establish Windows ACL safety.
The SDK does not load/migrate any Python cache. Native-vault prompts can be
platform-dependent and may not be interruptible by the request context. See the
[explicit platform-store probe](acceptance.md) for acceptance checks.

`ClearTokens(ctx)`/`jw reset` clears the local managed record only, even after a
pending rotation. Keep app environment variables configured. Use explicit revoke
or the developer portal to disconnect remotely.

## Partner services

`NewOAuthClient` uses app credentials but never managed browser/storage. Supply
an HTTPS callback (HTTP is accepted for local loopback development). `Authorize`
returns a short-lived `PendingAuthorization`, including a URL for redirecting the
user and sensitive state/verifier/session values. It can be JSON-serialized for
**protected server-side** session storage. Bind that record to the signed-in
user/company; atomically consume it once before `ExchangeCallback`. The helper
checks expiry, app/environment binding, callback target, state and optional
issuer. It does not implement your session backend or a distributed replay cache.

Persist the complete returned `Token` before exposing it to resource calls.
`Token.Response` retains the exact OAuth JSON fields, including unknown/null
extensions and original expiry fields; typed accessors include normalized expiry.
JSON serialization preserves both. Explicit helpers never construct a managed
store or write files/locks, even with `TokenFile` configured.
See the [two-account SQL example](../examples/partner/database.go). Refresh
and revoke are single exchanges; the partner must serialize refresh, persist a
pending marker and replacements, and handle uncertain outcomes without replay.
The managed `TokenStore` contract is available if the service chooses to use it.

An external `AccessToken` alone bypasses managed storage. Its optional `ExpiresAt`
rejects nearly expired credentials. A configured refresh token seeds a missing
managed record and requires app credentials, a store, and replacement persistence.
The seed is persisted before its first use. Remove old seed environment variables
after establishing the cache; otherwise a reset can seed that old grant again. A provider is
exclusive of all other credential sources and must return a valid bare bearer
string for the intended company. Provider errors and logging belong to the caller.

## Environment configuration (opt-in)

Only `ConfigFromEnv` and `FromEnv` read these variables. The `jw` CLI explicitly
uses `FromEnv`; `New(Config)` and `NewOAuthClient(Config)` ignore them.

| Variable | Default / meaning |
| --- | --- |
| `JUSTWORKS_ENVIRONMENT` | `production`; also `staging` |
| `JUSTWORKS_CLIENT_ID`, `JUSTWORKS_CLIENT_SECRET` | Registered OAuth app credentials |
| `JUSTWORKS_API_KEY` | Exclusive GET-only credential |
| `JUSTWORKS_ACCESS_TOKEN`, `JUSTWORKS_REFRESH_TOKEN` | Explicit token or optional managed seed |
| `JUSTWORKS_EXPIRES_AT` | RFC3339 timestamp for explicit token/seed |
| `JUSTWORKS_SCOPES` | Optional space-separated subset; unset/empty omits `scope` for server-defined app defaults |
| `JUSTWORKS_CONNECTION_ID` | `default`; use a distinct name per company |
| `JUSTWORKS_REDIRECT_URI` | `http://127.0.0.1:8765/callback` |
| `JUSTWORKS_INTERACTIVE` | `true`; set **false** for CI/services/headless hosts |
| `JUSTWORKS_TOKEN_FILE` | Unset = OS store; absolute path = explicit POSIX plaintext opt-in |
| `JUSTWORKS_BASE_URL`, `JUSTWORKS_AUTHORIZE_URL`, `JUSTWORKS_TOKEN_URL` | Optional endpoint overrides; HTTPS or development loopback only |

Production defaults: `https://public-api.justworks.com`, authorization at
`https://payroll.justworks.com/oauth/authorize`. Staging defaults: API at
`https://partner-api-v1-gateway-staging.nonprod.vibe.justworks.com`, authorization
at `https://neon.dev.justworks.com/oauth/authorize`. Token endpoint is `/oauth/token`.
`jw doctor` verifies live endpoint metadata, S256 and the pinned public-spec hash
without attaching any credentials.

Scope checks honor only inheritance explicitly documented by the pinned public
contract (`company.detail:read` → `company.basic:read`, `member.detail:read` →
`member.basic:read`, `deductions:write` → `deductions:read`). Other relationships
and wildcard permissions are not inferred; server authorization remains final.
