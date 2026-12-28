# ADR-0049: Compact storage for binding-free match arms

**Status:** Accepted (PR #152); extended by proposed [ADR-0050](0050-binding-aware-match-scopes.md)

## Decision

Do not disqualify a function from compact local storage merely because it
contains a `match`. During existing lexical validation, keep the function
eligible if every value and Result arm has no named pattern binding. An
explicitly ignored `_` is not a binding and `armScope` does not allocate a
map for it. Local declarations inside arm bodies still participate in the
existing peak-live-local calculation, with the same eight-slot bound.
A function with zero live locals can elide scope storage entirely.

Functions with any named pattern binding, closures, more than eight peak
live locals, or existing unsupported modes continue on the normal scope
path. Named arm bindings currently enter through `armScope` maps; compact
blocks do not consume these maps. Changing that runtime boundary is a
separate proposal (#151), not part of this eligibility change.

```mermaid
flowchart TD
    A[Validate lexical bindings] --> B{Existing compact restrictions met?}
    B -- No --> M[Ordinary map scopes]
    B -- Yes --> C{Any named match pattern binding?}
    C -- Yes --> M
    C -- No --> D{Peak live locals}
    D -- 0 --> E[Elide scope stack]
    D -- 1 to 8 --> F[Existing reusable compact frame]
    D -- Over 8 --> M
```

The evaluator, scope unwind, guard order, return/loop signals, source
positions and step accounting do not change. The existing compact frame
clears references on scope exit and call unwind; no per-arm storage cache
or additional pool is introduced. Neither the checker nor the VM instruction
set changes.

## Alternatives

Do not simply remove both `match` restrictions: non-ignored typed and
Result bindings would become invisible. Do not increase the compact frame
width or add a separate match-frame representation; neither is necessary
for this improvement. Keep named arm bindings out of compact frames until
the binding-aware runtime is independently validated.

## Validation

Regression tests compare the same programs on compact and explicitly
forced map scopes, including typed and tuple guards, nested arms, ignored
Result arms, loop flow, eight vs nine live locals, named-binding fallback,
and cleanup after runtime failure. Native allocation tests also require
zero heap allocations for simple binding-free literal and Result calls.
See [measurements](../performance/binding-free-match-scopes.md) for
state machine and ordinary workload benchmarks.
