# Experimental typed JSON decoding and schema export (#119, slice 2)

Source-build only: `nutria_experimental_typed_json`. The [strict Document
parser](experimental-typed-json.md) is the mandatory first boundary. The
regular CLI, legacy generic JSON APIs and ordinary syntax are unchanged.
Typed encoding and round-trip validation are described in [slice 3](experimental-typed-json-encode.md).

```sh
go build -tags nutria_experimental_typed_json -o nutria-typed-json ./cmd/nutria
```

Nutria declarations are the authority, not a model provider or imported
schema. For example:

```nutria
pkg main
import (enc/json, core/result)

enum Severity { Low, Medium, High }
record Finding {
    title: String,
    severity: Severity,
    line: Int,
    confidence: Float?,
    labels: List[String]
}

fun Main() {
    let document = json.Parse("{\"title\":\"Validate input\",\"severity\":\"High\",\"line\":415.0,\"confidence\":null,\"labels\":[\"review\"]}")
    let attempt = json.TryDecode(document, Finding)
    match attempt {
        ok(finding) {
            Println(finding.severity)
            Println(finding.line)
        }
        err(_, _) {
            Println(json.Dumps(result.Details(attempt)))
        }
    }
    Println(json.Dumps(json.Schema(Finding)))
}
```

## Contract operands and boundaries

- `json.Decode(doc, Target)` stops on invalid data. `json.TryDecode(doc,
  Target)` returns Result. Call `json.Parse` / `json.TryParse` first; a
  String or a generic JSON Dict is not a Document.
- The target is a syntactic, statically resolved declaration/contract:
  `Finding`, `models.Finding`, `Int`, `List[Finding]`,
  `Dict[String, Int]`, or `String?`. A variable containing a name, a
  runtime type object, or an aliased Decode function is not a target.
  These special direct calls recognize the actual `enc/json` import and
  its import alias. They do not introduce first-class Type values or
  general-purpose generics.
- Records must include every field exactly once, even nullable fields.
  Unknown and missing fields are errors, not defaults. Plain Dict/List
  fields without explicit member contracts, untyped fields, Set, Tuple,
  timestamps and recursive/oversized contract graphs are not supported
  as closed JSON decoding targets. The bare ordinary List/Dict
  contract retains its historical shallow meaning elsewhere.
- Enums use exact case-sensitive, unqualified variant names. JSON Strings
  never coerce to numbers or Bool. Null is admitted by an explicit
  nullable suffix, for example `String?`; it is not an absent field.
- The decoded records/collections own their data, not writable views of
  the Document. Deep List/Dict/nullable contracts also apply to explicit
  record fields, function arguments and returns. Collections remain
  ordinarily mutable and may invalidate a prior deep check; subsequent
  typed argument, return, completed record construction/update and
  supported prepared-program value boundaries revalidate. A later
  field initializer may mutate an earlier field through an alias;
  potentially mutating calls trigger a metered final check. No inferred permanent element type. The checker rejects provably wrong
  kinds in explicitly written nested List/Dict field literals at
  record construction and update, with the offending element span.
  Mutable collection locals remain subject to runtime validation.
- Acyclic contract expansion is bounded to 32 levels and 4,096 expanded
  nodes; contract syntax text is limited to 4,096 bytes. Runtime decode
  and deep checks retain ordinary execution budgets and depth limits.
  Worker execution uses the guarded serial-only JSON replay path from
  slice 1.

## Exact number policy

Int accepts mathematically integral JSON numbers in signed 64-bit range:
`1`, `1.0`, `1e0`, and `9007199254740993.0` are valid Int values.
Fractional values, overflow and truncation are rejected. Exponents are
bounded arithmetically rather than expanded into enormous powers of ten.

Float accepts finite IEEE-754 binary64 values only when the shortest
canonical decimal round-trip represents the original mathematical
decimal. `0.1`, `1.10`, and `5e-324` are accepted; `9007199254740993`,
`0.10000000000000001`, overflow and nonzero underflow are rejected.
This is decimal round-trip preservation, not exact representation of
every decimal as a binary fraction. The immutable Document lexeme is
the input to both checks. Long equivalent decimal spellings are reduced
before conversion (for example, a long integer mantissa with a
cancelling exponent); they remain subject to input and step limits.

## Structured validation failures

TryDecode returns `invalid_shape` for invalid data, never a partial
record. Wrong argument kinds/counts, invalid static targets, limits and
cancellation remain fatal. Strict Decode reports N3043; unsupported
target/profile configuration reports N3044.

`result.Details` returns detached diagnostic data with a deterministic
list of up to 16 errors and a truncation flag. Validation traverses
object keys in source order, then missing fields in declaration order;
arrays are visited in index order. Paths are RFC 6901-style escaped
JSON Pointers and byte spans are zero-based, half-open in the original
Document; a missing field uses the zero-width location at the closing
brace. Expected/actual kinds and a stable error code accompany the
message. Pointer truncation remains explicitly marked. A malformed
Document itself still stops parsing at the first lexical/syntax error.

## JSON Schema export

`json.Schema(Target)` returns a freshly owned Dict for JSON Schema
Draft 2020-12; `json.Dumps` renders the schema. It exports closed records
with required names and `additionalProperties: false`; enum names;
typed array `items`; typed dictionary `additionalProperties`; nullable
`anyOf`; signed-64 integer bounds; and a number schema plus a comment
disclosing Float's additional local decimal round-trip check.

Two explicit profiles are supported:

- `"standard"` (default): the declared standard JSON Schema subset.
- `"closed_record"`: requires a non-nullable record root and rejects
  dynamic-key Dicts anywhere rather than weakening that compatibility
  restriction. This is an explicit conservative subset, **not** a
  promise that a particular AI provider accepts the schema.

Unsupported profiles or unsupported declarations fail explicitly.
Schema validity is not a proof of a claim, credential, fact, or
authorized action; always validate locally before use. The schema
cannot express the exact Float round-trip policy.

Typed encoding, record invariants, productive recursion, external schema
import and provider-specific schema adapters are future work.

See [ADR 0056](../adr/0056-typed-json-decode.md) and
[boundary measurements](../performance/typed-json-boundaries.md).
