# ADR 0022: Reuse validated JSON object keys

**Status:** Proposed, measured locally (based on v0.48.0).

## Context

JSON object decoding already checks whether each string key exists in the
ordered dictionary. Calling the ordinary dictionary insertion method after
that check repeats the lookup, boxes the string again, and grows one key slot
to two for common two-field objects.

## Decision

Retain the string token returned by the standard decoder as the interface key.
Check for duplicates before decoding the child, then append the known-absent
key and assign its value directly after the child succeeds. Reserve two key
slots on the first successful field, leaving empty objects untouched.

This applies only to fresh private dictionaries built by the JSON reader,
including selected streaming items. General dictionary insertion is unchanged.
There is no interning, type coercion, parser replacement or change to key
ordering, error precedence, input limits or logical step charging.

## Consequences

The two-slot reservation trades one additional slot in single-field objects
for avoiding a growth allocation in two-field objects; reusing the existing
boxed key avoids an allocation per field. Empty objects and arrays of scalars
retain the same allocation counts.

On Apple M1, five randomized paired runs with Go 1.27.4 on a derived
3,072-order Sales Report input (repeated original fixture) measured
48,158 → 38,942 decoder allocations and 1,862,640 → 1,715,171 allocated bytes,
with identical 9,217 billed steps. Median individual paired runtime speedup
was 1.20×. Full application timing was noisy (paired median 1.02×); the
reduction in allocations was repeatable. Streamed 6,001-finding SARIF reduced
allocations from approximately 162,047 to 138,045 and retained 213,627 steps;
ten longer paired samples measured 18.53 → 17.98 ms. Go 1.21.13 pure-Go
builds showed the same narrow-object allocation savings and no confirmed
streaming regression after longer paired measurements.

Regression tests cover order, null values, escaped duplicate keys before
invalid child values, nested and wide objects, numeric type and negative zero,
and subsequent dictionary mutation. General JSON and streaming tests remain
the semantic baseline.

## Alternatives

A new decoder, global key cache or different dictionary representation might
reduce more overhead, but adds compatibility and lifetime risks. Profile
encoding and tokenization separately before considering them.
