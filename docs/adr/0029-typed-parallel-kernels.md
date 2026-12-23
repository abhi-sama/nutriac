# ADR 0029: Specialize straight-line scalar collection callbacks

**Status:** Accepted (v0.50.0, PR #89); graduated from the earlier experimental profile. The historical experiment decisions below are preserved; see [ADR 0032](0032-graduate-collection-transforms.md) for current activation.

**Source:** [Issue #77](https://github.com/nutria-lang/nutriac/issues/77).

## Context

The experimental Map/Filter workers avoid sharing mutable machines, but each
item still performs a full interpreted callback. The typed-loop experiment
already has guarded scalar lowering, unboxed registers, fused instructions,
and checked arithmetic. The independent optimizations should compose without
weakening the safety or determinism of either experiment.

## Decision

Require both existing build tags and the existing private `typedLoopMode` gate.
After the existing argument and (for parallel calls) effect/capture/scalar
eligibility checks, lower a named, single-parameter callback with one explicit
return expression using the existing typed IR. Only same-kind Int/Float
arithmetic and comparisons, literals and the input binding are accepted;
Bool outputs are allowed. Calls, branches, local declarations, closures,
and unsupported values stay on the ordinary execution path. The plan is
immutable and lowered once per transform, not once per item. No extra public
flags or API changes.

All eligible expressions have fixed logical cost. Check the total remaining
budget before speculative execution using division to avoid overflow. Each
worker uses its own register frame; statically split the read-only source into
disjoint contiguous output ranges, since eligible kernels have fixed work.
Only the owner publishes the stable output and charges successful logical
steps. Guard each input type, numeric operation and finite result. A failed
speculation publishes neither results nor steps and replays the sequential
oracle; the ordinary parallel isolation guards also apply during that replay.
Near a logical budget, call-depth or evaluation-depth boundary, or with host
execution, use the ordinary path. There is no guest I/O in typed kernels.

For N items, K straight-line IR operations and W workers, work is O(NK), and
ideal per-worker work is O(NK/W). Additional scratch is O(W) register frames
plus the O(N) result already required by Map/Filter. Filter compacts stably;
Map still boxes published numeric values into the existing List representation.

## Alternatives

- Per-item callback compilation or interpretation: retains avoidable call
  overhead. The existing interpreter remains the exact fallback semantics.
- Dynamic work-stealing scheduler: useful for general callbacks, unnecessary
  for fixed-cost straight-line kernels; do not change the general scheduler.
- LLVM/native JIT: avoid its startup/dependency cost for this first slice.
- Automatically choose a worker count or collapse the APIs: deferred until
  crossover measurements support a rule.

## Evidence

Apple M1, Go 1.27.4, identical in-memory inputs with a warmed effect-proof
cache. The four-worker rows include current worker setup and plan lowering;
logical steps and output values matched the sequential oracle. Preliminary
medians from three repetitions (ms):

| Workload | Ordinary sequential | Ordinary parallel | Typed sequential | Typed parallel |
|---|---:|---:|---:|---:|
| Square, 32 Ints | 0.0045 | 0.0163 | 0.0015 | 0.0067 |
| Square, 2,048 Ints | 0.288 | 0.136 | 0.048 | 0.046 |
| Square, 1M Ints | 142.05 | 51.36 | 22.13 | 11.37 |
| Even, 1M Ints | 204.66 | 75.81 | 19.02 | 10.77 |
| Polynomial, 100k Ints | 68.69 | 23.94 | 6.42 | 2.36 |

A separate replication with `-cpu=4`, five repetitions, observed higher
parallel wall time but the same qualitative wins (ms, individual medians):

| Workload | Ordinary sequential | Ordinary parallel | Typed sequential | Typed parallel |
|---|---:|---:|---:|---:|
| Square, 1M Ints | 144.61 | 66.87 | 28.66 | 17.44 |
| Even, 1M Ints | 208.30 | 121.56 | 22.56 | 15.69 |
| Polynomial, 100k Ints | 69.63 | 38.38 | 6.55 | 4.14 |

The million-item square/filter runs charged 6M/8M steps respectively in
all configurations. The polynomial reduced allocations from 699,605 to
100,033 per invocation (ordinary sequential versus typed parallel), while
cheap square output boxing remained about one allocation per element.

Very small workloads favor typed sequential execution. Numeric Map still
boxes approximately one result per item; these gains are primarily reduced
evaluator dispatch and call overhead, not reduced output allocations. The
benchmark harness and raw measurements are held separately from implementation.
This is not evidence of default CLI gains or optimal thresholds.

## References

- [ADR 0011](0011-deterministic-data-parallelism.md), [ADR 0021](0021-typed-loop-specialization.md)
- `compiler/typed_transform.go` and `compiler/typed_transform_test.go`
- Tests cover private activation, scalar kinds, output order, exact signed-zero
  bits, mixed inputs, arithmetic failure, step limits, and rejection of
  impure callbacks. Combined-tag CI and race checks are explicit.
