# ADR 0035: Bridge only referenced typed-loop slots and commit the write set

**Status:** Experimental (merged PR #100, not enabled in ordinary releases).

**Source:** [Referenced-slot fix](https://github.com/nutria-lang/nutriac/commit/b396ad3fe5dd32c592b6631e6ca42e3e902f7e0c),
[release isolation](https://github.com/nutria-lang/nutriac/commit/5367583ec1ba0791b3c971b5a8a8a895dcf732ca),
[#100](https://github.com/nutria-lang/nutriac/pull/100).

## Context

The initial VM-to-typed-IR bridge copied every visible local into a private
frame and copied every value back after success. A loop that reads or writes
only a few scalars should not pay for unrelated bindings. Crossing the
compact-frame width also created an unnecessary scope map. The typed lowerer
already discovers which outer slots its loop instructions reference and
which are potentially written.

## Decision

Reuse the typed lowerer's bounded structural walk at VM lowering time to
collect the referenced outer slot names and potential-write flags. Resolve
those names to the current lexical VM registers before introducing the
iterator binding. Retain only that mapping and the loop statement. The
iterator belongs to the typed plan; the range bounds are evaluated and
charged by the VM before handoff; neither is a bridge slot. Unsupported
structures retain no bridge mapping.

- Transfer only the referenced slots. This includes assignment destinations
  whose existing scalar type must be checked, even if the old value is not
  otherwise read on the current path.
- Use the existing compact frame for narrow interfaces; use a scope map
  only if the referenced set exceeds its capacity.
- The ordinary typed runtime proof and dynamic entry checks remain the
  authority for specialization. The structural capture has no runtime
  values and does not replace the typed execution-plan cache.
- Commit only registers marked potentially written, including any branch
  that can write them. Reading an unrelated or read-only register never
  causes a write-back. Failure commits neither register changes nor billed
  steps; normal VM execution preserves the reference diagnostic and budget.

For V visible bindings, R referenced outer slots and W potentially
written slots, the old bridge performed O(V) transfers in each direction.
The new bridge performs O(R) input transfers and an O(R) scan with only W
write-backs. Temporary bridge storage is O(R), with constant-width compact
frames in common cases. This is a per-range boundary cost, not a
per-iteration cost. The extra structural walk is bounded and done during
VM lowering; the actual typed plan and its dynamic guards still obey the
64-iteration runtime planning threshold.

Compile the optional shape-slot collection out of the normal build using the
existing experimental typed-loop build constant. The regular typed collection
kernels share the lowerer but do not need bridge metadata.

## Alternatives considered

- **Copy all visible bindings:** straightforward but allocates and boxes
  unused values and may force a larger scope map.
- **Separate AST liveness analyzer:** duplicate language eligibility and
  scope reasoning would invite drift. Reuse the existing bounded walker.
- **Share the final typed plan's slot metadata directly or operate on VM
  registers without a frame:** promising next refinement to remove the
  additional structural pass/frame boundary. Deferred until it can be
  measured and preserves dynamic retry, plan-cache limits, metering and
  transactional write-back.
- **Write directly into VM registers during speculation:** rejected;
  partial writes on overflow, budget exhaustion or type rejection would
  make correct replay impossible.

## Consequences and evidence

Apple M1, Go 1.27.4, GOMAXPROCS=1, five randomized paired warm blocks
against initial hybrid commit d75da9a. Pinned `total += delta*i` range,
64 iterations, two referenced locals in every fixture plus the separately
evaluated range parameter and varying unrelated locals. Timings include
the entire prepared function. Output, typed/VM hits and logical steps match.

| Visible locals | Time before → after (µs) | B/op before → after | Allocs/op before → after |
| ---: | ---: | ---: | ---: |
| 3 | 1.429 → 1.414 | 560 → 560 | 5 → 5 |
| 15 | 2.739 → 1.659 | 1,904 → 560 | 22 → 5 |
| 35 | 4.399 → 2.150 | 3,216 → 560 | 42 → 5 |
| 67 | 7.128 → 2.844 | 6,032 → 560 | 74 → 5 |

At 67 visible locals, 64 iterations: 2.51× faster, 90.7% fewer allocated
bytes and 93.2% fewer allocations. At 20,000 iterations: 274.897 →
269.833 µs and 75 → 5 allocations; compute dominates the longer range.
The 560 B/op is total warm benchmark allocation, not zero allocation or
peak resident memory. Cold lowering LoopCalls 6.342 → 6.503 µs;
Fractal128 11.431 → 11.329 µs. These local results do not establish
universal speedups.

The first implementation exceeded the regular Darwin arm64 compressed
budget by 101 B because the normal collection lowerer also linked the
shape-slot tracking path. The experimental compile-time guard restored
all four unchanged signed release-size gates; Darwin arm64 3,429,730 B
versus the 3,429,842 B cap (112 B headroom). Preserve the gate rather than
enlarging the budget for an optional experiment.

The regression test asserts exactly four referenced slots, two read-only
and two potentially written, in a branch-bearing loop surrounded by 32
unrelated locals. It exercises both branch outcomes and verifies output,
billed steps and executor selection. Additional hybrid tests cover tiny
ranges, dynamic retries, nested scopes, failures, cancellation and worker
replay. Benchmark harness and raw data remain separate from production PR.

## References

[ADR 0034](0034-hybrid-executor-selection.md),
[ADR 0021](0021-typed-loop-specialization.md),
[bridge implementation](https://github.com/nutria-lang/nutriac/blob/5367583ec1ba0791b3c971b5a8a8a895dcf732ca/compiler/bytecode_typed_loop.go),
[shared lowerer](https://github.com/nutria-lang/nutriac/blob/5367583ec1ba0791b3c971b5a8a8a895dcf732ca/compiler/typed_loop.go),
[referenced-slot regression](https://github.com/nutria-lang/nutriac/blob/5367583ec1ba0791b3c971b5a8a8a895dcf732ca/compiler/bytecode_typed_loop_test.go),
[benchmark evidence](../performance/bytecode-experiment.md).
