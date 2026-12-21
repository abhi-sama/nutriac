# Static return-contract checks

Compare the annotated-return checker with v0.45.0 (benchmark-only parent
`28c7a3e7bf6aeabfdb7209717abaab44664defb5`). This branch is independent of
the index-bounds experiment. No runtime behavior or pinned corpus changed.

## Scope

The existing nominal proof and lexical checker now rejects incompatible
known built-in outer return kinds using N3028 at `ret`, including direct
literals, typed parameters, local bindings, resolved record fields and
declared return contracts, and simple operator results of known kinds.
It also diagnoses bare returns and simple definite fallthrough at the
closing brace, while preserving runtime checks for unknown types and
dynamic paths. No strict all-path return-completeness rule is imposed.
No inference of types from unannotated callee bodies, collection element
types, or Result payloads. Built-in argument and field contract checking
is not part of this change.

## Fixed correctness corpus

Original baseline has 176 independently witnessed mutations (all
languages), 30 Nutria correct controls, and 3 Nutria static rejections.
The untouched candidate-only rerun is compared with that fixed
denominator using the existing comparator:

| Outcome | Before | After |
|---|---:|---:|
| Correct controls rejected | 0/30 | 0/30 |
| Static rejections | 3 | 13 |
| Runtime diagnostics | 47 | 37 |
| Step budget | 1 | 1 |
| Silent wrong results | 125 | 125 |

Ten mutations move from runtime to static rejection: four wrong return
kinds (Bool, String, null, Float) and an empty body in return_identity;
three wrong-type returns in typed_branch; and two wrong-type returns in
typed_list_element. No previous detection was lost. No other outcomes
changed. This is a win on the original pinned dataset, not a count from
new tests; it does not demonstrate prevention of silent logical errors.

The candidate snapshot and comparison are saved in
[static-return-contracts/](static-return-contracts/). Candidate-only
admission totals in the snapshot are not the cross-language denominator;
use the comparator with the original baseline.

All 43 example entry checks passed on both builds, as did Krate (local
30e0060) and nutria-yaml (local c0f1dd2). Focused tests cover 24 provable
return violations, method results, 15 acceptance cases, exact source
locations, existing nominal and runtime errors, and dynamic/reassigned
values. Full default and parallel-tag Go suites, vet, and focused race
tests passed.

## Checker cost

Apple M1, Go 1.27.4. Five alternating in-process samples, 250 milliseconds
per sample, one scheduler thread. Same generated source and benchmark
harness on both builds; the harness is in
`compiler/check_return_contracts_benchmark_test.go`.

| Workload | Before | After | Allocations before → after |
|---|---:|---:|---:|
| 1 contracted function | 53.34 µs | 53.93 µs | 188 → 188 |
| 100 contracted functions | 675.14 µs | 687.43 µs | 8,245 → 8,245 |
| 1 uncontracted function | 53.30 µs | 53.48 µs | 186 → 186 |
| 100 uncontracted functions | 660.93 µs | 659.59 µs | 8,045 → 8,045 |

Allocated bytes/op were identical for all four workloads. CLI
`--check` wall time, 30 alternating post-warmup samples:

| Workload | Before | After |
|---|---:|---:|
| Krate | 6.419 ms | 6.399 ms |
| nutria-yaml | 7.591 ms | 7.626 ms |

These small timing differences should not be treated as general performance
guarantees. The check-only enhancement does not validate return contracts
earlier during normal execution.

## Binary size

Matched Darwin ARM64 builds with `CGO_ENABLED=0`, `-trimpath`,
`-ldflags='-s -w'`, and `-buildvcs=false` to remove revision metadata
as a confounder. Same pinned compiler. Go deterministic best-compression
gzip:

| Measurement | Before | After | Delta |
|---|---:|---:|---:|
| Raw bytes | 7,852,146 | 7,852,146 | 0 |
| Gzip bytes | 3,365,786 | 3,369,172 | +3,386 |

Release budget remains unchanged; the comparable candidate exceeds the
3,365,733-byte Darwin ARM64 limit by 3,439 bytes. This is not an exact
tagged-release build. Establish release headroom separately before
shipping.

## Reproduction

Use the same pinned toolchain and a detached parent worktree, copy only
the return-contract benchmark test file to the parent for the benchmark,
build both CLIs and test binaries, then alternate
`-test.run='^$' -test.bench='^BenchmarkReturnContractCheck$' -test.benchmem
-test.benchtime=250ms -test.cpu=1` five times per build. Run the candidate
against the pinned correctness corpus as described in
`benchmarks/correctness/README.md` and compare the resulting snapshot.
