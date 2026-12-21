# ADR-0006: Indexed record layouts and interned enum values

**Status:** Accepted

## Context

Records have fixed declared fields and enums have finite, nominal identities.
Using independent string maps or constructing enum values repeatedly would
repeat resolution and allocation at runtime, and could conflate same-named
values from different packages.

## Decision

Build a field-name-to-slot map once per record declaration. Each record value
stores positional values; construction plans map source-order field expressions
to declaration-order storage. One- and two-field records use inline storage in a single allocation; wider
records allocate their positional slices separately.
An enum declaration has an interned variant per name in a machine, plus source
order. Exact record/enum declaration identity underlies contracts and comparisons.
Same-named declarations from different packages remain distinct; enum variants
are not strings, ordered integers, or implicit JSON values.

## Alternatives considered

Structural matching by field name or enum ordinal/string conversion. These
would weaken nominal contracts and impose repeated lookups or ambiguity.

## Consequences and evidence

Fixed slots reduce repeated construction work; identity is run-local, so values
must not be transferred between independent interpreters as pointers. Record
read-only fields are shallow, not recursively immutable. The enum state-machine
workload validates exact transition results and billed steps; no isolated speedup
is attributed solely to this representation.

## References

[Record implementation](../../compiler/record.go), [enum implementation](../../compiler/enum.go),
[first-class enums](https://github.com/nutria-lang/nutriac/commit/0624443),
[record contracts PR #24](https://github.com/nutria-lang/nutriac/pull/24), [benchmark guide](../performance/README.md).
