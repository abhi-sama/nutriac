# #163: bounded regex spans feasibility

Status: **test-only research; no native exports or default runtime changes.**
Reference: [#163](https://github.com/nutria-lang/nutriac/issues/163).
Base: 8583ec7. Apple M1, Go 1.27.4, GOMAXPROCS=1, CGO disabled,
five samples per row, 160 ms target. The pristine #166 workload and #168
ByteLen archive remain pinned; overlays are generated only inside disposable
test fixtures. No original Reed source or data is included.

## Original cohort (#177)

The original measurements below predate the input-proof hardening and
replacer reuse. See the separate follow-up cohort at the end.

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
For dense lines, remaining-byte precharges can sum to quadratic billed
work when matches advance by only a few bytes. This is a conservative
bound, not a claim that the engine actually performs quadratic work.
Retain it as a design constraint; do not reduce accounting based on
observed wall time.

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

## Follow-up: input proof and existing API reuse

Base: 7bb7628 (merged #177), Apple M1, Go 1.27.4, GOMAXPROCS=1,
CGO disabled, five samples per row, 160 ms target. This is a new cohort;
do not compare timings against the original cohort as though interleaved.

The inputs to the test-only scan and byte-slice helpers now share a
1 MiB ceiling and strict UTF-8 validity. Raw Strings are validated and
charged on each call. A test-only `regex.PrepareText` validates once,
precharges and detaches the bounded immutable string; its proof can
be reused for each capture slice and search. No production export or
descriptor is introduced. Valid UTF-8 replacement characters are
accepted; malformed byte sequences are rejected even when a selected
slice would itself be valid. The underlying conservative search charge
remains unchanged. Preparation adds bounded validation/copy steps;
proven inputs do not repeat whole-input UTF-8 traversal.

Reuse constructs the existing immutable `text.NewReplacer` once per
markup invocation, alongside the hoisted regex. It preserves the
shared `escape(s)` function for other generator files and passes a
replacer explicitly to inline and fenced-block rendering. No regex
experiment is needed for Reuse. ReuseCompact and ReuseCursor combine
that control with the corresponding hardened candidates; all use the
same frozen source/input/output oracles via temporary overlays.
Existing-API parity is also tested without installing experimental
native functions.

Five-sample medians ([raw evidence](raw/regex-reuse-validation-m1.txt)):

| Posts | Variant | Time ms | B/op | allocs/op | Billed steps |
| ---: | --- | ---: | ---: | ---: | ---: |
| 7 | Suffix | 7.192 | 6,340,137 | 73,367 | 209,170 |
| 7 | Hoisted | 6.275 | 5,060,361 | 63,191 | 205,428 |
| 7 | Reuse | 5.512 | 3,345,360 | 50,037 | 189,241 |
| 7 | ReuseCompact | 5.041 | 2,603,470 | 45,514 | 228,427 |
| 7 | ReuseCursor | 5.295 | 2,819,059 | 46,631 | 188,310 |
| 25 | Suffix | 20.058 | 18,738,054 | 193,125 | 541,249 |
| 25 | Hoisted | 16.204 | 14,221,850 | 157,242 | 528,075 |
| 25 | Reuse | 13.420 | 8,075,102 | 109,523 | 470,326 |
| 25 | ReuseCompact | 11.285 | 5,386,173 | 92,687 | 610,060 |
| 25 | ReuseCursor | 12.185 | 6,153,724 | 96,525 | 466,749 |
| 200 | Suffix | 127.219 | 139,187,532 | 1,357,750 | 3,773,092 |
| 200 | Hoisted | 103.696 | 103,245,088 | 1,071,959 | 3,668,218 |
| 200 | Reuse | 80.768 | 54,035,820 | 688,231 | 3,206,394 |
| 200 | ReuseCompact | 67.245 | 32,396,818 | 551,689 | 4,323,678 |
| 200 | ReuseCursor | 81.816 | 38,383,141 | 581,953 | 3,177,092 |

At 200 posts, Reuse versus Hoisted reduces cumulative allocations
from 103.25 MB to 54.04 MB (47.7%), allocated objects by 35.8%,
billed steps by 12.6%, and median elapsed time by 22.1%. This reproduces
the independent reviewer's allocation result. At 50 posts it succeeds
on the implicit default one-million-step budget at 860,698 billed
steps, versus 976,172 for Hoisted and 1,002,446 for Suffix; exact
budget and one-less checks passed. Native and archive fixtures are
unchanged. No peak-memory claim is made.

The hardened cursor saves further allocated bytes (29.0% versus
Reuse at 200 posts) and 0.9% billed steps, but is slightly slower in
this cohort (81.82 versus 80.77 ms). Compact is faster but bills
34.8% more steps than Reuse. Timings varied substantially on some
single-line rows; use the stable allocation and step counts as
stronger evidence rather than inferring a small latency improvement.

| Equal-byte line | Variant | Time µs | B/op | allocs/op | Billed steps |
| --- | --- | ---: | ---: | ---: | ---: |
| Dense | Reuse | 355.70 | 299,407 | 3,216 | 22,628 |
| Dense | ReuseCompact | 260.10 | 96,316 | 2,022 | 29,414 |
| Dense | ReuseCursor | 245.54 | 149,183 | 2,370 | 20,731 |
| Sparse | Reuse | 47.40 | 35,817 | 304 | 1,384 |
| Sparse | ReuseCompact | 42.70 | 36,065 | 320 | 2,574 |
| Sparse | ReuseCursor | 39.62 | 36,233 | 320 | 1,400 |
| NoMatch | Reuse | 43.51 | 30,473 | 251 | 798 |
| NoMatch | ReuseCompact | 38.81 | 33,593 | 281 | 905 |
| NoMatch | ReuseCursor | 36.51 | 33,921 | 284 | 890 |

Reuse is the preferred immediate improvement for Reed. The additional
compact/cursor tradeoffs are still workload-dependent; sparse/no-match
inputs retain extra allocation and billing overhead. Keep #163 open;
do not graduate a public scan API or rewrite the frozen fixture. A
future design should establish input validity at a clear boundary
without requiring unnecessary copies or repeated validation.

### Follow-up reproduction

From the repository root:

```sh
CGO_ENABLED=0 go test -tags nutria_experimental_regex_spans ./compiler \
  -run '^TestRegex(ScanOriginalInput|ScanLimitsAndPlans|ScanInputValidation|CursorSafety|ScanSiteParity|ScanReuseExistingAPI)$' -count=1
GOMAXPROCS=1 CGO_ENABLED=0 go test -tags nutria_experimental_regex_spans ./compiler \
  -run '^$' \
  -bench '^BenchmarkRegexScan(Site|LineDensity)$/(7|25|200|Dense|Sparse|NoMatch)/(Suffix|Hoisted|Reuse|ReuseCursor|ReuseCompact)$' \
  -benchtime=160ms -count=5 -cpu=1
```

Conformance CI now explicitly builds the experiment tag and runs the
focused input-validation, offset, pinned site, and existing-API parity
tests, including a race-checked portable subset. Locally, the full
ordinary test suite, tagged focused tests on Go 1.21.13 and Go 1.27.4,
race, tagged vet, JavaScript/WASM and Wasmtime WASI preview1 portable
tests passed. The original v1 benchmark remains untouched.

### Remove the inline escaping wrapper

A separate five-sample matched cohort on Apple M1 (Go 1.27.4,
GOMAXPROCS=1, CGO disabled, 160 ms target) compares the original Reuse
overlay to ReuseDirect. The latter calls `text.Replace(replacer, value)`
directly, eliminating the extra Nutria `escapeWith` function frame.
Both keep the existing shared `escape(s)` for other generator files
and the same hoisted regex/replacer. No new regex API is used.
[Raw evidence](raw/regex-direct-replacement-m1.txt).

| Posts | Variant | Time ms | B/op | allocs/op | Billed steps |
| ---: | --- | ---: | ---: | ---: | ---: |
| 7 | Reuse | 6.201 | 3,345,366 | 50,037 | 189,241 |
| 7 | ReuseDirect | 5.686 | 3,344,404 | 50,019 | 186,396 |
| 25 | Reuse | 15.077 | 8,081,746 | 109,524 | 470,326 |
| 25 | ReuseDirect | 15.381 | 8,074,441 | 109,505 | 460,191 |
| 200 | Reuse | 90.175 | 54,035,808 | 688,234 | 3,206,394 |
| 200 | ReuseDirect | 86.374 | 54,016,252 | 688,213 | 3,125,384 |

At 200 posts direct replacement removes 81,010 steps (2.53% fewer),
with effectively unchanged allocations. At 50 posts it removes 20,260
steps (860,698 to 840,438), preserving the hard default-budget expectation.
Dense, sparse, and no-match lines save 605, 15, and 5 steps respectively,
with identical allocations. Timings were noisy on this machine (notably
the 25- and 200-post rows); no consistent elapsed-time gain is claimed.
Prefer direct calls for the measurable step reduction and simpler call
path, not as a new production language feature. All pinned archives
and book outputs, exact-budget and one-less checks, and ordinary API
runs without experimental native registration passed.

```sh
GOMAXPROCS=1 CGO_ENABLED=0 go test -tags nutria_experimental_regex_spans ./compiler \
  -run '^$' \
  -bench '^BenchmarkRegexScan(Site|LineDensity)$/(7|25|200|Dense|Sparse|NoMatch)/(Reuse|ReuseDirect)$' \
  -benchtime=160ms -count=5 -cpu=1
```
