# ADR 0037: Specialize complete scalar conditional returns in collection transforms

**Status:** Accepted (conditional callbacks graduated; hybrid VM activation remains opt-in).

**Source:** [Issue #92](https://github.com/nutria-lang/nutriac/issues/92);
baseline [f0260d2](https://github.com/nutria-lang/nutriac/commit/f0260d2a4197b0e08f45b319a47759a5b7f941da).

## Context

A callback with conditional returns could not enter the straight-line typed
Map/Filter kernel. Real Diamonds prices expose that gap in a normal script:
tiered price discounts dispatch through the reference evaluator even though
their inputs, comparison and arithmetic are scalar.

## Decision

Originally behind the opt-in `nutria_experimental_conditional_transform` build tag,
reuse the existing typed scalar lowerer and fused branch machinery. The
graduation below makes this the regular collection path. A named,
uncaptured callback with one numeric parameter may use nested `if` and
scalar `return` statements, with complete return paths and a single
consistent result kind. Prove both sides of every conditional, including
potentially unselected branches. Exclude calls, captures, mutation,
unknown/mixed result kinds and incomplete returns. A return copies its
result to a register shared by all paths and jumps to the common end.
There are no back edges. Existing parameter and return contracts and
Filter's required Bool result remain checked.

```mermaid
flowchart TD
    A[Scalar collection callback] --> S{At least 64 items?}
    S -->|No| C[Reference transform]
    S -->|Yes| B{Supported complete return paths?}
    B -->|No| C[Reference transform]
    B -->|Yes| D[Typed forward-only branches and return slot]
    D --> E[Prove min/max path cost]
    E --> F{Guard and conservative budget permit?}
    F -->|No| C
    F -->|Yes| G[Checked scalar kernel by chunk]
    G -->|All succeed| H[Charge actual path steps and publish ordered result]
    G -->|Any fails| I[Discard and replay reference in source order]
```

The fused IR's acyclic control flow computes the minimum and maximum
logical cost of a complete path. Gate speculative work by the maximum
per-input cost against the remaining budget, using division to avoid
overflow; conservatively fall back to the serial reference if the upper
bound doesn't fit, even when actual paths might fit. The minimum proved
cost feeds the existing crossover policy rather than assuming expensive
branches always execute. Each item uses the existing checked fused
executor for exactly one scalar input; accumulate the steps of the
executed blocks, not the maximum bound or a branch average. Publish only
after every worker succeeds. On failure discard output and speculative
steps, replay in source order with existing purity, cancellation,
worker-isolation and diagnostics. No new syntax, user-visible plan type
or parallel scheduling controls.

Ordinary straight-line Map/Filter remains on its existing eight-item fast path.
Conditional admission requires at least 64 items before lowering a plan.
Small, mixed/unsupported inputs, embedded contexts and worker replay retain
the existing guards. JS/WASM and WASI use the existing serial worker policy.
The original tagged feature remained opt-in until correctness, real-data
results, binary footprint and representative workloads supported graduation.

## Alternatives considered

- Fixed estimated step charge per callback: rejected; executed path costs
  differ and exact logical budget/first-error semantics are required.
- JIT or new branch interpreter: unnecessary; the checked, fused range
  executor already implements forward branches and metering.
- Speculate under an uncertain remaining budget without a conservative
  bound: may overrun the logical work limit; serial fallback is safer.
- Automatically widen numeric storage or result type to optimize boxing:
  separate representation problem, not part of this specialization.

## Evidence

Public [Kaggle Diamonds](https://www.kaggle.com/datasets/shivam2503/diamonds),
53,940 prices, original CSV row order, no replication, compact JSON
260,425 bytes, SHA256
`b52c9c8b3d68b12665c08401990b4c2445ca2edd548a180c7eca0e089294f8b3`.
The discount in cents is 10% for prices at least $10,000, 5% for
$5,000–$9,999, otherwise zero. The branching Filter keeps prices at least
$10,000, or even prices at least $5,000 below that threshold.
Preloaded input; same M1/Go 1.27.4 toolchain, five randomized paired
100-ms benchmark blocks. Both prior version and current main have conditional
specialization disabled. Parallel columns use the listed GOMAXPROCS scheduler
slots, not guaranteed distinct physical cores. Complete transforms include
cold callback plan construction and materialized result, not JSON input
parsing or CLI startup.

| Workload | v0.50.0 | Current main | Conditional prototype |
| --- | ---: | ---: | ---: |
| Tier Map | 18.498 ms | 18.578 ms | 2.903 ms |
| Tier ParallelMap, 1 slot | 20.404 ms | 19.818 ms | 2.993 ms |
| Tier ParallelMap, 2 slots | 10.305 ms | 10.744 ms | 1.617 ms |
| Tier ParallelMap, 4 slots | 5.934 ms | 5.513 ms | 0.965 ms |
| Tier ParallelMap, 8 slots | 4.716 ms | 4.484 ms | 0.778 ms |
| Branch Filter | 17.431 ms | 17.407 ms | 2.391 ms |
| Branch ParallelFilter, 1 slot | 19.406 ms | 18.964 ms | 2.356 ms |
| Branch ParallelFilter, 2 slots | 9.855 ms | 9.822 ms | 1.283 ms |
| Branch ParallelFilter, 4 slots | 4.861 ms | 4.852 ms | 0.751 ms |
| Branch ParallelFilter, 8 slots | 3.527 ms | 3.549 ms | 0.655 ms |

Tier Map improves 6.40× and four-slot ParallelMap 5.72× versus current
main. Branch Filter improves 7.28× and four-slot ParallelFilter 6.46×.
Tier Map cumulative allocations 1,807,472 → 993,360 B and
117,386 → 14,761 allocations; branching Filter 1,042,490 → 228,376 B and
102,660 → 35 allocations. Steps unchanged in every measured profile:
655,842 for Tier and 664,404 for BranchFilter, one typed hit per candidate
transform, no replays. Four-slot straight-line tax control 0.673 →
0.675 ms; cheap price filter 0.293 → 0.291 ms, with only one additional
64-byte worker-step counter allocation in the enabled experiment.
Cold Tier planning 5.136 µs, 7,096 B, 30 allocations; complete single-slot
prelowered chunk 2.902 ms, 986,169 B, 14,728 allocations.

CPython 3.14.5 on the same machine and price projection, 15 randomized
samples: tier comprehension 1.822 ms, prewarmed four-process pool
2.798 ms; conditional filter comprehension 2.002 ms, pool 4.343 ms.
Python excludes input loading and pool startup, and pool timings include
per-run dispatch and result transfer. Nutria's single-slot Map still trails
the comprehension; four-slot candidate is faster on this workload.
Do not extrapolate these timings across machines or general programs.

Actual native CLI (15 randomized blocks, GOMAXPROCS=4), process startup,
JSON load, transform, serialization and stdout included, byte-identical
output: Hello World 8.649 → 8.739 ms (default builds), tagged 8.682 ms;
Tier Map 35.052 → 21.085 ms, ParallelMap 23.936 → 19.555 ms, branching
Filter 33.101 → 19.937 ms, ParallelFilter 22.359 → 18.489 ms (current
default build versus tagged candidate). JSON and process work dominate
more of end-to-end execution than the preloaded kernel benchmark.

The unrelated negative/error tests preserve exact source diagnostic,
billing and ordered results in Map/Filter and explicit parallel modes,
including conditional budget boundaries, branch-local overflow/divide
failure, mixed kinds, all-path effect rejection and float signed zero.
The raw benchmark harness and dataset remain outside this implementation
change.

## References

[ADR 0029](0029-typed-parallel-kernels.md),
[ADR 0031](0031-parallel-crossover-and-platform-fallback.md),
[ADR 0034](0034-hybrid-executor-selection.md),
[conditional lowering and execution](../../compiler/typed_transform_conditional.go),
[parity tests](../../compiler/typed_transform_conditional_test.go).

## Isolation follow-up

The first opt-in implementation still changed the ordinary transform
plan struct and the signed Darwin arm64 default gzip binary exceeded
the fixed 7% cap by 157 bytes. Preserve the shipping straight-line plan
and worker path unchanged. The final prototype connects to a separate
conditional plan only when the ordinary path declines, behind a
compile-time-eliminated hook; the conditional plan and executor are not
compiled at all without the explicit tag. The two paths continue to use
the same existing worker-count policy, checked scalar IR, result
compaction and guarded reference replay. Consolidation of the worker
orchestration is a later graduation decision, not a default-runtime
change needed by this experiment.

The five-block table above measures the initial prototype. Three further
randomized paired blocks confirmed the isolated candidate: Tier Map
2.968 ms, four-slot ParallelMap 0.935 ms; Branch Filter 2.329 ms,
four-slot ParallelFilter 0.752 ms, with the exact same billed steps,
typed hits, and result parity. The before-arm timings in the second
session show appreciable machine noise, so use the original five-block
comparison rather than claiming a larger speedup from the noisier baseline.
The ordinary tax/cheap-filter allocation counts return to identical
pre-experiment counts even in the enabled profile.

Matched local stripped builds without VCS metadata: ordinary before/after
7,988,146 raw bytes, 3,429,467 → 3,429,502 gzip B; tagged candidate
8,004,994 raw / 3,437,403 gzip B. The tagged experiment is not distributed
within the regular cap. Exact signed-tree release checks remain authoritative.

## Cold-planning crossover follow-up

A review found that conditional plans regress eight- through 32-item
collections on the reviewer's machine. Do not share the eight-item
straight-line minimum: conditional lowering also allocates control-flow,
return-slot and path-cost metadata. Skip it before plan construction for
lists shorter than 64. Straight-line callbacks still specialize at eight.
The explicit parallel API retains its normal proof, input validation and
guarded serial fallback below the conditional threshold.

Five balanced-order 40-ms blocks on Apple M1, Go 1.27.4, using fixed
prefixes of the same Diamonds price projection (not a different dataset).
Complete serial transform, including planning and result materialization.
Tag off, original opt-in and updated opt-in medians in microseconds:

| Items | Tier Map off | Original | Updated | Branch Filter off | Original | Updated |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 8 | 2.733 | 5.725 | 2.642 | 2.457 | 5.674 | 2.385 |
| 16 | 5.281 | 6.112 | 5.279 | 4.913 | 5.897 | 4.851 |
| 32 | 10.624 | 6.919 | 10.357 | 9.706 | 6.528 | 9.515 |
| 64 | 20.467 | 8.592 | 8.619 | 19.296 | 7.866 | 7.860 |
| 128 | 42.140 | 11.752 | 11.819 | 38.211 | 10.372 | 10.390 |
| 256 | 82.725 | 18.106 | 18.135 | 76.458 | 15.465 | 15.406 |

This intentionally forgoes a small-cohort gain at 32 on this machine to
avoid the observed cross-machine regression. At 64, speedups remain
2.37x and 2.45x, respectively. The short-list allocation counts and billed
steps equal tag-off; straight-line controls retain their typed hit at eight
and unchanged allocation counts. No new caching or activation policy.
The threshold is a conservative experimental heuristic, not a universal
crossover guarantee. Regression tests assert boundaries 7/8 and 63/64/65,
Map/Filter and explicit parallel entry points. Existing conditional parity,
fallibility, mixed types and budget tests use full 64-item inputs so they
continue to exercise specialization, not only the short-list fallback.


## Graduation after v0.52.0

The Linux x86-64 v0.52.0 Diamonds experiment verified identical ordered
results and logical step charges on the same 53,940 prices. The conditional
prototype improved warm tiered discount Map 19.463 → 3.719 ms (5.23×) and
four-worker ParallelMap 9.412 → 2.185 ms (4.31×). The CPython comprehension
was 1.871 ms; the four-process Python pool was 2.644 ms. This is evidence
for specializing control flow, not a universal language ranking.

Share the numeric input/contract checks, lowering, typed plan, admission,
worker orchestration, ordered compaction and replay with ordinary
straight-line transforms. Keep each hot item loop separate. Conditional
chunks hoist constants once instead of re-entering the range executor
on every item; they dispatch only forward fused instructions with the
existing checked scalar arithmetic. The return register is written on
every proved path. Per-item path charges are accumulated and committed
only after all chunks succeed. The conservative maximum reserves the
budget logically, not as a new allocation or advance charge. A failed
item discards the speculative result and replays in original order.
Reject a leading local binding before allocating a plan. Preserve the
eight-item straight-line and 64-item conditional crossover thresholds.

```mermaid
flowchart TD
    A[Map / Filter or explicit parallel] --> B{Eligible numeric callback?}
    B -->|No| R[Existing guarded evaluator]
    B -->|Yes| C{Straight-line or conditional?}
    C -->|Straight-line ≥8| D[Fixed-cost typed plan]
    C -->|Conditional ≥64| E[Forward branches + min/max cost]
    C -->|Below threshold| R
    D --> F[Common budget and worker policy]
    E --> F
    F -->|Insufficient budget| R
    F -->|Fits| G[Separate scalar item kernels]
    G -->|All succeed| H[Bill exact steps and publish ordered result]
    G -->|Failure| R
```

Five alternating paired 100-ms benchmark blocks on Apple M1, Go 1.27.4,
same frozen price projection, preloaded data and complete ordered result.
The tier callback returns cents after discounts of 10%/5%/0%;
the tax control uses integer 8.25% tax rounded to cents, the cheap filter
keeps prices at least $10,000. Branch Filter uses the earlier mixed
predicate described above. Preparation and JSON loading are excluded.

| Workload | main at 1266a4e | Graduated candidate | Speedup |
| --- | ---: | ---: | ---: |
| Discount Map | 11.324 ms | 1.974 ms | 5.74× |
| Discount ParallelMap (4 slots) | 3.488 ms | 0.681 ms | 5.12× |
| Branch Filter | 8.538 ms | 1.216 ms | 7.02× |
| Branch ParallelFilter (4 slots) | 2.744 ms | 0.472 ms | 5.81× |
| Tax Map | 1.607 ms | 1.608 ms | 1.00× |
| Tax ParallelMap (4 slots) | 0.552 ms | 0.551 ms | 1.00× |
| Cheap Filter | 0.336 ms | 0.332 ms | 1.01× |
| Cheap ParallelFilter (4 slots) | 0.194 ms | 0.194 ms | 1.00× |

The serial discount allocation count fell from 156,599 to 53,974;
branching Filter from 102,660 to 35. The straight-line serial controls
preserve their allocation counts. Explicit parallel straight-line
transforms have one additional small worker-step array allocation.
All cases preserve ordered outputs and exact logical steps. Retain
ordinary and accelerated parity tests; JS/WASM and WASI exercise the
same regular conditional serial fallback without requiring a tag.
A separate release-size decision raises the regular tolerance from
7% to 7.5% against the same frozen baseline; the accelerated limit
remains 9%. The conditional tag is no longer necessary, while VM and
typed-loop research remain explicitly opt-in. See ADR 0015 and ADR 0043.
