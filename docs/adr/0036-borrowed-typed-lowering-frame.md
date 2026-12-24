# ADR 0036: Borrow the runtime frame during typed lowering

**Status:** Proposed fix to the experimental typed executor; no default
activation change.

**Source:** Regression on merged hybrid [3d3388c](https://github.com/nutria-lang/nutriac/commit/3d3388c6c7240dfb03ea7550f6b82d3a82136e5e).

## Context

With the experimental typed-loop tag linked, even a function that never
uses typed IR could allocate its ordinary call frame on the heap. Go 1.27.4
escape diagnostics traced `machine.call`'s `f` through the reference loop
dispatch, `tryTypedLoop`, `selectTypedLoopPlan` and `lowerLoop`. The
lowerer held a `*frame` field alongside heap-owned maps and plan state.
Go conservatively regarded the frame pointer as escaping through the
lowerer even though the finished plan stores only scalar kind facts and
instructions. The isolated typed-loop tag reproduced the same escape; the tag-disabled build did not.

## Decision

Pass the frame explicitly as a synchronous borrowed parameter to the
shared typed lowerer's block, expression and slot helpers. Do not store
the frame address in the lowering object, captured function, plan or
cache. Keep the same slot resolution, kind checks, plan generation and
source metering. Structural-only lowering can still pass a nil frame
because it does not consult runtime values. The collection callback
lowerer uses the same borrowed interface.

This is a compile-time ownership/escape-analysis fix, not a new optimizer
or language feature. Do not move frame storage to a shared pool, introduce
unsafe pointer tricks, or alter the transactional typed bridge or native
register lifetime policy.

## Alternatives considered

- Copy the frame on a cold lowering miss to isolate the caller: avoids
  the steady-state escape but copies unrelated state and can add a heap
  allocation when a new plan is constructed.
- Build-tag conditional changes or a separate lowerer: would hide the
  cause rather than express the actual non-retaining ownership contract,
  and risk divergence between range and collection planning.
- Rely on Go's optimizer to infer the lifetime in the old representation:
  the observed compiler diagnostics demonstrate why that isn't dependable.

## Consequences and evidence

Go 1.27.4 with all three experimental tags, before:
`compiler.go:750:2: moved to heap: f`; after: the lowering helpers,
`selectTypedLoopPlan` and `tryTypedLoop` report `f does not escape`,
and the ordinary call frame is no longer moved to the heap. The new
preboxed scalar identity regression fails on 3d3388c with exactly one
allocation/call in both the isolated typed-loop and combined profiles,
passes in the old ordinary build, and passes at zero on the fix. A second test confirms
zero allocations across an explicitly activated VM's reference fallback,
with equal returned value and billed steps.

Five randomized paired warm blocks on Apple M1, Go 1.27.4,
GOMAXPROCS=1, 120 ms per sample. Same pinned workloads, all three experimental tags
combined, reference evaluator selected for stock benchmarks. The fallback
fixture enters fused VM in the caller and runs a non-lowerable callee
through the reference evaluator; both modes bill 12,008 source steps.

| Workload | Before → after time | B/op before → after | Allocations before → after |
| --- | ---: | ---: | ---: |
| EvalLoopCalls | 487.078 → 358.005 µs | 148,984 → 20,856 | 3,606 → 2,605 |
| EvalRankRows1024 | 10.580 → 7.533 ms | 1,850,648 → 18,584 | 14,319 → 6 |
| VM → reference fallback | 358.514 → 271.697 µs | 141,080 → 12,952 | 2,620 → 1,619 |
| Fractal128 | 2.829 → 2.806 ms | 70,712 → 70,584 | 267 → 266 |
| WordCount1001 | 0.638 → 0.631 ms | 195,704 → 195,576 | 36 → 35 |

The difference is exactly 128 allocated bytes per eliminated frame on the
measured architecture, not a universal object-size guarantee. LoopCalls
and RankRows spend 26.5% and 28.8% less elapsed time; the actual hybrid
fallback spends 24.2% less. Fractal and WordCount have few function calls,
so little speedup is expected. Ordinary no-tag benchmark allocation counts
and bytes are identical before and after; measured timings varied by a few
percent. No claims about CLI startup or universal speedups.

Keep regression tests in both normal and combined-tag CI. The benchmark
harness and raw samples remain outside the implementation diff. This fix
does not change the prior opt-in decision, thresholds, size cap, or future
work on branch-bearing collection callbacks/numeric list storage.

## References

[ADR 0021](0021-typed-loop-specialization.md),
[ADR 0034](0034-hybrid-executor-selection.md),
[ADR 0035](0035-referenced-slot-bridge.md),
[typed lowerer](../../compiler/typed_loop.go),
[collection callback lowerer](../../compiler/typed_transform.go),
[ordinary call allocation regression](../../compiler/frame_allocation_test.go),
[combined fallback regression](../../compiler/bytecode_typed_loop_test.go).
