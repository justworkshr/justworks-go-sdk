# Contract and generation

`openapi/public-api.yaml` is the published Public API 1.103.0 contract,
SHA256 `c6e6d970b6bc56cf6dd9a65b5c7a9e8a7267ec467f188559eb42a2e2df2790d5`.
`openapi/source.json` records its source URL, inventory and generator pin.

`go generate ./...` executes the separate `tools` module. It checks the checksum,
disables external schema references, applies Go initialism naming and native `Date` mappings, and makes
OpenAPI's omitted additional-properties default explicit in memory. It emits:

- `models.gen.go`: oapi-codegen **v2.8.2**, including unknown-field preservation
  and redacted OAuth model formatting.
- `webhook_models.gen.go`: receiving-only types from `openapi/webhooks.json`;
  webhook nullability stays separate from REST models.
- `resources.gen.go`: native context-aware typed resource methods and iterators.
- `operations.gen.go`: full operation inventory and source identity.
- `testdata/operations.json`: fabricated type-based request/response fixtures for
  invoking all 43 operations over HTTP; not employee data or live acceptance.

The native layer in client/config/oauth/storage/errors/diagnostics is maintained
code. Generated files are never hand-edited. The tools module is excluded from
consumer module zips; it is independently version-locked and vulnerability-scanned.

For a spec update, review the source and licensing first, update the checksum and
operation names/inventory intentionally, regenerate, inspect the complete diff,
and run supported-runtime tests and clean-consumer verification. Treat the source
as code-generation input requiring review. Never generate directly from a moving
remote URL. No upstream Git commit is asserted for this published-source snapshot.

The receiving input contains18 data schemas and no routes or webhook administration
models. It comes from backend source d0b7e60c4d00ae4b15c0a9308cd3c19435edf826,
`api/v1/docs/webhook.yaml`; the maintained helper implements verification directly.
Independent OpenSSL-signed receiving vectors live in `testdata/webhooks/`, and rate
parser cases live in `testdata/rate-limit-vectors.json`. Release artifacts hash
these inputs directly. API rate-limit definitions belong to the pinned OpenAPI contract.

## Go v1 compatibility

`tools/compatibility.go` preserves the v1.0.0 Go names and scalar/date/null
representations in the generator's in-memory document when upstream annotations
change. The downloaded source is never edited. Composed object extensions share
the base object's unknown-field map, including lossless raw JSON numbers.

Legacy schema names remain aliases in `compatibility.go`. `Members.Update` keeps
its empty response type; `UpdateAndGet` exposes the returned member.
`TimeOff.BalancesReport` keeps its two-argument signature for the first page;
`BalancesReportPage` and `IterBalancesReportPage` accept pagination options.
