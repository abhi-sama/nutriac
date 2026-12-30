# Strict JSON document parsing (experimental #119 slice 1)

Apple M1, darwin/arm64, Go 1.27.4, GOMAXPROCS=1, five-sample medians,
150 ms minimum per sample; source based on v0.58.0 main
(`b6892cb09a92f80f4120fc38f7215d562206022a`). Synthetic, deterministic
review-finding payloads and a 53,940-element numeric array, all pinned by
`BenchmarkTypedJSONDocument`. No network or process startup.
Both modes consume the same JSON text with fresh step accounting.
Generic Loads materializes Nutria values; the strict Document validates
and retains source/index, but **does not materialize typed values**.
This is parser-foundation evidence, not an end-to-end typed-decode speedup.

| Input | Loads time | Document time | Loads allocated bytes | Document allocated bytes | Loads → Document allocations | Loads → Document billed steps |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Single finding, 158 B | 1.793 µs | 1.252 µs | 1,992 | 1,344 | 50 → 14 | 10 → 71 |
| 1,000 findings, 159,001 B | 1.562 ms | 1.053 ms | 1,287,792 | 554,904 | 39,029 → 7,082 | 10,001 → 61,974 |
| 53,940 Int lexemes, 312,531 B | 2.902 ms | 1.802 ms | 1,617,432 | 1,200,472 | 53,688 → 226 | 53,941 → 116,166 |

Document estimated retained storage (source + index capacities + object
overhead): 766 B, 435,817 B and 1,185,579 B, respectively. This is a
logical retained-state estimate, not peak RSS. Existing generic Loads
metering does not charge each scan/copy in the same way; the higher
Document steps intentionally price additional strict validation and retained
index work. No attempt to force equal steps across different operations.

Initial contiguous growth allocated 2,416,592 B for the numeric document
and 1,324,560 B for the 1,000 findings. A paged index avoids full-array
recopy; the final implementation allocates 1,200,472 B and 554,904 B
respectively. The page count is bounded; tiny/sparse inputs do not reserve
from length alone. Keep this experimental until the complete decode
pipeline can be compared against handwritten validation.

Reproduce from the repository root:

```sh
GOMAXPROCS=1 go test -tags nutria_experimental_typed_json ./compiler \
  -run '^$' -bench '^BenchmarkTypedJSONDocument$' -benchtime=150ms -count=5
```

[Raw output](raw/strict-json-documents-m1.txt).

## Default-build regression control

Same machine and five-sample settings; both runs use the ordinary build
with no typed JSON tag. Exact main checkout versus this branch (not
a comparison of different fixtures):

| Frozen workload | Main | Branch | Allocated bytes / allocations (both) |
| --- | ---: | ---: | ---: |
| EvalLoopCalls | 170.725 µs | 171.084 µs | 20,856 / 2,605 |
| EvalFractal128 | 1.469 ms | 1.429 ms | 70,584 / 266 |
| EvalReviewPolicyStep | 1.728 µs | 1.743 µs | 392 / 8 |

Review-policy steps remain exactly 102; timing variations are small and
do not establish a speedup or regression in the regular build.
[Main raw samples](raw/strict-json-regular-main-m1.txt);
[branch raw samples](raw/strict-json-regular-branch-m1.txt).

## Reviewer follow-up: unescaped object keys

Apple M1, Go 1.27.4, GOMAXPROCS=1, five matched 120 ms samples on PR #184
head `8e80b97` versus the branch with the reviewer follow-up corrections.
The ordinary unescaped key uses a source substring; only escaped keys
require an addressable JSON decode temporary. Avoiding the escaping
temporary for plain keys removes one allocation per such key.

| Document workload | Before → after allocations | Before → after allocated bytes | Billed steps (both) | Retained bytes (both) |
| --- | ---: | ---: | ---: | ---: |
| Single finding | 14 → 7 | 1,344 → 1,232 | 71 | 766 |
| 1,000 findings | 7,082 → 82 | 554,904 → 442,904 | 61,974 | 435,817 |
| 53,940 integers | 226 → 226 | 1,200,472 → 1,200,472 | 116,166 | 1,185,579 |

The 1,000-finding workload uses 98.8% fewer allocations and 20.2% fewer
allocated bytes, exactly matching the independent Linux AMD64 reviewer's
reported allocation counts. Median times were 1.225 → 1.215 µs,
1.037 → 1.006 ms, and 1.812 → 1.855 ms; no reliable latency claim is made
for these small changes. Grammar, duplicate keys (including equivalent
escaped names), source ownership and exact diagnostic spans remain tested.

[Before raw samples](raw/strict-json-key-baseline-m1.txt);
[after raw samples](raw/strict-json-key-optimized-m1.txt).
