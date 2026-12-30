# Typed JSON boundary decoding (experimental #119 slice 2)

Apple M1, Go 1.27.4, GOMAXPROCS=1; five 150 ms medians. Both paths begin
with the same compatible wire JSON, run validation and produce the same
typed record(s). The typed path parses the immutable Document then
decodes it. The manual path uses existing generic Loads followed by
handwritten Nutria record construction, recognized enum mapping, explicit
shape counts, and field contracts. Manual validation cannot recover
precision/provenance already lost in generic decoding; this comparison
is restricted to valid, representable compatible wire values and includes
no disputed numeric coercion. Invalid inputs and exact lexemes have
separate adversarial tests.

| Workload | Manual time | Typed time | Manual → typed bytes allocated | Manual → typed allocations | Manual → typed billed steps |
| --- | ---: | ---: | ---: | ---: | ---: |
| #125 policy transition incl. wire boundary | 9.572 µs | 5.697 µs | 5,451 → 2,689 | 103 → 35 | 208.1 → 318.9 |
| Single typed finding | 3.240 µs | 2.381 µs | 2,536 → 2,080 | 57 → 31 | 84 → 140 |
| 1,000 typed findings | 3.016 ms | 1.968 ms | 1,818,512 → 1,187,001 | 44,044 → 21,088 | 87,011 → 122,299 |

The policy workload uses a disposable copy of the exact hashed #125
fixture with an additive wire adapter. Both paths match all 19
independent expected transition outcomes and the exact next-state and
action data; the frozen original benchmark is unchanged. The policy
benchmark rotates through those 19 cases per measured operation and
includes the transition itself.

The finding workload uses an explicitly defined synthetic record with
enum, exact Int, optional Float, homogeneous List and String-keyed Dict.
The 1,000-item result materializes and revalidates the same typed
collection at the return boundary in both modes. Counts of billed steps
are not expected to be equal between different parsing/validation work;
they deliberately charge strict scans, retained source/index ownership,
and recursive checks. Timings are local estimates, not a graduation
claim or a comparison to plain generic parsing alone. The extra boundary
safety includes bounded structured errors and precise numeric lexemes.

```sh
GOMAXPROCS=1 go test -tags nutria_experimental_typed_json ./compiler \
  -run '^$' -bench '^(BenchmarkTypedJSONPolicyWire|BenchmarkTypedJSONReviewBoundary)$' \
  -benchtime=150ms -count=5
```

[Raw measurements](raw/typed-json-boundaries-m1.txt).
