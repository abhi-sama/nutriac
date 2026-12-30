# 0055: Immutable strict JSON documents for typed boundaries

**Status:** Experimental prototype, issue [#119](https://github.com/nutria-lang/nutriac/issues/119).

## Decision

Require an explicit immutable JSON document before typed decoding. Parse
syntax once into an owned source plus a compact, indexed representation,
with exact numeric lexemes, decoded-key uniqueness and strict Unicode.
Do not create a generic mutable Dict/List and later treat it as validated
wire data: it has lost precision/provenance and may have changed.

Use strict and Try native calls. Ordinary malformed data is a recoverable
Result only in Try; fatal authority, limits and programmer errors are not
caught. Optional structured details are detached at access; existing
Result constructors and failure code/message behavior remain compatible.
Do not expand the Result failure representation in the ordinary build.

## Consequences and follow-up

- No generic decoding behavior or new language syntax changes in slice 1.
  Both APIs and details are source-build-only under
  `nutria_experimental_typed_json`.
- Compact prefix/page index avoids repeated large index copies and bounds
  speculative storage. The parser owns source and index after success;
  syntax failure never transfers partial data.
- Next slice adds statically resolved Nutria declarations as authoritative
  targets, exact numeric conversion, explicit collection/nullable contracts,
  closed record decoding, deterministic bounded aggregated failures, and
  JSON Schema export. A third slice adds typed encoding. No general
  generics, implicit schema fetch, first-class Type values or vendor SDK.
- No permanent type proof attaches to mutable decoded collections; future
  contract/encoding boundaries revalidate.
- Do not graduate until correctness, portability, metering, end-to-end
  typed workload and size evidence justify it. Keep issue #119 open.

See [API and limits](../language/experimental-typed-json.md) and
[local benchmark](../performance/strict-json-documents.md).
