# Contributing to Nutria

Start with [open issues](https://github.com/nutria-lang/nutriac/issues).
For a bug, include the Nutria version, platform, a small runnable example,
the expected result and the actual diagnostic or output. Discuss substantial
language or runtime changes in an issue before beginning implementation.

## Build and test locally

Use Go 1.21 or later. From a checkout:

```sh
go test ./...
go vet ./...
go build -o ./nutria ./cmd/nutria
./nutria examples/exhaustive_domains/main.nutria
./nutria test examples/exhaustive_domains/main.nutria
```

For native API documentation changes, edit the canonical source
[`compiler/native_docs.json`](compiler/native_docs.json) and run
`go generate ./compiler`. The generated catalog and compact descriptions
should stay in sync.

## Changes and reviews

- Keep changes scoped to their issue, and include regression tests for bugs.
- Language changes should preserve readable syntax, explain compatibility
  and update the specification and relevant examples.
- Runtime changes should preserve results, diagnostics, resource accounting
  and capability checks. Check experimental profiles where they are affected.
- For performance changes, include comparable workloads, before/after
  measurements, allocations and billed steps where applicable. Follow the
  [benchmark guide](docs/performance/README.md) and [size gates](docs/release-size.md).
- Use [implementation decision records](docs/adr/README.md) for significant
  design tradeoffs. Open a ready-for-review pull request when local checks pass.

Automated review findings are advisory; read their evidence and reproduce
issues where possible. CI and human review remain necessary. See the
[conformance workflow](.github/workflows/nutria.yml) for additional build
profiles and compatibility checks.

Nutria's contributions are covered by the [project license](LICENSE).
