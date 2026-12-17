# Justworks Go SDK

A typed Go client for the Justworks Public API, with OAuth, pagination, rate-limit
handling, and webhook verification helpers.

**Version:** `1.0.0` · Public API `1.39.1` · Go `1.26.12+` (`1.27.5+` for Go 1.27).
The repository is public; installation does not require GitHub authentication or
a `GOPRIVATE` setting.

## Install

Install the latest published version:

```sh
go get github.com/justworkshr/justworks-go-sdk@latest
```

Pin a release tag in your application for reproducible builds, such as `@v1.0.0`.
If you previously added this SDK to `GOPRIVATE`, remove that entry while retaining
any settings needed for other private repositories.

## Quickstart

Populate a `Config` from your application's settings and pass it to `New`:

```go
package main

import (
    "context"
    "fmt"
    "log"

    justworks "github.com/justworkshr/justworks-go-sdk"
)

func main() {
    if err := run(); err != nil {
        log.Fatal(err)
    }
}

func run() error {
    config := justworks.Config{
        ClientID:     "your-client-id",
        ClientSecret: "your-client-secret",
        ConnectionID: "my-company",
        RedirectURI:  "http://127.0.0.1:8765/callback",
    }
    client, err := justworks.New(config)
    if err != nil {
        return err
    }
    defer client.CloseIdleConnections()

    company, err := client.Company.Get(context.Background())
    if err != nil {
        return err
    }
    fmt.Println(company.Data.DisplayName)
    return nil
}
```

Register the redirect URI on your OAuth app. The first call opens browser consent;
subsequent calls reuse tokens in the OS credential store and refresh them as needed.
Scopes are optional: omit them to use the app's configured permissions.

`New` uses only the configuration you pass. It never reads `JUSTWORKS_*` variables.
Production endpoints are the default; set `Environment: "staging"` for staging.
`FromEnv` is available only as an explicit convenience; see [configuration](docs/authentication.md).

## Authentication

Choose one credential mode per client:

| Use case | Config |
| --- | --- |
| API-key reads | `Config{APIKey: apiKey}` — GET requests only |
| Admin OAuth script | `Config{ClientID: clientID, ClientSecret: clientSecret, ConnectionID: connectionID}` |
| Partner service | `Config{AccessToken: accountToken, Headless: true}`, or `WithTokenProvider` for application-owned refresh |

OAuth supports reads and writes. Permissions are enforced by the API; API keys and
OAuth credentials cannot be combined.

Partner OAuth helpers return tokens directly to your code for database storage.
They do not open a browser or write token files. Keep one client's token source
bound to one authorized company; see the [partner example](examples/partner/main.go)
and [database-owned tokens](examples/partner/database.go).

## Examples and guides

- [PTO report](examples/pto-report/main.go) — fetch next month's requests.
- [Usage](docs/usage.md) — pagination, models, errors, and timeouts.
- [Authentication](docs/authentication.md) — consent, token ownership, and storage.
- [Rate limits](docs/rate-limits.md) — retry behavior and shared coordination.
- [Webhooks](docs/webhooks.md) — verification and a durable receiver example.
- [Contributing](CONTRIBUTING.md) · [Releases](docs/releasing.md) · [Security](SECURITY.md).

API-key behavior is fixture-tested; live company-key support still needs acceptance.
Webhook receiving is experimental pending deployed signature-format validation.
See the [release guide](docs/releasing.md) for acceptance and publication requirements.

SDK code and examples are licensed under Apache-2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
