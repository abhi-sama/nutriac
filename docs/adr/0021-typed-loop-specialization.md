# ADR 0021: Guarded typed-loop specialization and dedicated reductions

**Status:** Experimental (PRs #64–#68 merged; included in v0.48.0 source, not enabled in released executables).

## Context

Dynamic dispatch, boxed values and per-iteration allocation dominate some
numeric loops. A general JIT would add compilation latency, dependencies and
cancellation complexity to a small interpreter.

## Decision

Lower eligible loops to a compact typed IR with unboxed registers, fused
instructions and guarded entry. Keep permanently unsupported structures
separate from retryable dynamic type mismatches. Bound cached plans and avoid
cold planning for small loops. Use single-pass dedicated numeric reductions
and checked literal-key dictionary reductions without intermediate lists.
Retain interpreter fallback, precise source-order errors and logical step
accounting; speculative results are not published on failure.

Keep the experiment behind `nutria_experimental_typed_loop` and a private
test activation gate. The LLVM backend is a differential test comparison,
not a shipped runtime dependency or a public JIT.

## Consequences and evidence

Warm numeric kernels improve substantially on the measured M1 workloads;
direct dictionary-key reduction improves the preloaded 3,072-order reduction
by 8.19× with identical billed steps. Full Sales Report improves 1.19× in
the paired experiment because JSON loading dominates. Small loops and late
guard failures may not benefit. These are experimental measurements, not
claims about default CLI performance.

See the [typed IR experiments](../../experiments/typed-loop-ir/README.md),
[readiness](../../experiments/typed-loop-ir/readiness.md),
[dedicated reductions](../../experiments/typed-loop-ir/reductions/) and
[dictionary reduction](../../experiments/typed-loop-ir/dictionary-reduction/).
Implementation: [#64](https://github.com/nutria-lang/nutriac/pull/64),
[#65](https://github.com/nutria-lang/nutriac/pull/65),
[#66](https://github.com/nutria-lang/nutriac/pull/66),
[#67](https://github.com/nutria-lang/nutriac/pull/67),
[#68](https://github.com/nutria-lang/nutriac/pull/68).

## Evolution (December 23, 2026)

[ADR 0034](0034-hybrid-executor-selection.md) records an additional
experimental activation route in merged PR #100: an explicitly selected
combined native VM/typed-loop build uses typed IR at eligible VM range
boundaries. The default release and the standalone typed-loop research
profile remain unchanged. [ADR 0035](0035-referenced-slot-bridge.md)
describes the referenced-slot transfer and success-only write-back.

[ADR 0036](0036-borrowed-typed-lowering-frame.md) records the follow-up
frame ownership correction for the shared lowering code.
