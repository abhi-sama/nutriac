# ADR-0004: Avoid boxing unused iteration indices

**Status:** Accepted

## Context

A value-only loop has no observable index binding. Converting each increasing
Go index into an interface value can allocate boxes even though the Nutria
program never consumes them.

## Decision

Select the value-only list loop once from its declared binding count and pass
only the item. Preserve the indexed path for two bindings, with identical
zero-based indices. Keep mutation guards, element replacement semantics, loop
control and interpreter step charging unchanged. Apply the same principle to
ASCII value-only string iteration where it is safe.

## Alternatives considered

Always boxing the index or eliminating index support. The single-binding
specialization avoids the unnecessary work without restricting expressiveness.

## Consequences and evidence

PR #16 measured 10,000 value-only list iterations on Apple M1 (nine interleaved
samples): allocations 9,745 → 1 and 0.556 → 0.428 ms. Word count allocations
780 → 35. YAML allocations were unchanged in that trial. Verify one/two binding
step-count parity around small-integer boxing thresholds and at large sizes.

## References

[PR #16](https://github.com/nutria-lang/nutriac/pull/16),
[ASCII iteration change](https://github.com/nutria-lang/nutriac/commit/289d8ba),
[loop evaluator](../../compiler/compiler.go), [regression tests](../../compiler/list_iteration_index_test.go).
