# Shared source-observed SDK contracts

These synthetic fixtures are independently signed by OpenSSL and were compared byte-for-byte with the pinned backend signer using a temporary Go test overlay. They are implementation evidence, not API-owner approval or deployed acceptance.

Use `jw-hmac-sha256-hex-v1-source-observed` only by explicit caller selection until public OpenAPI base64/dot prose is reconciled with observed hex/comma signing. Do not silently accept both formats.

`webhook-event-schemas.json` contains only the seven observed event envelope/data schemas and their transitive data dependencies (18total), no routes or webhook administration schemas. Event-specific nullability is retained. There is no company ID in the envelope.

[`webhook-vectors.json`](../testdata/webhooks/vectors.json):22synthetic cases, exact bodies encoded as base64; injected clock and300second SDK tolerance. `expect_valid` covers combined verify+decode, so invalid JSON has a valid signature and must fail only after verification. Malformed signature-list entries are rejected even when another entry could match. Bounds, duplicates, missing headers, durable queue failure, tenant mapping and no-side-effects require additional per-language tests.

[`generate_vectors.py`](../testdata/webhooks/generate_vectors.py) regenerates fixtures with OpenSSL. Its synthetic keys are public test strings, never live credentials. `contracts.json` records source hashes, schema/vector hashes, source observations and approval gaps. Do not claim named approvals or live compatibility from this bundle.
