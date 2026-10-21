# Contributing

This repository is preparing its first stable release. Internal maintainers own
changes during launch; an external contribution policy awaits Legal review.
Use synthetic fixtures in tests and examples. Never include app credentials,
callback URLs, employee data or generated reports in commits or issue reports.

Use Go 1.26.10+ or a supported patched release (Go 1.27.3+ for Go 1.27).
The runtime SDK and nested `tools` generator/release module have separate
dependency locks. From the repository root:

```sh
gofmt -w <changed-go-files>
./scripts/check-format.sh
go test -race ./...
go -C tools test -race ./...
go vet ./...
go -C tools vet ./...
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go -C tools run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go generate ./...
git diff --exit-code -- models.gen.go resources.gen.go operations.gen.go testdata/operations.json
./scripts/check-consumer.sh
```

The generation diff should reflect only intentional contract/generator changes.
Commit generated output together with those changes. CI also verifies module
hygiene, workflow syntax, vulnerabilities, redacted history secret scans and
source-module contents. Required aggregate check: **CI checks**.

Keep API helpers native to Go, pass contexts, use typed errors, preserve unknown
response fields and never replay writes/token exchanges. Add tests for behavior
and regressions. See [generation](docs/generation.md), [authentication](docs/authentication.md)
and [release preparation](docs/releasing.md).
