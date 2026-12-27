# ADR 0038: Investigate homogeneous numeric backing for existing mutable Lists

**Status:** Experimental local prototype. No default activation; ordinary
List semantics and existing release profiles remain unchanged. ADR 0037
covers the independent conditional callback experiment.

**Source:** Baseline [f0260d2](https://github.com/nutria-lang/nutriac/commit/f0260d2a4197b0e08f45b319a47759a5b7f941da);
related [#91](https://github.com/nutria-lang/nutriac/issues/91) and
[#94](https://github.com/nutria-lang/nutriac/issues/94).

## Context

Existing Lists are mutable aliased objects backed by `[]any`. Typed numeric
kernels produce boxed values, and numeric JSON decoding retains boxed
elements. Memory traffic dominates some real data workloads. A representation
change is not just a kernel optimization: roughly 75 List-specific direct
backing accesses span the evaluator, JSON, native modules, REPL, embedding,
and typed/parallel execution. A partial storage substitution would make
these paths disagree about contents and length.

## Proposed decision and integration order

Keep one language-level mutable List type; introduce no new syntax or
observable type. First introduce an internal logical storage abstraction
with unchanged boxed representation and verify accessor performance and
all semantic boundaries. Then experiment with compact homogeneous finite
Int or Float backing (raw 64-bit values plus a kind), starting with typed
numeric Map outputs. Treat flat numeric JSON arrays as a subsequent producer
experiment, not a reason to redesign the entire JSON parser.

- Preserve the List object's identity and all aliases. Mutations with an
  incompatible kind demote the same object to boxed storage exactly once
  after existing validation and budget checks. No Int/Float coercion,
  unsafe interface construction, loss of signed zero or fabricated values.
- Logical length/index/iteration must access current values; mutations keep
  existing replacement/sorting/resizing/iteration rules. Slice/Reverse
  copies remain independent, equality/membership, nested lists, formatting,
  JSON, REPL and host conversions remain identical.
- Direct typed reads and raw outputs must remain speculative and read-only
  until successful completion, with same ordered output, first diagnostic,
  exact steps, cancellation and guarded replay. Logical resource and
  collection limits remain independent of physical backing.
- Benchmark the accessor-only slice and the subsequent compact producer
  separately against unchanged main. No default activation until all
  supported profiles, race/alias/mixed-kind tests, real workloads and
  fixed release-size bounds pass.

## Feasibility evidence (not an integrated List implementation)

Apple M1, Go 1.27.4. Exact 53,940-value [Kaggle Diamonds](https://www.kaggle.com/datasets/shivam2503/diamonds)
price projection (260,425 B JSON, SHA256
`b52c9c8b3d68b12665c08401990b4c2445ca2edd548a180c7eca0e089294f8b3`).
Three 150-ms samples, median allocation measurements. Every decoded input
value and 53,941 decoder steps matched. The probe uses the same Go
`json.Decoder.Token` mechanism and a reduced flat-numeric-only control flow;
the full parser and List consumers are not yet integrated.

| Workload | B/op current → probe | Allocations current → probe |
| --- | ---: | ---: |
| Actual Int JSON decoder | 6,078,990 → 3,037,995 | 161,858 → 107,918 |
| Square output backing, existing boxed typed chunk versus specialized checked one-op raw kernel | 1,299,904 → 434,241 | 53,942 → 2 |
| Separate bounded per-operation scalar box cache | 1,299,900 → 961,594 | 53,942 → 11,654 |

Estimated retained representation payload on the decoded prices:
950,272 B boxed interface-slice capacity plus 431,520 B scalar boxes
(1,381,792 B), versus 442,368 B raw compact backing capacity, about
68% smaller. This excludes headers, allocator overhead and GC effects,
and is not peak RSS. JSON B/op measures cumulative allocations. Kernel
probe is not a complete Map/ParallelMap or a representation-only timing
comparison. Wall-clock samples on this dataset were inconsistent under
machine activity: no production throughput claim. Aliasing, incompatible
type demotion, signed zero, checked overflow rejection and exact value/step
tests passed in the isolated probe only. Binary-size integration cost
remains unknown; the current release does not change.

## Integrated experiment (December 26, 2026)

Branch based on main e295a7b. The accessor-only commit separates logical
access and mutation from the private physical representation. The independent
`nutria_experimental_numeric_storage` tag admits homogeneous finite Int/Float
typed Map results at 64+ elements, raw input to typed transforms and typed loop
IR, independent compact Filter/Slice/Reverse results, and flat all-Int JSON
arrays in script runs. Float/mixed JSON decoding, arbitrary list construction,
REPL and host adapter producers retain boxed storage. Generic consumers may box
temporary scalar views; mutations through aliases demote incompatible values
without changing object identity. JSON output writes raw numbers with the same
logical validation checkpoints. Do not change execution limits based on storage
bytes. The tag is not included in either distribution.

Apple M1, Go 1.27.4, five alternating 100-ms samples, 53,940 actual Diamonds
prices with the projection hash above. Baseline is the same logical-accessor
implementation with the tag off. Inputs, ordered output, errors and logical
steps are compared; the pipeline uses an explicit 5,000,000-step allowance
because it bills 1,705,190 steps for decode, tiered discount, tax, filter and
encode. Single Map inputs start boxed so the producer benefit is isolated.

| Operation | Tag off → on | Cumulative B/op off → on | allocs/op off → on |
| --- | ---: | ---: | ---: |
| Decode all Ints | 2.295 → 1.773 ms | 1,300,214 → 434,402 | 53,943 → 3 |
| Tiered Map | 2.000 → 1.263 ms | 1,307,064 → 441,488 | 53,974 → 38 |
| Tax Map | 1.603 → 1.015 ms | 1,302,152 → 436,576 | 53,962 → 26 |
| Serial pipeline | 6.753 → 4.897 ms | 5,975,715 → 2,944,893 | 161,902 → 95 |
| Four-worker pipeline | 4.878 → 3.377 ms | 5,977,998 → 2,947,110 | 161,938 → 131 |
| Encode prices | 0.835 → 0.598 ms | 917,504 → 917,511 | 2 → 2 |

Filter on boxed inputs remains within a few percent and the allocation count
is unchanged. The regular tag-off typed transforms retain identical allocation
counts compared with the accessor-only commit. However, three 50-ms ordinary
boxed-control samples found potential tag-on regressions: 100k-item REPL
mutation 345.6 → 384.0 µs, Set.FromList with 25k unique values
2.288 → 2.438 ms. These warrant follow-up profiling; do not graduate this
experiment based solely on the numeric workload. Measurements are cumulative
allocation traffic, not peak RSS. Raw values occupy eight bytes per element
with no per-element box, but actual retained-heap measurements are pending.
Cross-platform throughput and full portable execution parity also remain
graduation gates. Native full suites passed in the regular, numeric-only,
typed-loop-only plus numeric, and combined experimental profiles; focused
combined race tests passed. The eight frozen release size gates for existing
profiles pass (regular macOS arm64 3,436,024 gzip bytes against 3,445,869;
accelerated 3,473,440 against 3,493,951). The experimental tag adds about
8 KiB at gzip -9 to the regular arm64 binary; this is not a graduation gate
measurement.

Eleven randomized fresh CLI runs (identical stdout), main / accessor-based
regular / compact: Hello World 5.230 / 5.290 / 5.308 ms; existing Diamonds
Map fixture 8.678 / 8.772 / 8.222 ms; ParallelMap 8.753 / 8.780 / 8.238 ms;
Filter 8.730 / 8.766 / 8.200 ms. These short scripts include startup and use
the default step budget; don't extrapolate the bulk kernel improvements to
overall application latency. The tag-on ordinary-control slowdown remains a
reason to keep this local and experimental.

## Follow-up: retained-state traversal and rejected demotion optimization

An incompatible append on a full compact list boxes the complete buffer,
then allocates and copies a larger boxed buffer. We measured a prototype
reserving `max(raw capacity, length + 1)` in the initial demotion instead.
**Rejected:** it changes Go's boxed append capacity growth, which is charged
by the REPL state meter. On the M1 the 64-element witness produced capacity
65 for the prototype and 143 for ordinary boxed append. The same state could
incorrectly fit only with compact storage. Preserve the original capacity
during demotion and let Go grow the boxed backing normally, including when
it requires a second allocation. No hardcoded Go growth factors. Regression
tests compare actual boxed append capacities over empty, full, and spare
backings, including 53,940 values, and exercise the exact REPL budget boundary.
This establishes parity for demotion from equal starting capacities; ordinary
compatible raw growth may still have representation-specific capacity rounding
and needs explicit validation before broader activation.

The REPL state meter does not run guest code or mutate values. It traverses
boxed List frames directly, and never schedules a frame for homogeneous
finite raw Int/Float values, which hold no guest references and add no
per-value retained-state charge. It still charges the same logical
`32 + 24 * capacity` per distinct List and traverses demoted/nested boxed
values normally. The retained traversal optimization does not change the
state limit or make raw storage cheaper in the logical budget.

Apple M1, Go 1.27.4, seven randomized 150-ms paired samples from the
same 9153ae7 baseline. For the demotion microbenchmark, a 53,940-element
full raw Int backing is reused as read-only input and each iteration
creates a fresh List, appends an incompatible String, and retains the
result. The REPL mutation uses the existing retained-list benchmark;
the raw-meter microbenchmark calls only the accounting helper over
100,000 compact Ints (not an end-to-end REPL evaluation).

| Operation | Before → after | Allocated bytes/op before → after | Allocations/op before → after |
| --- | ---: | ---: | ---: |
| Full compact append demotion (rejected prototype) | 909.3 → 521.1 µs | 2,389,505 → 1,299,989 | 53,944 → 53,943 |
| Boxed 100k REPL mutation, tag off | 355.2 → 339.5 µs | 3,344 → 3,344 | 29 → 29 |
| Boxed 100k REPL mutation, tag on | 386.4 → 339.5 µs | 3,344 → 3,344 | 29 → 29 |
| Raw 100k state meter, tag on | 1,188.6 → 0.201 µs | 800,643 → 640 | 100,003 → 3 |

The demotion savings above are historical prototype measurements, not a
benefit of the retained implementation. The tagged boxed REPL regression
disappears in these M1 measurements;
cross-platform retesting and Set.FromList ordinary-control profiling
remain graduation gates. CI explicitly exercises the experimental numeric
storage tag, combined VM/typed-loop/parallel profile, and focused compact
race tests. No default activation, release tag or size-budget change.

## Scope of the REPL parity findings

The reviewer correctly demonstrated physical capacity differences for
same-kind append and slice copy of a compact List, using a compact List
injected into the REPL state meter. Those are valid limitations of a
hypothetical compact REPL, but the public REPL currently cannot introduce
a compact List: both origin producers (flat JSON decode and typed numeric
Map) require a loaded non-embedded script package outside a parallel
worker. A REPL prompt creates a fresh machine with no loaded package and
imports only built-in modules; copies, reverse and filter can propagate
compact storage only when their source is already compact. Host inputs
are boxed. We share the script-only producer predicate and keep it explicit
at both origin sites. No undocumented Go growth model is introduced.

Tagged public-REPL tests exercise JSON decoding, numeric Map and Filter
where available, slicing and reverse, and assert boxed backing. Actual
prompt-level compatible append and slice operations are also exercised
at the exact boxed retained-state limit and one byte above it, without
injecting any compact value or forging a capacity. These tests guard the
scope restriction rather than claiming general raw-vs-boxed capacity
parity. Enabling compact producers in the REPL is deferred until a
representation-independent capacity accounting design is agreed.
The previous incompatible-append fix is retained; the faster raw meter
benchmark is a synthetic accounting microbenchmark, not a current
public-REPL speedup.

## Alternatives considered

- A partial replacement of producer backing while retaining direct consumers:
  rejected because consumers would observe different logical lists.
- Safe Go conversion of contiguous raw scalars into `[]any`: each concrete
  scalar must still be boxed; unsafe interface forging or pointer wrappers
  would change semantics or depend on undocumented layout.
- Bounded box reuse: useful on repetitive outputs like sorted price squares,
  but high-cardinality unique synthetic prices had no allocation reduction
  and slightly worse latency. Not a substitute for raw storage or a general
  optimization without stronger evidence.
- New immutable arrays/typed List syntax: not warranted for this
  implementation-only investigation.

## References

[ADR 0034](0034-hybrid-executor-selection.md),
[ADR 0035](0035-referenced-slot-bridge.md),
[ADR 0032](0032-graduate-collection-transforms.md).
Benchmark and probe harness retained separately from the production tree.

## Follow-up: direct comparison Filter over compact backing

The independent v0.53.0 Diamonds benchmark found a sequential Filter
regression when the numeric-storage tag is enabled; compact result
construction is cheaper, but generic dispatch within `compactChunk`
repeatedly checks the input/output representation and decodes arithmetic
for each element. The supplied patch specializes only a nonconditional,
single-comparison plan whose result is the predicate, with compact input
and a Filter selection buffer. The compiled input kind is already proved
by the enclosing transform; the only operands are the input register and
hoisted constants. It uses the existing `fastLoopCompare` implementation,
preserves signed integer ordering and Float comparisons (including zero
signs and subnormals), and returns the same fixed logical step count.
Conditional, mixed, arithmetic and general Map paths are unchanged.
Existing admission, bounded speculative execution, guarded replay and
ordered exact-size result construction remain authoritative.

Independent local reproduction: Apple M1, Go 1.27.4, current main
`238a9fb38b84538d8c548bf2ad2c1880aeae0de5` (after #135). Seven randomized
100-ms matched blocks with the same 53,940 original Diamonds prices
(projection hash above), preloaded through the real JSON decoder; boxed
default versus compact tag before and after the supplied patch. Serial
uses one scheduler slot and explicit parallel modes use the indicated
slots. All ordered results and input values matched the reference
evaluator; exact steps, typed hits and zero replays/fallbacks verified.
The benchmark allows up to 10M steps, but all measured transforms fit the
normal 1M-step budget. Regression tests exercise the exact budget and one
step below it, in all worker configurations.

| Cheap Filter mode | Default ms | Compact before ms | Compact fixed ms | Paired compact speedup |
| --- | ---: | ---: | ---: | ---: |
| Serial | 0.336 | 0.368 | 0.162 | 2.27× |
| 1 slot | 0.356 | 0.366 | 0.160 | 2.30× |
| 2 slots | 0.235 | 0.223 | 0.115 | 1.95× |
| 4 slots | 0.193 | 0.170 | 0.101 | 1.68× |
| 8 slots | 0.194 | 0.175 | 0.109 | 1.64× |

All seven pairs improved in every cheap Filter mode. Exactly 5,223 matches
and 323,640 billed transform steps in all profiles. Sequential cumulative
allocation traffic is unchanged between tagged before/after
(108,064 B/op, 23 allocations); regular baseline 148,904 B/op, 19
allocations. This corroborates the independent reviewer’s Linux AMD64
sequential improvement (0.515 → 0.192 ms), without treating cross-machine
times as directly comparable. The optimal worker count differs between
hosts; do not change the scheduling policy in this experiment.

| Other control | Default ms | Compact before ms | Compact fixed ms | Paired compact speedup |
| --- | ---: | ---: | ---: | ---: |
| Tax Map | 1.633 | 0.956 | 0.910 | 1.042× |
| Tax ParallelMap (4) | 0.611 | 0.342 | 0.333 | 1.019× |
| Tiered Map | 2.026 | 1.320 | 1.299 | 1.017× |
| Tiered ParallelMap (4) | 0.717 | 0.446 | 0.453 | 0.986× |
| Branch Filter | 1.244 | 1.282 | 1.274 | 1.009× |
| Branch ParallelFilter (4) | 0.476 | 0.451 | 0.439 | 1.008× |

No material measured regression in the unchanged tagged paths. The general
branch Filter remains slightly slower than the tag-off serial control;
this change does not address unrelated conditional-dispatch costs.

To reproduce the exact independent benchmark, set `NUTRIA_DIAMONDS` to
the absolute path of the pinned JSON projection above (compact UTF-8 JSON
array of 53,940 integer prices, source CSV SHA256
`fc2f171cc18eae2138d01dcca7179db3bb30ff047dceae4467a056d52133810a`).
The data-free `BenchmarkDiamondsFilterFix` verifies the projection hash.
Copy the identical benchmark test to an isolated checkout of the base
commit. Build the base test binary normally (`default.test`) and with
`-tags nutria_experimental_numeric_storage` (`numeric-before.test`); build
the patched checkout with that tag (`numeric-fixed.test`). Use Go 1.27.4
and the same working directory. For each of seven blocks shuffle the three
executables with seeded Python `random.Random(94530)`, running each with
`GOMAXPROCS=4` (the benchmark sets the actual slot count for each subcase),
`-test.run=^$ -test.bench=^BenchmarkDiamondsFilterFix$ -test.benchmem
-test.benchtime=100ms -test.count=1`. Retain each raw sample and compare
the median per-block before/after ns/op ratios, not a ratio of independent
unpaired samples. No dataset is committed.

The tag remains independently experimental; both distributed release tags
and frozen binary-size limits are unchanged. The retained-heap,
ordinary-workload and broader graduation gates in this ADR still apply.
