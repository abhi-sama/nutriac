# 0057: Typed JSON encoding and round-trip validation

**Status:** Experimental prototype, issue [#119](https://github.com/nutria-lang/nutriac/issues/119).

Requires [ADR 0055](0055-strict-json-documents.md) and
[ADR 0056](0056-typed-json-decode.md). The same static, closed, acyclic
contract governs Decode, Encode and Schema. Encode returns a detached
String; TryEncode returns a Result with bounded structured errors for
invalid values. Wrong call/target configuration, step/cancellation
and resource limits remain fatal. Encode errors use value JSON Pointer
paths with `start: -1, end: -1` because no source Document exists yet.

Walk the current value, not a cached validation proof. Do not coerce
numbers, reconstruct missing record fields, accept structurally similar
nominal types, replace malformed Unicode or serialize nonfinite Float.
Finite Float uses the same shortest-decimal round-trip policy as
Decode, including signed zero. Records emit fields in declaration order,
enums unqualified variant names, homogeneous Lists in element order and
String-keyed Dicts in their existing insertion order. The latter
preserves Nutria's iteration semantics; this is deterministic for a
given value, not universal canonical JSON across insertion histories.

Count every emitted token (including keys), bound exact escaped bytes
before allocating/growing, and independently meter scanning, traversal,
growth copies and final detached output. Use the strict Document
parser ceilings (1 MiB, 262,144 tokens, depth 128) and existing
execution budgets. No partial output escapes on any failure. Only
pure traversal occurs, under the existing guarded serial JSON policy.

Round-trip invariant for successful encoding under sufficient budgets:
Decode(Parse(Encode(v,T)),T) yields the same kinds, nominal identities,
numbers (Float bits), strings, record fields, collection contents and
iteration order. Shared references become separate values; alias identity
is not a JSON property. Tests validate the invariant, not an extra
runtime reparse on every Encode. No typed external schemas, new authority,
default-build activation or changes to generic JSON APIs.

See [API](../language/experimental-typed-json-encode.md) and
[measurements](../performance/typed-json-encoding.md).
