# ADR-0003: Parameter slots and compact local scopes

**Status:** Accepted

## Context

Callback-intensive workloads spend time and allocation constructing maps for
parameter bindings on every call. Small scopes also need not allocate general
scope maps when their size and eligibility are established during validation.

## Decision

Resolve parameter names to integer slots once per function. Store the first
four argument values inline in the call frame and copy overflow arguments into
a separate slice. Use eight inline reverse-scanned local bindings for eligible small scopes,
reusing scratch frames per machine and clearing values on return. Validated
functions with no locals skip the scope stack. Fall back to general scopes
for closures, match arms, REPL and larger or unproven scopes. Rebinding is
local to the call; passed collections still share their contents. Preserve
argument evaluation, closure capture, diagnostics and step accounting.

## Alternatives considered

Per-call parameter maps, or switching the entire interpreter to a bytecode VM
before measuring targeted improvements. Slot and scope changes preserve the
reference evaluator and address the measured allocation source directly.

## Consequences and evidence

The parameter-slot trial (seven paired Apple M1 samples, Go 1.27.4) reduced
1,000 calls from 609.23 → 531.95 µs and 717,264 → 381,216 B/op; rank 1,024
rows from 11.53 → 9.64 ms and 6,087,248 → 1,278,080 B/op. These are the slot
change's historical comparisons, not the aggregate effect of later changes.

## References

[Parameter slots decision](https://github.com/nutria-lang/nutriac/commit/97f1f42),
[matched measurements](../performance/parameter-slots.md),
[compact locals](../../compiler/compact_locals.go), [scope fast path PR #15](https://github.com/nutria-lang/nutriac/pull/15).
