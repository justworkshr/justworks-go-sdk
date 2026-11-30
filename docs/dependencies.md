# Dependency review snapshot

The source zip contains Justworks code/spec/examples, not vendored dependency
source. Consumers download pinned modules separately; binaries embed compiled
code and require their own inventory/notices. This snapshot supports review and
is not Legal sign-off or a full release SBOM.

Runtime dependencies across macOS/Linux/Windows:

| Module | Version | Observed license |
| --- | --- | --- |
| github.com/gofrs/flock | v0.13.1 | BSD-3-Clause |
| github.com/oapi-codegen/nullable | v1.2.0 | Apache-2.0 |
| github.com/zalando/go-keyring | v0.2.8 | MIT |
| github.com/danieljoos/wincred | v1.2.3 | MIT |
| github.com/godbus/dbus/v5 | v5.2.4 | BSD-2-Clause |
| golang.org/x/sys | v0.49.0 | BSD-3-Clause |

The separate generator module pins oapi-codegen v2.9.0 (Apache-2.0),
kin-openapi v0.153.0 (MIT), and supporting modules in tools/go.mod/go.sum.
[`dependency-inventory.json`](dependency-inventory.json) records compiled runtime
and generator/release-tool module versions and original license/NOTICE file checksums from
the module cache. YAML packages include files under MIT and Apache terms; retain
original notices and inspect their per-file terms during distribution review.
The Go toolchain/standard library, dependency-test-only modules and audit tools
are outside that compiled-dependency snapshot and belong in a release SBOM.

Regenerate the inventory after dependency changes with
`go -C tools run ./cmd/inventory -root ..`. CI compares the result with `-check`.
The tool records original LICENSE/COPYING/NOTICE hashes for compiled runtime
modules on darwin/linux/windows amd64 and generator/release tools on linux. Compare against
locked go.mod/go.sum and review new code, licenses/notices and vulnerability
results. No dependency is relicensed by the SDK's Apache-2.0 LICENSE.
