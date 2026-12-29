# ADR-0050: Compact storage for named match bindings

**Status:** Proposed (#151)

## Decision

Extend [ADR-0049](0049-binding-free-match-scopes.md) to named typed cases
and Result arms. The existing lexical walk already counts arm binding names
before checking the guard and body, skips ignored `_` names, and restores
the count at each arm's end. Remove the temporary named-binding exclusion
and keep the same eight-peak-live-slot bound. Closures, REPL and functions
whose peak exceeds eight retain the normal map scopes.

A single arm-entry path installs the selected arm's actual named values
into the owning compact frame, then runs the unchanged guard/body evaluator.
It snapshots the pre-arm floor and defers clearing back to that floor before
installing the bindings. Thus a false guard cannot leak a binding into the
next arm, and return, break, continue, tail reentry and diagnostic panic
all unwind both the bindings and ordinary declarations. The map path retains
its existing arm map and block behavior. Values are shared exactly as before;
no collection, tuple, Result payload or error string is copied by binding.

```mermaid
flowchart TD
    A[Selected typed or Result arm] --> B{Compact frame?}
    B -- No --> M[Existing arm scope map and block]
    B -- Yes --> C[Remember pre-arm floor]
    C --> D[Declare named bindings; ignore underscores]
    D --> E[Evaluate existing guard and body]
    E --> F[Restore floor and clear references on every exit]
    F --> G[Return existing value and flow signal]
    M --> G
```

No new scope pool, slot width, value representation, checker semantics,
effects, step charges or VM instructions. Binding-free literal, enum and
tuple cases still use the existing block entry; type and Result cases use the
shared arm entry in either representation.

## Alternatives

Do not insert a named arm map into the compact evaluator: it is not searched
when compact slots are active, and a second scope representation would add
allocation. Do not widen the frame or capture parent slots. Use one deferred
unwind boundary for arm bindings and body declarations, rather than allowing
arm binds to outlive rejected guards or creating two compact scopes per arm.

## Validation

The same source is run under compact and forced map paths at every billed
step-limit boundary. Compare complete diagnostics (including location/range),
return values, step counts, shared aggregate identity, guard side effects,
selected and rejected arms and scratch cleanup. Exercise nested arms, tuple
reification, partial `_` patterns, both Result alternatives, exact 8/9 peak
counts, loop control, panic exits and optional direct self-tail reentry.
Native regression tests require zero warmed allocations for a simple guarded
type case and successful Result case. See [measurements](../performance/binding-aware-match-scopes.md).
