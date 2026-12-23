# ADR-0011: Isolated workers, ordered results and exact failure replay

**Status:** Accepted (v0.50.0, PR #89); graduated from the earlier experimental profile. The historical experiment decisions below are preserved; see [ADR 0032](0032-graduate-collection-transforms.md) for current activation.

## Context

Parallel Map/Filter can speed costly pure callbacks but scheduling easily
changes order, failure, and step-budget behavior. Cheap work can become slower.

## Decision

Use the linked effect graph to reject unproven or impure callbacks. Isolate
worker machines with scalar inputs/outputs and safe captures, no host grants;
protect the outer source list from mutation. Acquire disjoint contiguous chunks
dynamically and store results in input order. Workers reserve bounded step
credits and return unused credits; nested calls run sequentially. On a diagnostic
or exhausted aggregate budget, discard speculative results and replay serially
under the same guard to preserve the exact first failure and billed steps.
Runtime native guards are defense in depth for the experiment, not a complete
security boundary.

## Alternatives considered

Automatic parallelism in all Map/Filter calls, fixed partitions and returning
the first worker failure. Small workloads and skew make those choices costly
or semantically unpredictable. Keep explicit comparative APIs opt-in until
stronger evidence supports consolidation.

## Consequences and evidence

2,048 items × 128 loop iterations: sequential Map 52.208 ms versus 13.417 ms
with eight workers (3.89×); 32 cheap items 4.912 versus 22.685 µs (slower).
With dynamic scheduling, skewed four-worker exact-budget fixture 22.09 →
4.86 ms versus the earlier prototype, with exact steps and zero replay in
14 timed runs. Do not generalize these Apple M1 measurements to every task.

## References

[PR #47](https://github.com/nutria-lang/nutriac/pull/47), [experiment report](../performance/data-parallel-experiment.md),
[parallel implementation](../../compiler/list_parallel.go), [ADR-0010](0010-effect-propagation.md).
