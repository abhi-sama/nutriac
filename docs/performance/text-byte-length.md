# Explicit UTF-8 byte length (#161)

`text.ByteLen(s: String) Int` reads the stored byte length in constant time,
without encoding or scanning. `Len(s)`, indexing and iteration still count
Unicode scalars. The new API uses existing bounded `io/text` argument
validation (wrong arity/kind and >1 MiB input fail, no recoverable Result;
generic diagnostic as for Words/Lower). The checker marks provably bad
arguments; runtime checks remain authoritative for dynamic calls. The native
descriptor is pure, fallible, capability-free and available to the native and
WASM builds. No new language syntax or limits. The normal call/expression
meter is charged; a direct benchmark call to the qualified API costs five
steps regardless of input size (the unqualified scalar Len call costs four).

## Permanent static-site workload

On Apple M1, macOS, Go 1.27.4, GOMAXPROCS=1 and CGO disabled: five
alternating paired samples per profile, 150 ms sample target. Both
variants ran on the same candidate interpreter; the base is the unchanged
frozen #166 generator. Only the alternate archive source removes the regex
and two ASCII replacers used to count UTF-8 widths and instead calls ByteLen.
Both variants use the same materialized manifests, posts, grants, fixed
budgets and verified output digests. No original Reed files were published.

| Posts | Regular baseline → variant ms | Reduction | Accelerated baseline → variant ms | Reduction | Steps before → after | Regular allocs before → after |
|---:|---:|---:|---:|---:|---:|---:|
| 7 | 8.10 → 7.22 | 10.9% | 8.35 → 7.62 | 8.7% | 219,057 → 209,170 | 74,665 → 72,539 |
| 25 | 21.50 → 19.26 | 10.4% | 23.30 → 21.85 | 6.2% | 566,478 → 541,249 | 196,456 → 192,296 |
| 50 | 39.12 → 34.50 | 11.8% | 39.95 → 38.06 | 4.7% | 1,048,965 → 1,002,446 | 365,622 → 358,638 |
| 100 | 69.98 → 63.32 | 9.5% | 71.25 → 68.74 | 3.5% | 2,014,742 → 1,925,624 | 703,981 → 691,347 |
| 200 | 132.20 → 120.78 | 8.6% | 144.29 → 125.59 | 13.0% | 3,947,386 → 3,773,092 | 1,380,857 → 1,356,921 |

The step reduction is about 4.4%; 50 posts still exceed the default budget
by 2,446 steps. No limit change is proposed. All five output digests,
archive structure and the exact passing budget were verified in both
profiles. At 200 posts, the regular profile cumulatively allocates
140,272,676 → 139,147,688 bytes. These are not peak RSS measurements.
The tar7, tar25, tar50, tar100 and tar200 outputs retain 74,240, 131,584,
210,944, 371,712 and 691,712 bytes, respectively.

The independent tar reader verifies the 511/512/513-byte UTF-8 boundary
cases (all have 510 scalar values), exact size and payload, and a readable
next sentinel entry. NUL, combining marks, supplementary scalars, U+FFFD,
invalid kinds, alias calls, exact input limit, constant cost, cancellation
and capability-free effect classification are checked independently.

## Microbenchmark and controls

Three samples, 150 ms target, evaluator-call time (not bare Go len).
For 1 MiB Unicode text, regular scalar Len 699,469 ns/op versus ByteLen
159.5 ns/op, and accelerated 719,847 versus 171.5 ns/op. These operations
return different units, not interchangeable results. Small ASCII:
141.1 vs 152.9 ns/op regular; this is a semantic primitive, not a
replacement for normal scalar length.

Five paired end-to-end controls compare the #167 runtime (same production
source as main a2243607) against this candidate. Regular median time
changes on EvalLoopCalls, EvalWordCount1001, RunSalesReport,
EvalReviewPolicyStep and RunReviewPolicy4096 are −1.05%, −2.02%, −3.27%,
−1.85% and −4.01%; accelerated +0.34%, +0.41%, +2.82%, −1.50% and −5.74%.
Allocation counts unchanged in every control; no broad speed claim from
these short samples.

[Archive and control samples (CSV)](text-byte-length-samples.csv).
`BenchmarkStaticSiteByteLen` is additive; the v1 baseline is not rewritten.
The CI timing remains informational. Reproduce:

```sh
scripts/bench.sh -bench '^(BenchmarkStaticSite|BenchmarkStaticSiteByteLen)$' -benchtime=150ms -count=5
NUTRIA_BENCH_PROFILE=accelerated scripts/bench.sh -bench '^(BenchmarkStaticSite|BenchmarkStaticSiteByteLen)$' -benchtime=150ms -count=5
CGO_ENABLED=0 go test ./compiler -run '^Test(TextByteLen|StaticSiteByteLen|PinnedStaticSite)' -count=1 -v
```
