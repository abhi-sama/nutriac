# Script-created Results (#87)

The new constructors use the existing Result representation, with one native
execution step per construction. Comparison calls include construction and
inspection; the native parsing calls are illustrative, not identical work.

Apple M1, Go 1.27.4, five samples (median, 180 ms per sample):

| Call and inspection | ns/op | B/op | allocs/op | steps/op |
| --- | ---: | ---: | ---: | ---: |
| Success + Value | 208.7 | 40 | 2 | 9 |
| Failure + Code | 232.8 | 88 | 4 | 10 |
| TryParseInt success + Value | 194.6 | 40 | 2 | 9 |
| TryParseInt failure + Code | 232.0 | 168 | 5 | 9 |

Five alternating baseline/candidate samples, the pinned fixtures from main
`0c4b7a7`, same Go version and machine:

| Workload | Main (µs/op) | Candidate (µs/op) | Time change | Allocations (both) |
| --- | ---: | ---: | ---: | ---: |
| EvalLoopCalls | 174.864 | 172.780 | -1.19% | 2,605 |
| EvalFractal128 | 1,419.129 | 1,444.229 | +1.77% | 266 |
| EvalWordCount1001 | 278.305 | 279.441 | +0.41% | 35 |
| EvalRankRows1024 | 3,760.315 | 3,754.749 | -0.15% | 6 |
| RunSalesReport | 189.488 | 190.135 | +0.34% | 1,255 |

The preliminary span dispatch change slowed the fractal fixture by approximately
4%; the final single native-call convention lookup removes the extra checks
from ordinary module-member resolution. Final measurements range from 1.19%
faster to 1.77% slower with identical allocation counts. These small timing
differences are not evidence of a general speedup. A shared convention map
also prevents future APIs from adding another per-member name check.

Reproduce constructor benchmarks with
`go test ./compiler -run '^$' -bench '^BenchmarkScriptResult$' -benchmem -count=5`.
Use the existing `BenchmarkNutria` fixtures for ordinary workload comparison.
