# ADR-0001: Bounded exact dictionary literal preallocation

**Status:** Accepted (PR #40, included in v0.43.0)

## Context

Nutria dictionaries maintain a key-order slice alongside a Go map. Growing
both one entry at a time allocates unnecessary intermediate storage when
the complete literal's successful cardinality is already known.

## Decision

Reserve both structures from the source field count for dictionary literals
with 2–64 entries. Empty, single-field and larger literals use the existing
incremental construction path. Evaluate keys and values in source order;
reject duplicate keys before evaluating their values. Preserve insertion
order, error locations and billed steps.

## Alternatives considered

Reserve based on input length for arbitrary dictionaries or tallying loops:
that is not a distinct-key count and can allocate far too much for repeated
keys. Unbounded literal reservation also allocates for entries that might never
execute under a small step budget or an early failure. No public capacity API
or change to sets is needed.

## Consequences and evidence

Warm Apple M1, Go 1.27.4 literal trials (before → after): 4 fields 496 → 448
B/op, 6 → 4 allocations; 16 fields 2,680 → 1,544 B/op, 13 → 6 allocations;
64 fields 11,576 → 6,152 B/op, 19 → 6 allocations. YAML parsing allocated
1–4% fewer bytes without consistent end-to-end CLI speedup. This is an
allocation optimization, not a universal latency improvement.

## References

[PR #40](https://github.com/nutria-lang/nutriac/pull/40),
[values](../../compiler/values.go), [literal evaluator](../../compiler/compiler.go),
[regression tests](../../compiler/dict_literal_preallocation_test.go).
