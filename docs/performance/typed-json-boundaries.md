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

## Ordinary-build control

Same five-sample 150 ms settings on the ordinary build (no typed JSON
tag). Slice 1 code at `e9047ff` versus the Slice 2 implementation:

| Frozen ordinary workload | Slice 1 | Slice 2 | Bytes / allocs (both) |
| --- | ---: | ---: | ---: |
| EvalLoopCalls | 175.216 µs | 176.940 µs | 20,856 / 2,605 |
| EvalFractal128 | 1.451 ms | 1.487 ms | 70,584 / 266 |
| EvalReviewPolicyStep | 1.850 µs | 1.776 µs | 392 / 8 |

The review transition remains exactly 102 steps. Small timing variation
does not establish an ordinary-runtime speedup or regression. All eight
regular and accelerated release-size limits passed locally, unchanged.

[Slice 1 raw samples](raw/typed-json-slice2-ordinary-before-m1.txt);
[Slice 2 raw samples](raw/typed-json-slice2-ordinary-after-m1.txt).

## Correctness review and Float allocation follow-up

Apple M1, Go 1.27.4, default GOMAXPROCS=8; five 250 ms medians on the
same workloads, signed head `76b899f` versus the review fixes. Canonical
Float spellings avoid decimal normalization and long equivalent decimal
spellings are reduced before conversion.

| Typed workload | Prior time | Fixed time | Allocated bytes | Allocations | Billed steps (both) |
| --- | ---: | ---: | ---: | ---: | ---: |
| Policy transition | 5.090 µs | 5.019 µs | 2,689 → 2,689 | 35 → 35 | 318.9 |
| Single finding | 2.114 µs | 1.986 µs | 2,080 → 2,064 | 31 → 28 | 140 |
| 1,000 findings | 1.694 ms | 1.610 ms | 1,187,004 → 1,171,009 | 21,088 → 18,088 | 122,299 |

The allocation reductions are 9.7% and 14.2% for one and 1,000 findings.
These samples are not a general throughput claim. Deep record literals
now revalidate after later potentially mutating calls; that additional
validation is metered when needed, not bypassed for benchmark parity.
All three matched manual controls also retain their billed steps and
allocation counts.

[Before samples](raw/typed-json-review-before-m1.txt);
[after samples](raw/typed-json-review-after-m1.txt).
