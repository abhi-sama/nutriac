# Dedicated list sum and map-free lowering

Experimental only, stacked on numeric-list traversal (51c0a3b).
The fast path matches exactly a fused fixed charge and a typed addition
to an accumulator from the iterator. All other instruction sequences use
the existing executor. The sum stays unboxed until completion; overflow,
non-finite results, invalid types or insufficient steps cause the
ordinary interpreter to replay the loop. Floating-point additions retain
source operand order and sequential rounding. No new language API.

The lowering operator lookup is a switch instead of a temporary map.
Unsupported operators retain the same structural rejection behavior.

## Paired measurements

Apple M1, Go 1.27.4, CGO_ENABLED=0. Five alternating runs of the same
benchmark executable suite built before and after the changes;
100 ms per sub-benchmark. Median ns/op, not process startup or full
application timing. Numeric list inputs and sources are unchanged.

| Workload | #66 (ns) | Tuned (ns) | Speedup | Allocations before/after |
|---|---:|---:|---:|---:|
| Int sum 20k (warm) | 84,865 | 34,757 | 2.44x | 2 / 2 |
| Float sum 20k (warm) | 144,288 | 38,676 | 3.73x | 2 / 2 |
| Int sum 64 (warm) | 476.4 | 322.4 | 1.48x | 2 / 2 |
| Int sum 64 (cold) | 1,558 | 995.6 | 1.56x | 27 / 21 |
| Range sum squares 64 (cold) | 2,384 | 1,577 | 1.51x | 36 / 24 |
| Range branch 64 (cold) | 4,863 | 2,837 | 1.71x | 63 / 33 |
| Float recurrence 64 (cold) | 2,733 | 1,926 | 1.42x | 38 / 26 |

The 20k sum cases both retain 80,006 steps. Range cases assert value and
step parity, and the dedicated reduction tests also compare exact errors,
late overflow, budget boundaries, negative zero, and nonmatching shapes.
The default build remains unaffected.

## One-pass follow-up

For exact sums, the checked arithmetic loop itself validates each input.
The local accumulator is committed only after the entire reduction
succeeds; insufficient budgets fail before iteration. The general typed
IR list loop retains its homogeneity preflight (avoiding potentially
expensive speculative replay).

Five alternating 100 ms samples on M1, against 0459cfc:

| Workload | Two passes (ns) | One pass (ns) | Speedup |
|---|---:|---:|---:|
| Int sum 64 | 322.8 | 297.4 | 1.09x |
| Int sum 20k | 34,741 | 25,356 | 1.37x |
| Float sum 20k | 38,725 | 19,900 | 1.95x |
| Mixed late (general IR) | 1,315,674 | 1,317,233 | 1.00x |
| Mixed late (sum) | 1,319,252 | 1,342,961 | 0.98x |
| Float non-finite late | 1,346,190 | 1,347,142 | 1.00x |
| Int overflow late | 1,357,060 | 1,340,340 | 1.01x |
| Insufficient budget | 1,000,063 | 984,443 | 1.02x |

All successful sums retain two allocations and exact billed steps
(80,006 for 20k). Late mixed Int errors replay about 1.8% slower in
this sample; all tested error/fallback paths retain identical errors
and steps. No speculative state is published. Full suites, vet,
and targeted race tests passed.
