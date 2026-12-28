# ADR-0047: Native membership operators

**Status:** Accepted (#144; merged in #145)

## Decision

Recognize contextual `in` and contiguous infix `!in`, preserving existing
identifiers and prefix negation of `in`; membership sits below ordering and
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

A globally reserved `in` was initially selected, but reconsidered after
review identified backward incompatibility for identifiers. Contextual infix
recognition preserves existing names without adding semantic ambiguity.
Python-style chained comparisons, separate container methods, materialized
ranges and new VM opcodes remain deferred.
