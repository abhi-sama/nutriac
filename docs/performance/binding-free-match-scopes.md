# Binding-free match scopes (#150)

Base: `34051b957225a509d27908a08a49600309fb0f5c` (v0.56.0 / main).
Candidate: compact eligibility for match arms with no named pattern
bindings, including explicitly ignored `_` patterns. No change to runtime
scope/step implementation, fixture sources or compact frame width.

Apple M1, Go 1.27.4, `CGO_ENABLED=0`, `GOMAXPROCS=1`. Build the same
benchmark fixture against baseline and candidate; five alternating paired
150 ms samples. Report medians of time, allocations and bytes separately;
paired ratios account for measurement order. Before implementation is the
unchanged v0.56.0 engine, not a different spelling or benchmark fixture.

| Warm workload | Before | After | Allocations/op | Bytes/op | Billed steps/op |
|---|---:|---:|---:|---:|---:|
| Binding-free match | 2.781 µs | 1.402 µs | 19 → 6 | 1,872 → 136 | 112 → 112 |
| String state machine | 2.268 ms | 1.607 ms | 19,057 → 6,657 | 1,291,217 → 244,816 | 96,585 → 96,585 |
| Enum state machine | 2.317 ms | 1.681 ms | 19,057 → 6,657 | 1,291,217 → 244,816 | 96,585 → 96,585 |
| Tuple-match state machine | 2.232 ms | 1.626 ms | 17,857 → 6,657 | 1,252,817 → 244,816 | 101,825 → 101,825 |

The existing pinned state machine benchmarks each perform 2,800 transitions
with checksum 5520. Their warm-path allocation reduction is 65.1% (string
and enum) or 62.7% (tuple), and allocated bytes fall about 80%. The newly
pinned binding-free match benchmark exercises loop flow, literals, enums,
guarded type and tuple arms, local declarations, and ignored Result arms.
Every paired warm match or state machine sample is faster; the median
paired time savings are 49.6%, 29.0%, 27.1%, and 27.1%, respectively.

| Cold or ordinary workload | Before | After | Median paired time change | Allocations/op |
|---|---:|---:|---:|---:|
| Binding-free match, complete Run | 227.730 µs | 223.670 µs | −1.62% | 2,203 → 2,175 |
| Wide enum match Check | 288.660 µs | 292.054 µs | +1.36% | 3,233 → 3,233 |
| Wide enum match Run | 301.100 µs | 303.906 µs | +0.19% | 3,248 → 3,248 |
| Parse Sales Report | 49.896 µs | 49.603 µs | −0.74% | 944 → 944 |
| Eval loop calls | 190.506 µs | 189.697 µs | −1.21% | 2,605 → 2,605 |
| Eval Fractal 128 | 1.557 ms | 1.499 ms | −2.31% | 266 → 266 |
| Eval Word Count 1001 | 332.302 µs | 335.131 µs | −0.55% | 35 → 35 |
| Eval Rank Rows 1024 | 3.700 ms | 3.769 ms | +0.46% | 6 → 6 |
| Run Sales Report | 215.919 µs | 207.372 µs | +0.36% | 1,255 → 1,255 |

Cold work includes loading, lexical validation and evaluation; the smaller
warm result must not be generalized to startup. All ordinary allocation
counts and bytes are unchanged. The first Rank Rows pair had a 65% timing
outlier; the other four pairs range from −3.2% to +1.9%, and the median paired
change is +0.46%. These are local measurements, not a universal latency
claim. No meaningful ordinary regression is evident; the fixed release
size budgets remain 7.8% regular and 9% accelerated.

Reproduction: use the unchanged benchmark fixtures and the same
`compiler/binding_free_match_test.go` in the base checkout and candidate so
both binaries compile identical benchmark harnesses. Build each with
`CGO_ENABLED=0 go test -c ./compiler -o /path/to/compiler.test`. From the
`compiler` directory, alternate the order of the binaries for five pairs:

```sh
GOMAXPROCS=1 /path/to/compiler.test -test.run='^$' \
  -test.bench='^(BenchmarkBindingFreeMatch|BenchmarkEnumStateMachine|BenchmarkTupleMatchStateMachine|BenchmarkEnumReturnMatchCold|BenchmarkNutria)$/(warm|cold|String|Enum|Nested|TupleMatch|Run|Check|ParseSalesReport|EvalLoopCalls|EvalFractal128|RunSalesReport|EvalWordCount1001|EvalRankRows1024)$' \
  -test.benchmem -test.benchtime=150ms
```
