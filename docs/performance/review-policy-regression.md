# Review policy regression baseline (fixture v1, #125)

The existing interpreter benchmark suite now includes a realistic, bounded
review-policy workload alongside numeric and collection workloads. This is a
permanent **measurement** and deterministic fixture correctness check, not a
new timing threshold, interpreter optimization, production review policy or
prepared-program API.

Source provenance: signed experiment commit
`90938541d7fde66a8b88841d724dd0364fe1eb4e`. The [frozen fixture](../../compiler/testdata/benchmarks/v1/review_policy/main.nutria)
contains the exact original #125 `Step` and 19 independently specified
fixture inputs and expected outcomes, plus its checked loop. SHA-256:
`02f1991546fa2376517d6bb82150c280eec2e871f1a59bd10cc6275721140901`.
Source and fixture are copied once before a sample, never dynamically loaded
from the evolving experiment. Freeze this v1 workload; intentional policy or
fixture changes require a separately named version and new baseline.

| Permanent workload | Transitions/op | Billed steps/op | Includes |
| --- | ---: | ---: | --- |
| `BenchmarkNutria/EvalReviewPolicyStep` | 1 | 102 | Warm named `Step`, prepared typed input |
| `BenchmarkNutria/EvalReviewPolicy4096` | 4,096 | 496,003 | Warm linked package, record/list construction and checked loop |
| `BenchmarkNutria/RunReviewPolicy4096` | 4,096 | 496,011 | Fresh public `RunWithOptions`, file I/O, parse, runtime link, checked loop and output |

The representative warm single is fixture 6 (zero-based): advisory partial
publish, not a synthetic arithmetic loop. Each batch cycles the original
19 exact fixtures and validates actual outcomes against independently authored
expected records and action/error values. For each 4,096 transitions, 2,372
accept and 1,724 reject (430 terminal, 216 each stale revision, incomplete
coverage, finding conflict and stale evidence; 215 each open finding and
coverage regression). Rejection does not count as verifier failure. The
expected checksum `4096` counts *all checked transitions*, and is only reached
if each exact fixture comparison succeeds. The cold output is `4096\n`.
Do not interpret this as 4,096 accepted actions. No action is executed.

The workload remains well below the 1,000,000 default step cap. The separate
10,000-case profiling experiment used an explicit higher native test budget;
do not compare its wall time or steps directly with these 4,096-case rows.
The direct Step is not full verifier execution. Neither batch measures BFS,
JSON wire transport or OS process startup; the original [cost decomposition](../../experiments/state-machine-verification/COSTS.md)
remains the source for those distinct measurements. The direct Step retains
its actual result after the timed loop and checks the exact next record and
proposed action. All 19 cases are also checked before timing; the loop's own
independent oracle is inside the timing in both batch rows. No mutable
state from one case becomes an input to another case.

## Initial measured baseline

Apple M1 (darwin/arm64), macOS 26.7.3, Go 1.27.4, CGO disabled,
GOMAXPROCS=1; five 100ms samples per workload. The interpreter source is
unchanged from `90938541d7fde66a8b88841d724dd0364fe1eb4e`; the new harness
and frozen data were in the working tree. This is the first permanent-row
baseline, not a before/after speedup claim. Medians:

| Build / execution | Step | Warm 4,096 | Fresh 4,096 |
| --- | ---: | ---: | ---: |
| Regular reference | 1.733 µs | 11.368 ms | 12.723 ms |
| Accelerated reference | 1.750 µs | 11.417 ms | 12.787 ms |
| Accelerated, explicit VM | 1.756 µs | 11.503 ms | 12.953 ms |

| Build / execution | Step B/op · alloc/op | Warm batch B/op · alloc/op | Fresh batch B/op · alloc/op |
| --- | ---: | ---: | ---: |
| Regular reference | 392 · 8 | 3,920,840 · 57,790 | 6,103,641 · 73,556 |
| Accelerated reference | 392 · 8 | 3,920,840 · 57,790 | 6,103,642 · 73,556 |
| Accelerated, explicit VM | 392 · 8 | 3,920,840 · 57,790 | 6,133,064 · 73,673 |

These are cumulative allocation counts/bytes, not peak RSS. For the regular
warm/fresh batches, elapsed time per checked transition is about 2.775/3.106µs,
including all loop and fixture costs. Exact step counts and outputs matched
all profiles. The explicit VM's Step plan was ineligible and it executed
zero bytecode functions and zero typed range/list loops in the checked batch.
The small observed differences do not establish an acceleration benefit.

Raw logs: [regular complete suite](review-policy-v1-regular.txt),
[accelerated reference and explicit VM](review-policy-v1-accelerated.txt).
The earlier numeric and other benchmark fixture/baseline files are unchanged.

## Reproduce

```sh
# All ordinary numeric/collection and policy rows (unchanged existing names):
scripts/bench.sh
# Just the three policy rows:
scripts/bench.sh -bench '^BenchmarkNutria$/^(EvalReviewPolicyStep|EvalReviewPolicy4096|RunReviewPolicy4096)$'
# Exact accelerated build, both reference and separately activated VM:
NUTRIA_BENCH_PROFILE=accelerated scripts/bench.sh \
  -bench '^(BenchmarkNutria|BenchmarkReviewPolicyVM)$/^(EvalReviewPolicyStep|EvalReviewPolicy4096|RunReviewPolicy4096)$'
```

The regular `BenchmarkNutria` rows never activate the VM. The separate
`BenchmarkReviewPolicyVM` rows do so explicitly through the existing native
runtime option and report observed warm eligibility/actual executor calls.
The pinned workload test runs both reference and VM in a VM-linked build and
checks the same expected output/mix/billed steps. `benchmarks.yml` includes
both informational reports with no mandatory timing threshold. Keep the same
profile, fixed input version and equivalent hardware/sample settings for future
before/after comparisons.
