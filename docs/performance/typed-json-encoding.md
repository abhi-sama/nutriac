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

## Review follow-up: compact numbers and unescaped strings

Apple M1, Go 1.27.4, five 200 ms medians, exact same data and budgets
before (`de22ac4`) and after. Both experimental typed JSON and numeric
storage tags enabled. Lists have 53,940 values, compact Int values
starting at 1,000 and Float values `i + 0.5`. String cases use 108,000
unescaped bytes and 96,000 escaped bytes.

| Workload | Before | After | Allocations (before → after) | Billed steps (both) |
| --- | ---: | ---: | ---: | ---: |
| Compact Int | 1.728 ms | 1.310 ms | 53,955 → 15 | 214,253 |
| Compact Float | 3.510 ms | 2.784 ms | 53,955 → 15 | 220,863 |
| Unescaped string | 654.585 µs | 359.098 µs | 3 → 3 | 20,256 |
| Escaped string | 646.422 µs | 646.175 µs | 3 → 3 | 24,606 |

Direct compact reads remove 53,940 boxes (99.97% fewer allocations),
roughly 432 KB cumulative bytes for each numeric case. The unescaped
string path skips the second scan only after the exact-size pass proves
no escape is needed. Escaped strings retain their validated path.
Tests compare compact and boxed outputs, diagnostics and every step
budget cutoff on representative cases, including nonfinite Floats and
mismatched kind fallbacks.

```sh
go test -tags 'nutria_experimental_typed_json nutria_experimental_numeric_storage' \
  ./compiler -run '^$' -bench '^BenchmarkTypedJSONEncodeQuickwins$' \
  -benchmem -count=5 -benchtime=200ms
```

[Before samples](raw/typed-json-encoding-review-before-m1.txt);
[after samples](raw/typed-json-encoding-review-after-m1.txt).

The original boxed-path benchmark was repeated without numeric storage
(five 250 ms samples); single finding 1.148 → 0.937 µs, 1,000 findings
0.972 → 0.757 ms, policy encode 1.332 → 1.069 µs. Allocation counts
and billed steps remain identical; the 1,000-finding manual control
is stable (1.633 → 1.635 ms). [Raw follow-up](raw/typed-json-encoding-boxed-after-m1.txt).
