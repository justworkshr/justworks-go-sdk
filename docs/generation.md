# Contract and generation

`openapi/public-api.yaml` is the unchanged published Public API 1.39.1 contract,
SHA256 `cae9d9efda9d9669b66a943e62de0d6ac72d47b9903a2870d38a60c74760d7c7`.
`openapi/source.json` records its source URL, inventory and generator pin.

`go generate ./...` executes the separate `tools` module. It checks the checksum,
disables external schema references, applies Go initialism naming and native `Date` mappings, and makes
OpenAPI's omitted additional-properties default explicit in memory. The generated models continue to use
the standard `encoding/json` codec rather than the generator's process-global configurable codec;
the compatibility transformation rejects unexpected runtime references. It emits:

- `models.gen.go`: oapi-codegen **v2.9.0**, including unknown-field preservation
  and redacted OAuth model formatting.
- `webhook_models.gen.go`: receiving-only types from `openapi/webhooks.json`;
  webhook nullability stays separate from REST models.
- `resources.gen.go`: native context-aware typed resource methods and iterators.
- `operations.gen.go`: full operation inventory and source identity.
- `testdata/operations.json`: fabricated type-based request/response fixtures for
  invoking all 28 operations over HTTP; not employee data or live acceptance.

Generator v2.9.0 has no option to retain `encoding/json`; it supports full
user-template overrides instead. The SDK's union and additional-property models
would require maintaining several complete upstream templates. The checked AST
transformation keeps their other upstream behavior and fails if the generator
introduces an unrecognized runtime reference or changes the expected imports.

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
these inputs directly. API rate-limit definitions belong to OpenAPI; the pinned
Public API1.39.1 snapshot is unchanged by this SDK update.
