# ADR-0013: Pinned timezone data and explicit time access

**Status:** Accepted (PRs #36, #37, #43, #44)

## Context

Host timezone databases differ across macOS, Linux and WASM, which can make the
same timestamp with a named zone resolve differently. Hidden clock access also
makes tests and agent decisions hard to replay.

## Decision

Bundle one compressed, pinned IANA database (2026c in this implementation),
load lazily, and reject offset-zone inconsistencies rather than guessing.
Require a numeric offset or Z, accept up to nanoseconds, reject unsupported
annotations and leap seconds in this slice. Represent timestamps as opaque,
immutable values; zone-preserving formatting and UTC conversion are explicit.
Signed exact elapsed duration uses seconds plus a signed nanosecond remainder.
`datetime.Now()` is a separate capability, denied by default, with a host
clock adapter for deterministic embedding and replay. No implicit local time.

## Alternatives considered

Depend on system tzdata, make time zone resolution optional, or silently correct
mismatched offsets. That would make the same valid program environment-sensitive.
A signed total-nanoseconds integer alone unnecessarily limits duration range.

## Consequences and evidence

Pinned zone data is 58,670 bytes compressed. The measured macOS ARM64 datetime
addition was 64,447 compressed binary bytes (reviewed in the release-size
baseline update). This is intentional portability data, not dependency creep.
Time zone data changes require an explicit reviewed release update.

## References

[PR #36](https://github.com/nutria-lang/nutriac/pull/36), [PR #43](https://github.com/nutria-lang/nutriac/pull/43),
[PR #44](https://github.com/nutria-lang/nutriac/pull/44), [pinned zones](../../compiler/datetime_zones.go),
[datetime reference](../language/datetime.md), [baseline decision](../release-size.md).
