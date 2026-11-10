# Justworks Go SDK

A typed Go client for all 28 operations in Justworks Public API **1.39.1**.
Admin scripts get first-use browser consent, token storage and rotating refresh
inside the SDK. Partner services can supply their own tokens and persistence.

**v1 release candidate (`1.0.0-rc.1`), currently internal to Justworks.** Apache-2.0 for owned code and examples. Public
source, module tags and distribution await the review tracked in SOL-22. API-key
behavior is fixture-tested; live company-key support is not yet established.
Webhook receiving is experimental pending deployed signature-format validation.
Requires patched **Go 1.26.10+** (Go 1.27 requires **1.27.3+**); CI tests Go 1.26/1.27 on Linux and Go 1.27 on macOS/Windows.

[Usage and errors](docs/usage.md) · [Authentication](docs/authentication.md) · [Contributing](CONTRIBUTING.md) · [Releases](docs/releasing.md) · [Webhooks](docs/webhooks.md) · [Rate limits](docs/rate-limits.md)

## Install in your app

While the repository is internal, configure GitHub Git access and `GOPRIVATE` first:

```sh
export GOPRIVATE=github.com/justworkshr/\*
go get github.com/justworkshr/justworks-go-sdk@<reviewed-commit>
```

Replace the placeholder with a full reviewed commit SHA. The v1 candidate has no
published tag yet. Once an approved tag ships, pin it in `go.mod` as usual.
Go modules are distributed from source in Git; there is no separate package
upload. After public release, installation will not require GitHub access or
`GOPRIVATE`.

## Run the PTO example

Clone this repository using your GitHub account, then set credentials in
your shell or secret manager. The Go SDK reads environment variables; it does
not discover dotenv files or import the Python demo's configuration.

```sh
export JUSTWORKS_ENVIRONMENT=staging
export JUSTWORKS_CLIENT_ID='<your registered app ID>'
export JUSTWORKS_CLIENT_SECRET='<your app secret>'
export JUSTWORKS_CONNECTION_ID='my-staging-company'
export JUSTWORKS_REDIRECT_URI='http://127.0.0.1:8765/callback'

go run ./examples/pto-report
```

Register that exact loopback redirect on the app. Run locally with an available
OS credential store. The first API call opens consent; subsequent runs reuse the
connection and refresh expired credentials. No `Login` call is required in the
application. The example writes next calendar month's PTO requests to CSV on
stdout; authorization instructions go to stderr. Reports contain employee data;
choose their destination deliberately.

Configure `time_off:read` on the app in the portal. Scopes are optional in the SDK:
by default it omits `scope` from consent so the authorization server can use the
app's configured permissions. Set `JUSTWORKS_SCOPES='time_off:read'` only to request
an explicit subset. Existing connections retain their granted permissions;
reconnect with `jw login` after changing the permissions you need.

The consuming app is in [`examples/pto-report`](examples/pto-report/main.go).
The package itself is at the repository root:

```go
import justworks "github.com/justworkshr/justworks-go-sdk"

client, err := justworks.FromEnv()
if err != nil { return err }
defer client.CloseIdleConnections()

for request, err := range client.TimeOff.IterRequests(ctx,
    &justworks.ListTimeOffRequestsParams{
        StartDate: "2026-11-01", EndDate: "2026-11-30",
    }) {
    if err != nil { return err }
    fmt.Println(request.ID, request.Status)
}
```

Use `context` deadlines/cancellation in your application. The default HTTP client
has a 30-second request timeout. Managed consent has a three-minute maximum.

## Choose one authentication mode

| Mode | Configuration | SDK behavior |
| --- | --- | --- |
| Company API key | `JUSTWORKS_API_KEY` only | Sends `X-API-Key`; blocks non-GET requests locally |
| Managed admin app | `JUSTWORKS_CLIENT_ID`, `JUSTWORKS_CLIENT_SECRET` | Browser/state/S256 PKCE/loopback consent, secure cache, serialized rotation |
| External access token | `JUSTWORKS_ACCESS_TOKEN`, optional `JUSTWORKS_EXPIRES_AT` | Bearer only; no browser or managed storage |
| Partner service | `WithTokenProvider(...)` | Caller owns tokens, persistence and refresh coordination |

OAuth supports reads and writes. Keys and OAuth credentials cannot be mixed.
Even a read-scoped **POST**, such as creating a balances report, requires OAuth
under this GET-only key policy. Scopes and server/company permissions still apply.

```go
client, err := justworks.New(justworks.Config{Headless: true},
    justworks.WithTokenProvider(justworks.TokenProviderFunc(
        func(ctx context.Context) (string, error) {
            return tokenForThisCompany(ctx) // your protected store/rotation
        })))
```

For partner authorization, `NewOAuthClient` provides `Authorize`,
`ExchangeCallback`, `Refresh`, and `Revoke` without browser/storage side effects.
See [`examples/partner`](examples/partner/main.go) and [authentication](docs/authentication.md).

## Connections and troubleshooting

Tokens default to the OS Keychain (macOS), Credential Locker (Windows), or Secret
Service (Linux), service name `com.justworks.go-sdk`. A locked/unavailable vault
returns an error; there is **no plaintext fallback**. Headless servers should
supply a protected store/provider and set `JUSTWORKS_INTERACTIVE=false`.

`JUSTWORKS_TOKEN_FILE=/absolute/private/directory/connection.json` explicitly opts
into unencrypted owner-only, atomic file storage on POSIX systems. Create the
private parent directory first. File storage is rejected on Windows; use the OS
or a custom protected store. See [storage details](docs/authentication.md).

```sh
go run ./cmd/jw doctor # public metadata + pinned spec only; no authenticated call
go run ./cmd/jw reset  # forget this local connection; keep app env variables
go run ./cmd/jw login  # explicitly reconnect after revocation/permissions changes
```

A resource 401/403 is returned without automatic re-consent or request replay.
Check scopes/company permissions; explicitly reconnect a managed app after a
revoked connection. Deleting tokens also restores first-use consent when app
credentials remain configured. `reset` does not revoke the remote grant.

## Resources, models and HTTP

Services: `Company`, `Members`, `Payrolls`, `Paystubs`, `Deductions`,
`Subscriptions`, `TimeOff`, and raw `OAuth` operations. `Operations()` lists the
complete pinned contract. Typed calls return `Response[T]` with status, copied
headers and request ID. Cursor resources have lazy `All`/`Iter...` sequences that
retain filters, stop on consumer exit, and reject repeated cursors.

Use `Ptr(value)` for optional fields. Explicitly nullable fields use
`nullable.Nullable[T]` (unset/null/value). Models keep future enum strings and
unknown JSON fields; omitted `additionalProperties` is interpreted according to
OpenAPI's permissive default and preserved as `json.RawMessage`. Calendar dates use the native `justworks.Date` type (embedding `time.Time`). Numeric fields
retain the types declared by the source schema, including its float32 fields.
The SDK handles JSON shape/type errors, not full runtime schema validation.

`errors.As(err, &apiError)` exposes `*APIError` status, code, request ID, headers,
`RetryAfter`, and explicit server `Reason`. Default error formatting excludes
response bodies. Don't log models, request/response bodies, raw headers, token
JSON, or callback URLs; they may contain credentials or employee data.

Eligible GET failures retry at most twice with bounded jitter and a total retry
budget. Valid `Retry-After` is a minimum, independent of the jitter cap; a delay
that cannot fit the budget/deadline returns an actionable error without replay. Writes, code/refresh
exchanges and revocations get no SDK replay. A transport failure on a write may
have an unknown server outcome. A caller-supplied transport/proxy can have its
own behavior and must be reviewed accordingly.

Inject `WithHTTPClient` to reuse a transport or set timeouts. The SDK clones the
client and disables redirects; standard TLS verification and `net/http` proxy
environment behavior apply. It sends a versioned User-Agent and no telemetry.
`Request` is a relative `/v1/` JSON escape hatch with the same auth/retry policy.

## Consume, develop and release

While internal, configure `GOPRIVATE=github.com/justworkshr/*` and GitHub Git
credentials **before** fetching. Pin an immutable reviewed commit, which Go
resolves to a pseudo-version. See [distribution and release](docs/releasing.md).
Do not request this private module through public proxies or pkg.go.dev.

```sh
go test -race ./...
go vet ./...
go generate ./...
git diff --exit-code
```

Generation reads the local checksum-pinned OpenAPI and pinned tools module.
Generated models and native resource methods are committed; consumers do not
need the generator. See [generation](docs/generation.md), [security](SECURITY.md),
and [live acceptance](docs/acceptance.md). GitHub Actions checks tests/races, vet,
Staticcheck, gofmt, generation, dependencies/secrets and external consumption.
The candidate workflow builds a validated module zip, platform SBOMs and a source
manifest with checksums. Authenticated staging, remaining platform acceptance and
approvals are tracked separately from fixture tests.

## Receive events and coordinate requests

The SDK includes a framework-neutral raw-body webhook verifier, typed event data,
rotating secrets and unknown-event fallback. Configure signing secrets directly;
see the supported signature format and deployment verification notes in the guide. See [webhook receiving](docs/webhooks.md) and the
[durable receiver example](examples/webhook-receiver/receiver.go).

Successes, errors and optional hooks expose typed rate-limit hints. Share an
injectable coordinator across account clients for the confirmed server budget;
no quota or per-account allowance is assumed. See [rate limits](docs/rate-limits.md).

Partner OAuth helpers return normalized accessors plus `Token.Response`, the
complete original JSON object including future/null fields. Persist the **whole
Token**, not only access/refresh strings. Helpers and external credential modes
never construct managed stores, even when a token-file path is configured.
The [database-owned two-account example](examples/partner/database.go) demonstrates
whole-record persistence and a cross-worker pending-rotation fence.
