# ADR 0034: Select the executor at guarded range boundaries

**Status:** Experimental (merged PRs #98 and #100; not a default release commitment).

**Source:** [#98](https://github.com/nutria-lang/nutriac/pull/98),
[#100](https://github.com/nutria-lang/nutriac/pull/100),
[hybrid implementation](https://github.com/nutria-lang/nutriac/commit/d75da9ac71725882f99171bfe8670c4789463e3b).

## Context

The reference evaluator implements Nutria's dynamic semantics. The typed
IR specializes numeric loops and reductions into unboxed registers;
the fused bytecode VM reduces general function-call and control-flow
dispatch. Neither is uniformly faster. Selecting the VM for an entire
eligible function prevented that function's numeric ranges from reaching
the existing typed executor. On the same warmed integer/branch workloads,
the previous combined mode was nearly five times slower than typed IR.

The runtime must not trade away first-error ordering, source metering,
cancellation, or capability/worker isolation for compute performance.

## Decision

Use a hybrid architecture with a single semantic reference:

| Region or execution context | Preferred path |
| --- | --- |
| VM-lowerable general control flow and calls | Fused VM |
| Eligible ascending unit-stride range, at least 64 iterations | Guarded typed IR at VM range entry |
| Numeric list/dictionary reductions in unsupported VM functions | Reference evaluator's existing specialized loop path |
| Homogeneous supported collection callbacks | Existing typed Map/Filter kernels and private parallel policy |
| Closures, other unsupported constructs | Reference evaluator |
| Guarded parallel-worker execution and serial replay | Reference evaluator for ordinary function/loop execution; existing collection guards remain authoritative |

```mermaid
flowchart TD
    A[Function call] --> B{Fused VM can lower function?}
    B -->|No| C[Reference evaluator and guarded typed list or range paths]
    B -->|Yes| D[Fused VM executes prefix and evaluates range]
    D --> E{Typed range proof and runtime guards}
    E -->|Successful speculation| F[Commit written registers and billed steps]
    E -->|Unsupported or failed| G[Execute ordinary VM range]
    F --> H[Resume fused VM after the range]
    G --> H
```

The VM evaluates and charges the range expression and validates its bounds
before attempting typed IR. A typed attempt uses the existing structural
proof, finite scalar/type guards, 64-iteration threshold, bounded type-shape
cache, arithmetic and remaining-step checks. Descending, non-unit-stride, tiny and
unsupported ranges retain ordinary execution. A structural rejection is
stable; a dynamic type mismatch can retry later. The [slot bridge](0035-referenced-slot-bridge.md)
exposes only the outer locals needed by the body. A typed success commits
its updates and exact billed steps once and skips the completed range; a
failure publishes neither state nor billed work. Ordinary VM execution
then starts at the original range head, not at the function entry. No
prefix, range expression, or visible effect is repeated. If an entire
function is not VM-lowerable, its reference path remains available.

Cancellable embedded contexts and guarded worker/replay contexts cannot
enter the speculative range path. Existing worker isolation and source
budget guards remain authoritative. No new language syntax or effect grants.

## Alternatives considered

- **VM-first for entire functions:** simple dispatch, but hides eligible
  numeric loops from faster typed IR.
- **Typed-first for entire functions:** would send mixed numerical/general
  code back through the tree walker, losing the VM's call/control-flow win.
- **JIT/LLVM as the default:** compilation/setup costs and an additional
  runtime dependency require separate evidence and a crossover policy.
  Keep LLVM a research comparison, not a dependency of this experiment.
- **Unconditional execution of either fast path:** rejected; dispatch is
  constrained by proof, type, threshold, budget, depth and context guards.

## Consequences and evidence

Pinned warm workloads on Apple M1, Go 1.27.4, GOMAXPROCS=1,
five randomized paired blocks at 120 ms, loaded source and warm plans:

| Workload | Previous combined mode | Hybrid | Typed only | Fused only |
| --- | ---: | ---: | ---: | ---: |
| Integer 20k | 1.296 ms | 0.270 ms | 0.272 ms | 1.326 ms |
| Branch 20k | 2.435 ms | 0.495 ms | 0.492 ms | 2.471 ms |
| Float 20k | 0.374 ms | 0.373 ms | 0.373 ms | 6.446 ms |
| Call-heavy 50× | 9.454 ms | 6.731 ms | 26.043 ms | 6.729 ms |
| Fractal128 | 1.051 ms | 1.061 ms | 2.875 ms | 1.067 ms |

The integer and branch kernels recover 4.81× and 4.92× versus previous
combined execution with exact output and billed steps. Float specialization
already worked through the reference path. Call-heavy/fractal hit no
typed ranges and match the new fused-only build; do not attribute the
between-build timing difference in the call-heavy workload to typed IR.
These are warm experiment measurements, not default CLI startup figures.

Retain explicit opt-in activation. The VM-only tag selects fused bytecode;
combined VM and typed-loop tags allow the hybrid. Add
`nutria_experimental_parallel` to the combined build to retain regular
collection APIs. The historical two-tag build retains isolated loop research.
Neither the normal release nor a tagged binary with no runtime opt-in
changes its default execution mode. The legacy explicit fusion switch
remains an alias, and the unfused VM remains an internal comparison.

Keep both combined profiles in CI, including the Go-version matrix and
targeted race checks. Require reference-equivalent output, first diagnostic,
partial output and exact step boundaries, as well as tests proving actual
executor selection and guarded replay. Retain the fixed 7% release size cap
of [ADR 0015](0015-fixed-release-size-gate.md) and
[ADR 0032](0032-graduate-collection-transforms.md). Tagged experimental VM
binaries are not distributed as the ordinary release.

Reconsider default activation only after cold startup, representative
applications, binary size and cross-platform semantic parity justify it.
Do not infer universal speedups or default readiness from warmed kernels.

## References

[ADR 0012](0012-specialized-bytecode-vm.md),
[ADR 0021](0021-typed-loop-specialization.md),
[ADR 0035](0035-referenced-slot-bridge.md),
[VM range boundary](https://github.com/nutria-lang/nutriac/blob/d75da9ac71725882f99171bfe8670c4789463e3b/compiler/bytecode_experiment.go),
[hybrid parity tests](https://github.com/nutria-lang/nutriac/blob/5367583ec1ba0791b3c971b5a8a8a895dcf732ca/compiler/bytecode_typed_loop_test.go),
[parallel isolation tests](https://github.com/nutria-lang/nutriac/blob/5367583ec1ba0791b3c971b5a8a8a895dcf732ca/compiler/bytecode_typed_parallel_test.go),
[measurements and activation](../performance/bytecode-experiment.md).
