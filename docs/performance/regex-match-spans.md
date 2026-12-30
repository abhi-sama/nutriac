# #163: bounded regex spans feasibility

Status: **test-only research; no native exports or default runtime changes.**
Reference: [#163](https://github.com/nutria-lang/nutriac/issues/163).
Base: 8583ec7. Apple M1, Go 1.27.4, GOMAXPROCS=1, CGO disabled,
five samples per row, 160 ms target. The pristine #166 workload and #168
ByteLen archive remain pinned; overlays are generated only inside disposable
test fixtures. No original Reed source or data is included.

## Alternatives

| Variant | Approach |
| --- | --- |
| Suffix | Existing anchored prefix/match/suffix captures, compile per line. |
| Hoisted | Exact same regex and suffix loop, compile once per markup call. |
| Spans | Bounded whole-input FindAll, copied match text, gaps, and named captures with byte spans; worst-case upfront charge. |
| Narrow | Spans with conservative ASCII first-rune preflight on nonnullable patterns. |
| Compact | Same bounded batch traversal, tuples of byte offsets only, and bounded byte slicing on demand. |
| Cursor | One nonempty context-independent match at a validated offset; caller advances, consumes only the needed spans, and slices the original input. |

Go's FindAll operation can rescan remaining input for each match; it
also suppresses an adjacent empty match without consuming a returned
slot. The general batch charge therefore bounds up to two searches
per accepted result plus the final miss, capped by byte progress.
The hard result cap is 256, callers supply a smaller requested cap,
and a one-extra probe proves overflow instead of silently truncating.
Whole matches, captured groups, gaps and tail are detached; aggregate
copied text cannot exceed 1 MiB. Compact spans retain no input text.

The narrower batch plan proves an overapproximation of possible ASCII
first-consuming runes by traversing the epsilon closure of the compiled
program. Unknown/Unicode/nullable cases fall back. The initial scan and
conservative possible search positions are charged before the engine call.
The cursor deliberately **rejects** nullable patterns and any
context-dependent zero-width assertion (including anchors and word
boundaries). This is not a general start-offset API. Suffix matching
for that proved subset is equivalent to an original-input search starting
at the supplied UTF-8 byte boundary. The result is null on miss or
a list of byte-offset pairs, pair zero being the entire match. Missing
captures use (-1,-1); matched empty captures have equal nonnegative
endpoints. A caller may use a validated, detached ByteSlice of the
original string. Each search advances for nonempty matches and is charged
before running the engine; the guest budget bounds repeated searches.

## End-to-end pinned tar workload

Each row includes the complete generator, not just regex. Five-sample
medians from the [matched cursor cohort](raw/regex-spans-cursor-m1.txt).
B/op is cumulative allocated bytes, not retained or peak RSS.
Every successful candidate produces the original frozen archive hash.
The 200-post archive has 691,712 bytes; the 7-post archive has 74,240 bytes.

| Posts | Variant | Time ms | B/op | allocs/op | Billed steps |
| ---: | --- | ---: | ---: | ---: | ---: |
| 7 | Suffix | 7.117 | 6,339,224 | 73,361 | 209,170 |
| 7 | Hoisted | 6.232 | 5,059,448 | 63,185 | 205,428 |
| 7 | Compact | 5.714 | 4,309,417 | 58,516 | 243,574 |
| 7 | Cursor | 5.848 | 4,523,157 | 59,634 | 203,457 |
| 25 | Suffix | 19.312 | 18,737,146 | 193,119 | 541,249 |
| 25 | Hoisted | 15.897 | 14,217,829 | 157,236 | 528,075 |
| 25 | Compact | 13.966 | 11,515,256 | 139,966 | 664,177 |
| 25 | Cursor | 14.906 | 12,262,383 | 143,802 | 520,866 |
| 200 | Suffix | 121.070 | 139,186,696 | 1,357,745 | 3,773,092 |
| 200 | Hoisted | 100.332 | 103,244,152 | 1,071,953 | 3,668,218 |
| 200 | Compact | 88.071 | 81,486,020 | 932,180 | 4,756,670 |
| 200 | Cursor | 92.322 | 87,443,728 | 962,443 | 3,610,084 |

Cursor is 23.7% faster with 37.2% fewer allocated bytes than Suffix at
200 posts; hoisting alone is 17.1% faster, so only the remaining 8.0%
time improvement and 15.3% byte reduction versus Hoisted can be credited
to Cursor. Compact is faster still but bills 26.1% more steps than Suffix.
The general Spans batch hits the hard ten-million-step limit at 200
posts, and the Narrow candidate reaches 4,827,041 billed steps.
See the [separate batch cohort](raw/regex-spans-batch-m1.txt). Do not
compare its timings across cohorts as if interleaved.

## Matched equal-byte inline-markup cases

428 UTF-8 input bytes per case; independent expected HTML; dense has 60
matches, sparse one, and no-match zero. Each is a single-line markup call,
so compile hoisting alone offers no advantage. This includes compile cost.

| Case | Variant | Time µs | B/op | allocs/op | Billed steps |
| --- | --- | ---: | ---: | ---: | ---: |
| Dense | Suffix | 506.0 | 668,420 | 6,096 | 26,103 |
| Dense | Compact | 331.3 | 465,455 | 4,900 | 32,829 |
| Dense | Cursor | 375.8 | 517,379 | 5,248 | 24,146 |
| Sparse | Suffix | 46.19 | 41,962 | 352 | 1,437 |
| Sparse | Compact | 40.21 | 41,746 | 366 | 2,567 |
| Sparse | Cursor | 40.52 | 41,914 | 366 | 1,393 |
| No match | Suffix | 35.94 | 30,473 | 251 | 793 |
| No match | Compact | 34.18 | 33,129 | 279 | 840 |
| No match | Cursor | 34.27 | 33,457 | 282 | 825 |

The single-line sparse/no-match extra allocation count is a real
tradeoff, partly due to the test-only extra scan-plan compilation.
No default activation is justified by these measurements alone.

A separate local-only check against the user-provided Reed checkout rendered
nine actual Reed Markdown documents with the original, hoisted, and
cursor renderers in disposable copies: all 6,066 HTML bytes identical;
28,569 / 25,653 / 26,365 billed steps respectively. Cursor is 2.8%
more steps than Hoisted on this sparse real corpus. No original user
files were copied into the repository; no wall-time or peak RSS claim is
made from that local check.

## Reproduce

```sh
go test -tags nutria_experimental_regex_spans ./compiler \
  -run '^TestRegex(ScanOriginalInput|ScanLimitsAndPlans|CursorSafety|ScanSiteParity)$' -v
GOMAXPROCS=1 CGO_ENABLED=0 go test -tags nutria_experimental_regex_spans ./compiler \
  -run '^$' \
  -bench '^BenchmarkRegexScan(Site|LineDensity)$/(7|25|200|Dense|Sparse|NoMatch)/(Suffix|Hoisted|Compact|Cursor)$' \
  -benchtime=160ms -count=5 -cpu=1
```

The source includes manual expected Unicode offsets, original-string line
and word-boundary witnesses, zero-width and optional capture cases, Go
FindAll oracle comparisons, cap/one-more failure, input/capture byte
limits, exact/one-less steps, UTF-8 byte-boundary rejection, and cursor
cancellation. Native tests, race and vet passed; pure portable tests
also ran in JavaScript/WASM and Node's WASI preview1. APIs are installed
in serial test scopes only; normal release binaries and docs are unchanged.
Peak RSS and accelerated-profile benchmarking remain follow-up work,
as do public descriptors, checker and effect integration and size gates.

## Recommendation

Hoist compilation in Reed regardless of any language API. Reject the
copied and compact batch designs as defaults because of step-budget
regressions. Retain Cursor as an experimental feasibility result: it
has no batch materialization, improves dense workloads and meters each
search separately. Before exposing it as a native API, decide whether
a deliberately restricted cursor is acceptable; reuse compile-time
analysis rather than compiling a second plan, and remeasure sparse
workloads against the hoisted control. Do not change FindFirst.
