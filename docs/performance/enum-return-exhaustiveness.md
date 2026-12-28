# Enum return contracts in exhaustive matches

Baseline: v0.54.0 (8f93f1d39652952bc0ff983993e3c0848ec457b2).
Apple M1, Go 1.27.4, CGO disabled. Three alternating baseline/candidate
150 ms samples; medians below. Identical benchmark source, including a
fallback arm in the cold enum fixture so the baseline accepts it.

| Workload | Baseline | Candidate | Time change | Allocations/op |
| --- | ---: | ---: | ---: | ---: |
| Check Hello World | 53.464 µs | 54.148 µs | +1.28% | 145 → 145 |
| Check records | 97.665 µs | 96.456 µs | -1.24% | 666 → 666 |
| Check 32 enum-return local matches | 217.358 µs | 218.836 µs | +0.68% | 3,233 → 3,233 |
| Run 32 enum-return local matches | 223.946 µs | 228.115 µs | +1.86% | 3,239 → 3,248 |
| Evaluate LoopCalls | 168.746 µs | 169.944 µs | +0.71% | 2,605 → 2,605 |
| Run SalesReport | 177.583 µs | 178.134 µs | +0.31% | 1,255 → 1,255 |

The synthetic cold run now retains proof facts during ordinary binding,
adding approximately 9 KB of temporary allocations for the 32 locals.
No execution-path change is required; runtime return-contract validation
and match execution are unchanged. Ordinary workloads show no convincing
runtime regression in this small sample. This is a correctness/ergonomics
change, not a throughput optimization.

Run `go test ./compiler -run '^$' -bench '^BenchmarkEnumReturnMatchCold$' -benchmem`
to reproduce the targeted fixture. The test suite covers direct and imported
named functions, local initialization, arity-safe resolution, wrong/missing
variants, dynamic and shadowed callees, writes, loop backedges and runtime
contract violations. The currently supported explicit parameter and record
field contracts retain their existing behavior.
