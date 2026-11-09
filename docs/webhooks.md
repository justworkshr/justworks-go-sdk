# Receive webhooks

Webhook receiving is separate from outgoing REST calls. This candidate supports
only the explicitly selected, **source-observed** contract below. Public OpenAPI
prose says base64/dot signatures while the pinned backend emits lowercase hex/comma.
API owners must reconcile the conflict and approve the contract/fixtures before
we claim compatibility with a deployment. This is not a public release approval.

```go
verifier, err := justworks.NewWebhookVerifier(justworks.WebhookConfig{
    Contract: justworks.SourceObservedWebhookContract, // explicit opt-in
    Secrets: [][]byte{currentSigningSecret, previousSigningSecret},
})
if err != nil { return err }
event, err := verifier.Verify(exactRawBody, requestHeaders)
if err != nil { return err }
// Resolve the authorized account from your authoritative subscription/resource
// mapping, then atomically deduplicate and durably enqueue event.Raw.
```

Use webhook signing secrets from the configured subscription, never an OAuth
client secret or access token. The verifier checks timestamp plus a literal period
plus the exact raw bytes with constant-time HMAC-SHA256 comparison **before JSON
parsing**. It accepts lowercase hex comma-separated signatures only. It supports
up to eight configured rotating secrets and eight signatures by default. Rotation
lifecycle belongs to the platform; the observed24-hour overlap needs confirmation.

Default bounds are1MiB body and8KiB combined header names/values, with a five-minute
inclusive past/future tolerance. These are configurable SDK choices, not server
limits. Supply `Clock` for tests. Go zero options select defaults; explicit zero
replay tolerance is not a supported mode. Replayed valid deliveries within the
window still need durable application deduplication.

`WebhookEvent.Data` contains the event-specific generated `Event...` model or
`UnknownWebhookEvent`. Receiving schemas are pinned separately from REST; nullable
webhook department fields stay nullable. Models preserve omitted/null values,
unknown properties and future enum strings. `Raw` retains the exact verified
payload, including unknown event data. Default formatting redacts event/model
content; explicit JSON/raw fields contain employee data and must not be logged.
There is no company ID in the envelope. Signature authenticity does not establish
company authorization or tell you which OAuth account/token to use.

The [receiver example](../examples/webhook-receiver/receiver.go) supplies a small
HTTP handler plus an application-owned PostgreSQL transaction that inserts a
receipt and job atomically. It acknowledges **only after durable acceptance**.
Dedup key is subscription plus event ID; delivery timestamp may change on retry.
Already accepted duplicates get2xx. DB/queue/mapping failures get5xx. The app owns
TLS hosting, database/driver/migrations, queue workers, account mapping, receipt
retention and idempotent business handlers. Unknown events with unresolved ownership are durably quarantined with SQL NULL
account_id and acknowledged; workers must not dispatch them until authoritatively
mapped. Known-event mapping failures return5xx. Unknown events are retained safely.
No SDK server, network request or token storage is created by verification.

Observed backend behavior is a five-second request timeout, up to ten total
attempts on5xx/network/timeouts, and closure on4xx including409/429. Do not send409
for duplicates or429 for receiver backpressure. Do not promise exactly-once
execution or global/source ordering; queued retries can block later work. Use the
supported platform process for registration, secrets/rotation and resumption;
the SDK exposes no hidden webhook administration routes.

See [contract evidence](../contracts/README.md) and shared independent
[OpenSSL-signed vectors](../testdata/webhooks/vectors.json). Source cross-checks
are fixture evidence; deployed behavior and public approval remain unverified.
