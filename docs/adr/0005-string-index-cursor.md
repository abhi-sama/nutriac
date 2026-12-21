# ADR-0005: One-entry Unicode string-index cursor

**Status:** Accepted (PR #17, released in v0.34.3)

## Context

Indexing a UTF-8 string by code point normally scans from byte zero. Reading
all n code points by index can cost O(n²), especially for multibyte input.

## Decision

Cache the last code-point index and its byte offset for one string per
interpreter. Repeated or forward lookups on the identical backing string
resume from that position; other strings and backward lookups restart.
Hold the source string alive. Compare backing identity and length without
reading unsafe memory; the length protects shared prefixes with different ends.
Sequential traversal then decodes each code point at most a constant number
of times. Arbitrary indexing is still O(n) worst case. Preserve Unicode,
malformed UTF-8, bounds errors and billed steps.

## Alternatives considered

Build a rune-offset index for every string (O(n) storage and eager work), change
index semantics to bytes, or always rescan. A one-entry cursor is low-cost for
common forward scans and retains existing semantics.

## Consequences and evidence

10,000 forward indexed reads (Apple M1, seven paired samples): ASCII 35.20 →
2.48 ms; multibyte `é` 112.91 → 2.61 ms. Allocations and 100,010 billed steps
were unchanged. Direct iteration remains preferable when positions are not needed.

## References

[PR #17](https://github.com/nutria-lang/nutriac/pull/17),
[cursor](../../compiler/string_index.go), [tests](../../compiler/string_index_test.go).
