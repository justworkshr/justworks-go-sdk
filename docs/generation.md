# Contract and generation

`openapi/public-api.yaml` is the unchanged published Public API 1.36.3 contract,
SHA256 `46b710e6aee644d0d664db0eee078618d76aa3322d334ca486b7a9e3cb084bf6`.
`openapi/source.json` records its source URL, inventory and generator pin.

`go generate ./...` executes the separate `tools` module. It checks the checksum,
disables external schema references, applies Go initialism naming and native `Date` mappings, and makes
OpenAPI's omitted additional-properties default explicit in memory. It emits:

- `models.gen.go`: oapi-codegen **v2.8.0**, including unknown-field preservation
  and redacted OAuth model formatting.
- `resources.gen.go`: native context-aware typed resource methods and iterators.
- `operations.gen.go`: full operation inventory and source identity.
- `testdata/operations.json`: fabricated type-based request/response fixtures for
  invoking all 29 operations over HTTP; not employee data or live acceptance.

The native layer in client/config/oauth/storage/errors/diagnostics is maintained
code. Generated files are never hand-edited. The tools module is excluded from
consumer module zips; it is independently version-locked and vulnerability-scanned.

For a spec update, review the source and licensing first, update the checksum and
operation names/inventory intentionally, regenerate, inspect the complete diff,
and run supported-runtime tests and clean-consumer verification. Treat the source
as code-generation input requiring review. Never generate directly from a moving
remote URL. No upstream Git commit is asserted for this published-source snapshot.
