# Native API descriptor pilot — #117

Scope: five enriched exports, no migration of the remaining contracts and no
LSP or embedding-catalog changes. Base is main c354ee1a44681fc6e5a7edda46868e9a27b5bd1b;
Apple M1 with pinned Go 1.27.4. Five balanced alternating samples at 150 ms,
GOMAXPROCS=1, compiler benchmark binaries pinned to the same sources and
fixture corpus. Medians below; CLI timings include child startup, not child
allocation measurements.

| Workload | Main | Pilot | Time change | Allocations/op |
|---|---:|---:|---:|---:|
| EvalLoopCalls | 169.82 µs | 172.03 µs | +1.30% | 2605 → 2605 |
| RunSalesReport | 199.00 µs | 194.48 µs | -2.27% | 1255 → 1255 |
| CLI Hello | 5.241 ms | 5.202 ms | -0.75% | not measured in child |
| Hello check | 61.65 µs | 59.89 µs | -2.85% | 156 → 152 |
| Sales check | 170.52 µs | 165.89 µs | -2.71% | 1187 → 1179 |
| 1,000 calls check | 2.690 ms | 2.735 ms | +1.65% | 36703 → 36703 |
| JSON doc TryLoad | 5.022 µs | 6.214 µs | +23.74% | 37 → 38 |
| JSON doc Min | 5.477 µs | 6.246 µs | +14.04% | 52 → 53 |
| JSON doc Split | 5.155 µs | 5.853 µs | +13.54% | 38 → 39 |
| JSON doc Map | 3.638 µs | 4.454 µs | +22.43% | 33 → 34 |
| JSON doc overview | 18.589 µs | 18.837 µs | +1.33% | 26 → 26 |

Targeted JSON responses are richer: TryLoad 426 → 1060 bytes, Min 365 →
674, Split 382 → 736, Map 385 → 850. The additional cold lookup cost is
0.70–1.19 µs and one allocation per enriched export; use of the extra
information in agent tasks has not yet been evaluated. The ordinary
workload medians do not establish a convincing speedup or regression.

## Release payload size

Official release build and Go gzip measurement, candidate working tree before
the local signing step (VCS metadata differs). Existing gates unchanged.

| Profile / target | Main gzip bytes | Pilot gzip bytes | Cap |
|---|---:|---:|---:|
| Regular darwin-amd64 | 3734339 | 3734515 | 3750137 |
| Regular darwin-arm64 | 3445309 | 3445546 | 3445869 |
| Regular linux-amd64 | 3684271 | 3684555 | 3700925 |
| Regular linux-arm64 | 3331651 | 3331863 | 3340372 |
| Accelerated darwin-amd64 | 3779175 | 3777915 | 3802465 |
| Accelerated darwin-arm64 | 3485131 | 3484583 | 3493951 |
| Accelerated linux-amd64 | 3730204 | 3730488 | 3752565 |
| Accelerated linux-arm64 | 3373072 | 3373140 | 3386982 |

The initial separate lookup table exceeded the tight ARM64 cap: 3446555
gzip bytes. Packing pre-rendered metadata on the original generated rows
and sharing the compact argument-kind labels reduced this to 3445546.
Both profiles pass in the prototype; 323 bytes of regular ARM64 headroom
is not evidence that the entire enriched registry will fit. Continue to
measure before expanding. Do not extrapolate the pilot's size delta linearly.

## Validation and limits

- Generated legacy signature, description and argument-rule projections are
  byte-identical to base in the benchmarked pilot, including the JSONPath extension.
  Subsequent review clarified TryLoad’s summary about fatal path denials;
  other legacy fields remain unchanged. Mutating a
  generated file in a disposable copy fails the stale-generation check.
- Default, accelerated, isolated typed-loop and JSONPath-tagged suites pass,
  including the verified pinned RFC 9535 CTS. Vet, focused race and Go 1.21.13
  tests pass; focused default and JSONPath JS/WASM and WASI runtime parity pass.
- Tests distinguish absent vs granted file read, host provider permission
  failure vs missing provider, both Min alternatives, Split fatal failures,
  heterogeneous Map (unknown element shape), and TryQuery's intentionally
  recoverable wrong path kind and tagged availability.
- Added recurring generator check and selected existing enum regression
  tests in WASM/WASI conformance. No remote CI, releases, grants, or
  execution changes. The full source catalog is explicitly partially
  enriched; normal discovery only returns actual installed exports.

## Reproduction

Run `go generate ./compiler`, `(cd compiler && go run ../internal/cmd/gennativedocs -check)`,
`go test ./...`, then tag-specific tests and the existing size scripts.
For pair timing, copy the new benchmark harness into an isolated base
checkout and compile compiler tests on both trees. Run from the corresponding
compiler directory; set NUTRIA_BENCH_BIN to the matching pinned release binary
for CLIHello. Alternate base and candidate for five samples with:

```sh
GOMAXPROCS=1 ./compiler.test -test.run '^$' \
    -test.bench '^(BenchmarkNativeDescriptorDoc|BenchmarkCheck83|BenchmarkNutria)$/(text.TryLoad|math.Min|text.Split|list.Map|overview|hello_world|sales_report|synthetic|EvalLoopCalls|RunSalesReport|CLIHello)$' \
    -test.benchmem -test.benchtime 150ms -test.cpu 1
```

Do not claim an agent improvement without the pinned agent evaluation.
