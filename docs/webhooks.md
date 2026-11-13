# Receive webhooks

**Experimental in this release candidate.** Confirm the deployed signature format
before production use; this helper is not yet validated against deployed delivery.

Configure the SDK's verification helper with signing secrets for your webhook.
It does not need an OAuth client or token store.

```go
verifier, err := justworks.NewWebhookVerifier(justworks.WebhookConfig{
    Secrets: [][]byte{currentSigningSecret, previousSigningSecret},
})
if err != nil { return err }
event, err := verifier.Verify(exactRawBody, requestHeaders)
if err != nil { return err }
// Atomically deduplicate and durably enqueue event.Raw before acknowledging.
```

The helper supports `X-Justworks-Webhook-Signature-Timestamp` in Unix seconds and
`X-Justworks-Webhook-Signature` with comma-separated lowercase hex HMAC-SHA256
signatures. It signs timestamp + literal period + exact raw body bytes using the
literal signing-secret bytes. Constant-time comparison precedes JSON parsing;
base64/dot alternatives are rejected. Use webhook secrets, never OAuth credentials.
This matches inspected backend signing code. Pinned OpenAPI1.39.1 prose describes
a different encoding; deployed compatibility remains unverified.

Defaults:1MiB body,8KiB headers, eight signatures/secrets, and an inclusive
five-minute past/future timestamp tolerance. Bounds/tolerance are SDK choices,
not server guarantees. Configure them as needed and inject `Clock` for tests.
Go zero options select defaults. Rotation lifecycle belongs to the platform.

Typed `Event...` models preserve webhook-specific nullability, future fields and
enum strings. Unknown types become `UnknownWebhookEvent`; `Raw` retains the exact
verified bytes. Default formatting redacts content; raw/JSON data can contain
employee information. The envelope has no company ID: the app needs authoritative
subscription/resource ownership mapping before selecting an account or token.

The [receiver example](../examples/webhook-receiver/receiver.go) inserts a receipt
and job in one PostgreSQL transaction, then acknowledges with2xx. Already accepted
duplicates get2xx without another account lookup. Persistence or known-event mapping
failure gets5xx. Unknown unmapped events are durably quarantined with NULL account_id;
workers must resolve ownership before dispatch. The app owns TLS hosting, its DB,
queue, dedup retention and idempotent business handlers. Verification creates no
server, network request or token storage.

Observed delivery code uses a five-second timeout, up to ten total attempts for
5xx/network/timeouts, and closure on4xx including409/429. Do not send409 for duplicates
or429 for receiver backpressure. No exactly-once or global ordering is promised.
Use supported platform workflows for registration, secrets/rotation and resumption;
this SDK exposes no hidden webhook administration routes. Validate deployment
behavior before live use. [Independent OpenSSL-signed fixtures](../testdata/webhooks/vectors.json)
exercise exact bytes, rotation, timestamps, malformed signatures and future events.
