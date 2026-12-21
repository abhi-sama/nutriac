# ADR-0010: Monotone effect bitsets and reverse-edge worklist

**Status:** Accepted (PRs #45 and #46)

## Context

Effect inspection must account for direct calls, known callbacks, recursion
and aliasing without executing user code. Treating every local mutation as
shared is unnecessarily conservative for safe parallel workloads.

## Decision

Represent effect categories in a compact bitset. Analyze linked functions and
known callbacks once, then propagate newly discovered bits through reverse
call edges using a worklist. Monotone union converges even through recursion;
a queued flag avoids redundant pending entries. Distinguish proven private
outer collection/seeded-generator mutation from shared or uncertain mutation.
Invalidate local ownership on possible escape, nested aggregation or unknown
calls. Keep `may_fail` separate from effects; unknown does not mean pure.

## Alternatives considered

Repeated whole-program scans, recursive call traversal, or a blanket ban on
mutation. Inferred effects are not runtime grants or a security proof.

## Consequences and evidence

The pinned 200-function chain prototype measured 445.398 µs for checking
versus 665.740 µs for checking plus inspection, with inspection opt-in. Refining
private/shared mutation changed matched non-mutating inspection times by
0.9–1.8% at 20/200/1,000 functions, allocations unchanged. These are not general
execution-speed measurements.

## References

[PR #45](https://github.com/nutria-lang/nutriac/pull/45), [PR #46](https://github.com/nutria-lang/nutriac/pull/46),
[effect propagation](../../compiler/effects.go), [measured workloads](../performance/effect-inspection.md).
