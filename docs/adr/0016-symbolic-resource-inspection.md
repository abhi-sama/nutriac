# ADR-0016: Conservative symbolic collection-growth inspection

**Status:** Deferred draft experiment (PR #48), not merged.

## Context

Effects identify possible actions, not how much collection growth a program
may incur. An upper bound may help admission decisions, but logical slots are
not Go heap bytes, peak memory, termination or execution time.

## Decision explored

A separate opt-in resource inspection pass computes conservative cumulative
logical upper bounds for List elements, Dict entries and Set members. Compose
structural and supported symbolic bounds; preserve independently proven zero
or finite categories when other categories are unknown. Recursion may establish
zero collection growth without claiming termination. Classify native operations
explicitly and return unknown for unsupported quantities. Keep ordinary effect
inspection schema unchanged. Compact operation tags and analysis state to reduce
release binary growth.

## Alternatives considered

Estimate peak resident memory, claim bounds for arbitrary dynamic loops, or
make inferred bounds a new enforcement mechanism before validating soundness.
Keep the analyzer separate from runtime semantics.

## Consequences and evidence

PR #48's compact version reduced its prototype Darwin ARM64 gzip size by 5,562
bytes; at the then-current 5% cap it still exceeded the budget by 17,478 bytes.
Twenty-five runtime oracle cases checked actual logical growth against bounds.
A previous timing increase with unchanged allocations remains unexplained.
Shipping is deferred until practical value is established; the later 6%
cap does not resolve that cost/benefit question. Reassess against current main
before concluding either size or runtime feasibility.

## References

[Draft PR #48 and measurements](https://github.com/nutria-lang/nutriac/pull/48),
[ADR-0010](0010-effect-propagation.md), [ADR-0015](0015-fixed-release-size-gate.md).
