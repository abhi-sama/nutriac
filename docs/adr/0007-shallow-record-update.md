# ADR-0007: Shallow record copy with ordered overrides

**Status:** Accepted (PR #19)

## Context

Reconstructing a record with many unchanged fields is verbose and repeatedly
reads values that the compiler already knows belong to a fixed layout.

## Decision

Use `Point { ...p, x: 10 }`: require an explicit type, one base first and at
least one override. Evaluate and check the base once, copy the record's slots
shallowly, and evaluate overrides in their source order. A different record
declaration is rejected even if its fields look the same. Unchanged collection
values retain their references; do not imply deep immutability.

## Alternatives considered

Implicit type inference, multiple spread sources, arbitrary order and recursive
copying. These add dispatch and ambiguity or change sharing without explicit intent.

## Consequences and evidence

1,000 updates (median of seven Apple M1 runs), explicit construction → spread:
2 fields 0.42 → 0.38 ms; 8 fields 1.05 → 0.43 ms; 32 fields 2.95 → 0.51 ms.
Billed steps +8%, −20%, −40%, respectively; allocation counts unchanged.
This is strongest when many fields are preserved. Small examples can remain
explicit instead of using spread mechanically.

## References

[PR #19](https://github.com/nutria-lang/nutriac/pull/19), [construction plans](../../compiler/record.go),
[record update benchmarks](../../compiler/record_update_benchmark_test.go),
[ADR-0006](0006-nominal-record-enum-representation.md).
