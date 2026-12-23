# ADR 0024: Bypass recursive evaluator bookkeeping for leaves

**Status:** Proposed, measured locally against main e915424.

## Context

Every expression previously entered a nesting frame and deferred restoring it,
even for identifiers, literals, and resolved enum variants that evaluate no
child. This overhead is visible in ordinary dynamic scripts.

## Decision

Keep the step/cancellation charge first and check the same 512-level
logical nesting boundary. Return identifiers through the existing frame lookup
with the original borrowed-line flag, and evaluate literals through the
existing parsers. Resolved enum variants remain direct constants. Only
non-leaf expressions create a live nesting frame and defer its restoration.

No speculative execution, new type inference, caching, or capability
change. The normal evaluator handles child expressions and retains error
positions, evaluation order, and step semantics.

## Evidence

Apple M1, Go 1.27.4, pure Go, GOMAXPROCS=1; five randomized matched rounds
against the JSON-merged main. Median paired speedups for this change alone:
1.15× word count (1,001 words), 1.12× ranking (1,024 rows), 1.11× loop calls,
1.09× 128-row fractal, 1.03× streaming glob filtering. Allocation counts
are unchanged; parse and small-report controls are effectively unchanged.
Go 1.21.13 also passes the tests; its measured timing benefit is smaller,
with ranking within noise.

Tests cover parameter/captured/compact/borrowed values, literal failures,
resolved variants, exact nesting and step boundaries, and cancellation
before evaluation. Existing interpreter and experimental typed-loop tests
retain their original behavior.
