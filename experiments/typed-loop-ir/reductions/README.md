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
