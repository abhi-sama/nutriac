# Experimental typed JSON encoding and round-trip validation (#119, slice 3)

Source-build only with `nutria_experimental_typed_json`. Use the
same declarations that [typed decoding and schema export](experimental-typed-json-decode.md)
accept. No new general-purpose generics or runtime Type values.

```nutria
pkg main
import (enc/json, core/result, collections/list)

enum Severity { Low, High }
record Finding {
    severity: Severity,
    line: Int,
    tags: List[String]
}

fun Main() {
    let finding = Finding { severity: Severity.High, line: 415, tags: ["review"] }
    let wire = json.Encode(finding, Finding)
    Println(wire)
    let again = json.Decode(json.Parse(wire), Finding)
    Println(again.line)
    Println(json.Encode(again, Finding) == wire)

    list.Append(finding.tags, 42)
    let attempt = json.TryEncode(finding, Finding)
    Println(result.Ok(attempt))
    Println(result.Details(attempt)["errors"][0]["path"])
}
```

Output:

```text
{"severity":"High","line":415,"tags":["review"]}
415
true
false
/tags/1
```

- `json.Encode(value, Target)` returns a detached String.
  `json.TryEncode(value, Target)` returns a Result with that String or
  `invalid_shape` and up to 16 structured errors. Strict Encode rejects statically provable kind mismatches (including
  explicit nested collection literals); TryEncode leaves those failures
  recoverable. Unknown values and mutable collection contents still
  require runtime validation. Target must be a
  statically resolved closed contract, including `Int`, `Float?`,
  `Finding`, `List[Finding]` or `Dict[String, Int]`. The String
  can be transmitted or parsed to an immutable Document.
- Revalidate the **current** value graph during encoding. Collections
  are mutable; a successful earlier Decode does not prove that their
  contents remain valid. No numeric or nominal coercion; a different
  record/enum declaration is not interchangeable. Invalid UTF-8,
  nonfinite Float and non-String dictionary keys are rejected.
- Output is compact, with record fields in declaration order, enum
  variant strings, List element order and Dict insertion order. Strings
  use stable JSON escapes; finite Float numbers retain signed zero and
  exact binary64 round-trip decimal representation.
- Every emitted token and escaped byte counts against the strict
  Document limits. Step limits and cancellation remain fatal, even
  for TryEncode. No partial output is returned. The regular JSON Dumps
  API retains its historical sorted-key behavior.
- Strict Encode reports N3043. TryEncode errors have the same shape as
  TryDecode's Details, including a value path in JSON Pointer syntax.
  Since the input is a value rather than a document, `start` and
  `end` are both `-1`. Limit and target errors remain N3042 and N3044.
- Round-trip preserves structure, exact numeric types/bits, nominal
  identities, and dictionary iteration order; JSON cannot preserve
  mutable alias identity. Two references to a shared collection decode
  into independent collections. Tests include adversarial values and
  independently verify output; encoding does not reparse itself.

[Benchmark report](../performance/typed-json-encoding.md).
