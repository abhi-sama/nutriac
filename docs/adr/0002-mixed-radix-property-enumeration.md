# ADR-0002: Lazy mixed-radix property enumeration

**Status:** Proposed; implemented and tested in PR #51, not yet merged at recording time.

## Context

State-machine properties need every combination of phase, event and other
finite inputs. Materializing the Cartesian product costs memory proportional
to the total product; random sampling can miss rarely selected legal states.

## Decision

Declare domains explicitly with `:=`: integer ranges, local/imported enums,
and Bool (false, then true). Source-declared enum order determines enumeration.
Calculate the product cardinality during checking; reject a domain if
`domainSize > 256 / total` before multiplying. No sampling fallback.

Keep one value vector and a mixed-radix counter (one digit per parameter).
The rightmost digit advances fastest; carry to the left when it wraps.
Enumeration state is O(parameters), with O(cases × parameters) worst-case
generation time. Each case uses a fresh interpreter and fixture state;
fail at the first input not reaching an assertion (N5003) or other failure.
Replay actual ordered values, e.g. `Phase.Running,Event.Stop,true`, not indices.
Resolve enum identities again in each fresh interpreter. Seeded Int properties
remain separate; no exhaustive shrinking.

## Alternatives considered

Materialized tuples, ordinal replay and automatic enumeration. Ordinals change
meaning on enum reordering; automatic sampling changes completeness silently.

## Consequences and evidence

Apple M1, Go 1.27.4, five sample medians: 16/64/256 three-parameter combinations
0.61/1.46/4.15 µs and one 128 B allocation in every case. This measures the
lazy generator with a no-op assertion observation, not script execution.
Seven interleaved CLI samples for 256 cases: old Int range 145.94 ms, new Int
range 149.64 ms, mixed product 151.89 ms, including process/fixture isolation.
Seeded 136-case test: 80.83 → 81.07 ms. Native/WASM tests verified reordering,
import aliases, signed Int extremes, bounds, and first missing assertion.

## References

[PR #51 and source/evidence](https://github.com/nutria-lang/nutriac/pull/51),
[ADR-0008](0008-seeded-property-generation-shrinking.md).
