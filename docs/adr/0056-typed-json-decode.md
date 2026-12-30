# 0056: Typed JSON boundary decoding and schema export

**Status:** Experimental prototype, issue [#119](https://github.com/nutria-lang/nutriac/issues/119).

Requires [ADR 0055](0055-strict-json-documents.md). A typed decoder consumes
the same immutable source/index, not an already rounded or mutated generic
tree. Statically resolve the target at linking from Nutria declarations.
Explicit List/Dict member contracts and nullable suffixes remain bounded
contract syntax, not general generics. Closed record graphs must be
acyclic, all fields required, no implicit coercion or omitted defaults.
Decode builds detached values and aggregates independent validation
errors up to an explicit bound; Try captures ordinary data failures only.

Use mathematical integer exactness and finite Float decimal round-trip
preservation directly on lexemes; never reconstruct lost numeric precision.
Revalidate deep contracts at field, argument, return and record-update
boundaries, and on prepared record conversions. Normal mutability is
unchanged, so do not assign permanent element-kind facts.

Export versioned standard JSON Schema from the same linked shapes. The
closed-record profile rejects dynamic dictionaries and non-record roots
without relaxing contracts. Float round-trip precision is a local-only
constraint disclosed by the schema; no external schema, provider SDK,
authority, or proof of truth is introduced. Typed encoding is addressed
separately in [ADR 0057](0057-typed-json-encode.md).

See [experimental API](../language/experimental-typed-json-decode.md)
and [benchmarks](../performance/typed-json-boundaries.md).
