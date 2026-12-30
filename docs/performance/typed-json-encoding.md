# Typed JSON encoding (experimental #119 slice 3)

Apple M1, Go 1.27.4, default GOMAXPROCS=8; five 250 ms medians.
The same already-materialized valid finding values are used in both
paths. The manual path checks the explicit typed argument contracts,
projects nominal records and enums into a generic JSON dictionary, and
calls ordinary Dumps. The typed path validates against the linked closed
contract and emits JSON directly. Each output is strictly parsed and
decoded before timing and the entire value is compared. Object byte
ordering differs deliberately: typed records use declaration order and
typed dictionaries preserve insertion order; generic Dumps sorts keys.

| Workload | Manual time | Typed time | Manual → typed bytes | Manual → typed allocations | Manual → typed billed steps |
| --- | ---: | ---: | ---: | ---: | ---: |
| Single finding | 1.678 µs | 1.148 µs | 640 → 512 | 6 → 5 | 58 → 91 |
| 1,000 findings | 1.633 ms | 0.972 ms | 908,469 → 663,537 | 4,015 → 16 | 61,011 → 99,764 |

The 1,000-finding path is approximately 1.68× faster, allocates
26.96% fewer cumulative bytes and 99.60% fewer objects in these samples.
Strict encoding additionally validates Unicode and numeric
representability, accounts for every serialized byte/token and
enforces the Document parser's output ceilings. Steps are not
intentionally matched to the manual baseline.

The exact frozen #125 policy fixture is read from its hashed source.
The 19 representative cases (38 State/Event values) independently
round-trip through the same linked nominal types. Each measured
operation rotates through those values:

| Policy value boundary | Time | Bytes | Allocations | Steps |
| --- | ---: | ---: | ---: | ---: |
| Typed encode | 1.332 µs | 762 | 4 | 100.6 |
| Encode → Parse → Decode | 2.969 µs | 1,983 | 19 | 220.1 |

These are warm value-boundary measurements, not end-to-end policy
verification or a claim about all workloads.

```sh
go test -tags nutria_experimental_typed_json ./compiler -run '^$' \
  -bench '^BenchmarkTypedJSONEncode(Review|Policy)$' -benchmem \
  -count=5 -benchtime=250ms
```

[Raw samples](raw/typed-json-encoding-m1.txt).
