# ADR-0008: Deterministic property sampling and bounded shrinking

**Status:** Accepted (PR #39)

## Context

Sampling can miss legal boundary values, and a property can return early for
every input and falsely pass. A reported failing random input must be replayable
rather than merely reproducible by chance.

## Decision

Seeded Int properties run eight fixed edge values followed by 128 SplitMix64
outputs from an explicit seed; fail if none reaches an assertion. Record
assertion coverage by input, including helpers. Explicit exhaustive integer
ranges (bounded to 256) never fall back to sampling. Shrink only seeded
assertion mismatches, using up to 64 isolated probes toward zero; accept only
the same assertion location and mismatch kind. Keep the original input, seed,
diagnostic and replay command. Encode exact Int provenance as decimal strings
in JSON, avoiding JavaScript numeric precision loss.

## Alternatives considered

Automatic exhaustive/sampled mode, random-only inputs, shrinking arbitrary
runtime errors, or replacing the original failing input. These obscure coverage
and may misrepresent the cause of failure.

## Consequences and evidence

Reviewer examples: the guarded property now fails N5003, the exhaustive range
finds the failed input 100, and a seeded failure shrinks from 9007199254740993
to 4 without losing original replay. Shrinking is bounded, not globally minimal.
[ADR-0002](0002-mixed-radix-property-enumeration.md) requires stronger
per-case coverage for all exhaustive domains.

## References

[PR #39](https://github.com/nutria-lang/nutriac/pull/39),
[property implementation](../../compiler/property.go), [tests](../../compiler/property_test.go),
[testing guide](../language/testing.md).
