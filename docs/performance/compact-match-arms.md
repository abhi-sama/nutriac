# Compact match arms prototype (#146)

Base: `feed894d567e5494fe333037edd5748eece8f93f` (merged membership
main). Apple M1, Go 1.27.4, GOMAXPROCS=1. Five paired alternating
150 ms benchmark samples; medians, same pinned fixtures.

| Ordinary workload | Base | Prototype | Allocations/op |
|---|---:|---:|---:|
| Parse Sales Report | 50.810 µs | 50.917 µs | 944 → 944 |
| Eval loop calls | 195.758 µs | 194.507 µs | 2605 → 2605 |
| Run Sales Report | 213.969 µs | 213.059 µs | 1255 → 1255 |

A shared block-parser variant showed a 6.2% parsing slowdown in a separate
paired run, so the final prototype keeps the special path outside the
ordinary brace parser. Final ordinary timings are within 0.7% with unchanged
allocation counts and bytes.

The pinned `compiler/compact_match_test.go` workload compares equivalent
braced and arrow source (guarded/tuple/enum/Result matches, loops,
assignments and returns), within the same candidate binary:

| Workload | Braces | Arrow |
|---|---:|---:|
| Parse | 33.741 µs | 32.175 µs |
| Parse allocations/op | 641 | 581 |
| Parse bytes/op | 51,968 | 49,696 |
| Evaluate | 3.603 µs | 3.611 µs |
| Eval allocations/op | 30 | 30 |
| Eval bytes/op | 2,656 | 2,656 |
| Billed steps | 122 | 122 |

Arrow syntax has 60 fewer parse allocations and approximately 4.6% lower
parse time on this fixture. It does not accelerate evaluation: both lower to
the same body, preserve observable effects, and charge the same 122 steps.

Validation: default and accelerated suites, checker/runtime/loop/exhaustiveness
regression tests, formatter idempotence, LSP binding navigation, pinned
Tree-sitter regeneration and Vim/Neovim checks. Browser/WASI coverage is
included in recurring CI. The initial prototype retained the original gates. The
signed regular macOS ARM64 prototype measured 3,453,606 compressed
bytes, 1,326 above the prior 7.7% cap (3,452,280). The maintainer
approved the 7.8% regular cap (3,455,485 ARM64 bytes) for this feature;
accelerated 9% remains unchanged, and baselines remain frozen.
