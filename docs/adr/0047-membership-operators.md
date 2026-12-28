# ADR-0047: Native membership operators

**Status:** Proposed (#144)

## Decision

Reserve `in` and contiguous `!in`; membership sits below ordering and
above equality. Reject ambiguous chains. Evaluate both operands once,
in source order, and negate only a successful Bool. List/Tuple traverse
with existing equality and meter each item; Dict/Set use existing key
rules, String uses substring search, and ranges use exact unsigned
distance checks without expanding. Fixed-shape arrays will be supported
when their runtime representation exists. Enum type membership and new
range-based bounds proofs are explicitly deferred.

Reference-first: make existing accelerators fall back rather than
introducing unmeasured opcodes. Keep effects and failure accounting, and
infer Bool using the existing conservative checker. Preserve the hot path
by dispatching membership outside the existing compound-expression switch.

## Evidence and release size

Five paired Apple M1 samples against v0.55.0: a 1,000-item miss is 4.85x
faster than a hand-written loop; unchanged allocations. Ordinary parse,
loop and sales-report medians remain within 1.5% after isolating dispatch.
See [measurements](../performance/membership-operator-pilot.md).

The signed prototype was 4,737 gzip bytes above the existing regular
ARM64 cap (7.5%). The maintainer explicitly approved a narrow increase
to **7.7%**. All target baselines remain frozen; the separate accelerated
cap remains 9% ([ADR 0015](0015-fixed-release-size-gate.md)).

## Alternatives

Contextual keyword, Python-style chained comparisons, separate container
methods, materialized ranges or new VM opcodes. Rejected for now in favor
of simple syntax, bounded work, compatible existing equality and a
measured reference implementation.
