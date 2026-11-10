# Using the SDK

Create one client and reuse it. Configuration is copied at construction; do not
replace its service fields or mutate request objects while calls are running.
Injected HTTP transports, providers, stores and consent callbacks must support
concurrent calls. Each iterator owns its pagination state, preserves filters and
stops fetching when you break or cancel its context.

## Pages, dates and optional fields

```go
page, err := client.Members.List(ctx, &justworks.ListMembersParams{
    Limit: justworks.Ptr(int32(100)),
})
if err != nil { return err }
fmt.Println(page.RequestID, len(page.Data.Items))

for member, err := range client.Members.All(ctx, nil) {
    if err != nil { return err }
    fmt.Println(member.ID)
}
```

Treat IDs and cursors as opaque strings. `justworks.Date` represents a calendar
day; use `Date{Time: day}` for date fields and `time.Time` for timestamps. Optional
pointers distinguish omission from a value. Explicitly nullable fields use
`github.com/oapi-codegen/nullable`:

```go
field.SetNull()       // explicit JSON null
field.Set(value)     // a value
field.SetUnspecified() // omit the field
```

Keep the original numeric units in the contract. For example, amounts may use
minor currency units; do not assume all amounts are dollars or all numbers are
integers. Unknown response properties and future enum strings are retained.
Decoding verifies JSON shape and types, not every OpenAPI requirement or business
rule. Server-side validation remains authoritative.

## A scoped write

Configure an OAuth app with `time_off:write`. Approval returns the authoritative
request, including any review notes. A repeated approval returns the existing
request according to the public contract; the SDK still sends writes once.

```go
result, err := client.TimeOff.Approve(ctx, requestID,
    justworks.ApproveTimeOffRequestByIDRequest{
        ReviewNote: justworks.Ptr("Coverage confirmed with the team."),
    })
if err != nil { return err }
fmt.Println(result.Data.ID, result.Data.Status)
```

Use a synthetic request during acceptance. Review notes can be visible to an
employee; private review notes and response models must not enter diagnostics.

## Errors, deadlines and transport

```go
ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()

company, err := client.Company.Get(ctx)
if err != nil {
    var apiErr *justworks.APIError
    if errors.As(err, &apiErr) {
        return fmt.Errorf("company call: HTTP %d (request %s)",
            apiErr.StatusCode, apiErr.RequestID)
    }
    return err
}
_ = company.Data
```

`ConfigurationError` means local setup is invalid; `OAuthRequiredError` means a
managed connection needs consent; `StorageError` means persistence is unavailable
or unsafe; `ResponseError` means the response cannot be used under the contract.
`TransportError` unwraps network errors for `errors.Is`/`errors.As`. Inspect causes
deliberately: raw causes, `APIError.Reason` and headers may contain sensitive data.

The default HTTP timeout is 30 seconds per exchange, response buffering is limited
to 16 MiB, and eligible GETs retry at most twice with jitter. Retry-After is a minimum independent of the backoff cap and must fit
the remaining budget/deadline. Retry budgets do not replace a context
deadline. Set `WithRetryPolicy(RetryPolicy{})` to disable SDK retries. Writes,
OAuth codes, rotating refreshes and revocations get no automatic replay. A
transport error on a write can have an unknown server outcome.

Use `WithHTTPClient` to set a timeout or reuse a transport. The SDK copies the
client, disables redirects and retains TLS verification and standard proxy
environment behavior. Custom transports/proxies own their own retry/logging
behavior. `CloseIdleConnections` affects every client sharing that transport.
There is no SDK telemetry or background updater.

`Request` is an escape hatch for relative `/v1/` paths returning raw JSON; query
parameters must be passed separately. It retains the same auth and retry policy.
Use generated methods when available for typed results and contract checks.

## Compatibility and upgrades

The SDK has its own semantic version, separate from `APIVersion`. Candidate
`v1.0.0-rc.1` prepares the v1 API; stable `v1.0.0` is pending release acceptance.
Once v1 is released, compatible additions and fixes use minor/patch versions.
Breaking Go interfaces or removal of supported runtimes require a major-version
review; v2 uses a `/v2` module path. Deprecations are documented before removal.

Review the changelog and pin a version. Regenerate only after reviewing a new
public contract; service-side changes can still affect older SDKs. New response
enums/fields may appear without an SDK upgrade. Handle unknown enum values with
a default branch. Runtime/Go patch requirements are tested in CI and documented
in the README; supported Go lines follow the two current Go releases.
