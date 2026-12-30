# Experimental JSONPath (RFC 9535 subset)

Build locally:

```sh
go build -tags nutria_experimental_jsonpath -o nutria-jsonpath ./cmd/nutria
```

This is opt-in research, not part of the regular release.

```nutria
pkg main
import enc/json

fun Main() {
    let report = json.Loads("{\"orders\":[{\"id\":1,\"total\":50},{\"id\":2,\"total\":150}]}")
    let plan = json.CompilePath("$.orders[?@.total > 100].id")
    Println(json.Dumps(json.Query(report, plan)))
    Println(json.Dumps(json.QueryPaths(report, plan)))
}
```

Output:

```text
[2]
[{"path":"$['orders'][1]['id']","value":2}]
```

`Query` returns matching values, always a List, including `[]` for no match.
`QueryPaths` returns a List of Dicts with normalized paths and selected values.
`CompilePath` returns an opaque reusable path; it does not retain or validate
the document. Their corresponding `TryQuery`, `TryQueryPaths`, and
`TryCompilePath` variants return the usual Result. For example, dynamic
user-supplied invalid paths can be handled with `match`; valid paths with
no matches are successful. Invalid direct literal paths are reported by
`nutria check` as N3037. Limits and cancellation remain fatal even with Try APIs.

Use RFC 9535 member/index, wildcard, union, slice, and descendant selectors,
filters with existence/comparison/logical operators, and the `length`,
`count`, and `value` extensions. Regular-expression extensions `match` and
`search` are not supported yet. JSONPath is in-memory only; `TryStdinItems`
retains its existing streaming syntax and behavior.

Dictionary insertion order and duplicate matches are preserved. The outer
result List is new; selected nested Lists and Dicts are shared with the
input. Both null and false are existing nodes. Missing is not null.
Comparison uses stored numeric values without converting Int to Float
first, and may reject numeric literals outside the supported representation.
Queries do not request file, network, or process authority.

See [ADR 0041](../adr/0041-bounded-jsonpath.md) for limits, tradeoffs,
compliance test coverage, and benchmarks.
