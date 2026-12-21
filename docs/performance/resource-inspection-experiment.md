# Collection growth inspection experiment

Baseline: v0.45.0 source (2711d37e931371a862763cb0f0c731a2e0591571).
Candidate: local resource-inspection prototype. Apple M1, Darwin arm64,
Go 1.27.4, GOMAXPROCS=4. Values below are medians of five samples; the
benchmarks use the fixed programs in the Go test harness, not evolving
website examples. Allocation bytes here measure the Go inspector itself,
not the inspected program's logical growth units.

## Existing effect inspection (before and after)

| Named functions | v0.45.0 inspect | Candidate inspect | B/op before | B/op after | Allocations before / after |
|---:|---:|---:|---:|---:|---:|
| 21 | 103.3 µs | 104.6 µs | 128,816 | 128,832 | 1,139 / 1,139 |
| 201 | 670.9 µs | 678.2 µs | 1,431,773 | 1,433,838 | 9,991 / 9,991 |
| 1,001 | 3.690 ms | 3.738 ms | 8,285,124 | 8,293,342 | 49,228 / 49,228 |

The existing benchmark labels count the generated functions, excluding Main.
The default inspector does not run resource analysis.

## Newly added resource inspection

This separate fixture consists of the prime sieve plus independent
functions with a symbolic range and a two-element list construction.

| Named functions | Effects only | Effects + resources | B/op effects | B/op resources | Allocations effects / resources |
|---:|---:|---:|---:|---:|---:|
| 2 | 65.9 µs | 74.0 µs | 51,248 | 55,272 | 439 / 489 |
| 21 | 150.2 µs | 173.5 µs | 225,337 | 251,833 | 1,987 / 2,333 |
| 201 | 1.046 ms | 1.361 ms | 2,981,332 | 3,218,747 | 16,421 / 19,479 |
| 1,001 | 6.534 ms | 7.737 ms | 15,136,398 | 16,405,803 | 80,457 / 95,533 |

The resource flag produces 60 list elements, zero dictionary entries and
zero set members for Sieve(30), compared with 41 actual list additions.
Twenty-five independent runtime oracle cases, using signed inputs from
-12 through 12, check inferred bounds against actual cumulative growth
(including append/pop, dictionary replacement, set duplicates and copies).

## Pinned interpreter workloads (before and after)

Compiled Go test binaries were run alternately (five samples each).

| Workload | v0.45.0 | Candidate | Allocations before / after |
|---|---:|---:|---:|
| EvalLoopCalls | 224.0 µs | 235.5 µs | 2,605 / 2,605 |
| EvalFractal128 | 2.095 ms | 2.189 ms | 8,777 / 8,777 |
| EvalWordCount1001 | 347.7 µs | 360.0 µs | 35 / 35 |

No interpreter execution path was modified, and allocation counts are
unchanged, but these measurements show a 3.5–5.2% time increase, not a
proven zero overhead. Linked runtime function sizes were unchanged;
binary layout or measurement effects remain hypotheses, not established
causes. The prototype adds no packages to the CLI dependency graph
(211 packages before and after).

Run:
```sh
GOMAXPROCS=4 go test ./compiler -run '^$' \
  -bench '^(BenchmarkEffectInspection|BenchmarkResourceInspection)$' \
  -benchmem -benchtime=180ms -count=5
```

The prototype exceeded the existing compressed release-size cap on all
four targets. Do not raise that cap to ship this change; verify adequate
headroom and repeat interpreter benchmarks before release.

## Compact analyzer follow-up

After the recursive zero-growth proof (5d61665), a separate experiment
retained the same report schema and resource semantics while replacing
string-dispatched internal operations with compact tags, using one
explicit native-operation table and consolidating graph state into a
single per-node table. Small, frequently duplicated cold inspection
helpers use targeted no-inlining directives; neither the interpreter's
hot functions nor the release compiler flags change.

Three interleaved samples of the same pinned resource-inspection fixtures,
on the same M1/Go 1.27.4 setup:

| Named functions | Before compacting | Compact prototype | B/op before / after | Allocations before / after |
|---:|---:|---:|---:|---:|
| 2 | 70.0 µs | 70.2 µs | 55,800 / 54,408 | 493 / 489 |
| 201 | 1.340 ms | 1.252 ms | 3,219,264 / 3,171,698 | 19,483 / 19,470 |

The stripped ARM64 diagnostic build saved 5,537 gzip bytes versus the
uncompacted signed branch. Size is measured again on the exact signed
commit because build metadata affects the compressed payload. The
existing release cap is not changed. Broader compiler-wide or editor-only
inlining changes are not part of this patch.
