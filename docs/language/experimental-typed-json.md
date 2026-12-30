# Experimental strict JSON documents (#119, slice 1)

Build locally from source:

```sh
go build -tags nutria_experimental_typed_json -o nutria-typed-json ./cmd/nutria
```

This is an opt-in foundation for checked model/tool output. It is not a
regular-release feature. This page describes the Slice 1 Document boundary;
see [Slice 2](experimental-typed-json-decode.md) for typed decode, schema
export, homogeneous collection and nullable contracts. Typed encoding remains
separate.

```nutria
pkg main
import (enc/json, core/result)

fun Main() {
    let doc = json.Parse("{\"count\":1.0}")
    Println(doc) // <JSON Document>

    let attempt = json.TryParse("{\"count\":1,\"count\":2}")
    if !result.Ok(attempt) {
        let details = result.Details(attempt)
        Println(result.Code(attempt)) // invalid_json
        Println(details["errors"][0]["code"]) // duplicate_key
        Println(details["errors"][0]["path"]) // /count
    }
}
```

Both parsers accept exactly one JSON value, including scalar roots, and
validate UTF-8, JSON grammar, Unicode escape pairing, and uniqueness of
decoded object keys (including equivalent escape spellings). No numeric
conversion occurs: integers, decimals and exponents remain original byte
ranges. Numeric representability is a future typed-decoding decision, not
a restriction of JSON syntax. There is no Unicode normalization, string
coercion, or special treatment of a field name. Legacy generic JSON and
streaming APIs are unchanged.

The document owns a detached source string and private 16-byte token
entries with half-open byte spans; each token's successor skips its
subtree. Small indices grow from eight to 32 entries; larger inputs use
bounded 256-token pages with O(1) access, not whole-index copying or
speculative allocation based on input length. Documents do not expose
their source, permit mutation, support JSON serialization, or act as a
guest type operand. The document is consumed by [typed decoding in Slice 2](experimental-typed-json-decode.md).
It may be retained or passed within guest code, but not converted into a Go
prepared-program host value.

## Failure behavior

- Parse stops execution with N3041 on malformed input. TryParse instead
  returns a failed Result with code `invalid_json`; no partially parsed
  value becomes visible.
- `result.Details(r)` returns a detached Dict, or null for success and
  failures without structured metadata. Failure code and message access,
  matching and constructors are unchanged. It returns a new mutable
  Dict/List tree on each call; modifying it cannot mutate the Result.
- The Dict has `errors` (a List) and `truncated` (Bool). Parsing yields
  one error, with `truncated: false`. Each error has `code`, `path`,
  `path_truncated`, `start`, `end`, `expected`, `actual`, `message`.
  Codes are `invalid_syntax`, `invalid_utf8`, `invalid_surrogate` and
  `duplicate_key`. The path is a JSON Pointer (root is the empty String);
  escaped property names use ~0 and ~1. A path truncated at 1,024 UTF-8
  bytes is only a prefix and not a complete pointer. Offsets are
  zero-based byte offsets into the original JSON string; end is exclusive.
  EOF uses a zero-width span. Raw UTF-8 is validated before grammar, so
  an invalid UTF-8 byte is reported at root before lexical validation.
- Wrong argument kinds or arity, cancellation, step limits and hard
  resource limits remain fatal. Source is at most 1 MiB, value depth at
  most 128 (root depth zero), total tokens at most 262,144 (including
  keys). N3042 reports these document-specific limits; an exhausted
  execution budget follows the normal step-limit diagnostic. Input scans,
  token creation, page growth, key processing, ownership copying and
  details extraction are metered. No file, network, or host grant is
  required.
- Returning a structured failure directly through the opt-in prepared Go
  value boundary currently fails explicitly, rather than silently losing
  the details. Extract `result.Details` within guest code before crossing
  that boundary. The opaque Document is likewise not transportable.
- Parallel callbacks using these APIs execute through guarded serial replay
  pending dedicated worker-budget/ownership validation. Spawned workers
  still deny the new APIs; the original machine admits only the explicitly
  classified, proven serial-only natives. Other isolation guards remain in
  force, including on failure and budget exhaustion.

See [ADR 0055](../adr/0055-strict-json-documents.md) and the
[benchmark](../performance/strict-json-documents.md).
