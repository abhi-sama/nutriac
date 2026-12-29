# Where the #125 verification cost comes from

**Measurement, not an optimization.** Base experiment: signed local commit
`0a2e8c6dfe18e4797030e2d90686d606064996a2`. The tables below record the
**historical profiling grid** before the #155 review hardening: the original
model is now frozen in `cost-model.nutria.txt` (SHA-256
`a50a3508aa8c1433d152287e1e1b9dfad284efd13a2d60040e53ddedbe902ccd`). Its 19
fixture rows and actual permanent performance v1 fixture remain unchanged.
The current verifier adds explicit admission/invariant checks and strict
wire duplicate-key validation (see the [review-hardened evidence](README.md));
raw historical results are not overwritten. Apple M1 arm64,
macOS, Go 1.27.4, `CGO_ENABLED=0 GOMAXPROCS=1`. The accelerated profile uses
exactly `scripts/accelerated-build-tags.txt`. No new capability or API.

The original full verification measured Go 109.81ms versus Go+Nutria 2,308.36ms
(21x). It completed 28,307 checked outcomes in 747 batches, including fixture,
reachable and exhaustive checks, invariant evaluation, trace digests and BFS.
It was not a measurement of individual transition execution.

## Cost grid

The representative single transition is fixture `advisory_partial_publish`:
open revision A, partial evidence for A, an unpublished open finding for A,
then proposed Publish. Exact typed return state and action are checked against
independently specified Go fixture values. In 10,000-transition rows we cycle
all 19 original fixtures (acceptances and rejections); every actual result is
checked, with a retained result sink for single-transition microbenchmarks. The
wire64 rows start at the representative fixture and cycle the same 19.

Five 80ms samples per row, median, except separately identified process runs.
B/op and alloc/op are cumulative allocated bytes and allocations, **not peak
RSS**. For a batch these are totals per batch. Public embed timings include
fresh source parse/link/runtime validation, context/options initialization and
Go API call; the internal prepared machine benchmarks use existing private
compiler test hooks, not a public prepared API.

| Workload | Time/op | B/op | Alloc/op | Billed Nutria steps/op |
| --- | ---: | ---: | ---: | ---: |
| Go direct Step, one | 29.4ns | 0 | 0 | n/a |
| Nutria direct Step, same prepared machine | 1.878µs | 392 | 8 | 102 |
| Nutria direct Step, isolated new machine on linked metadata (paired) | 2.464µs | 3,640 | 12 | 102 |
| Parse scalar fixture source only | 407.26µs | 773,864 | 6,177 | n/a |
| Link/runtime validate a fresh parsed AST (parse outside timer) | 87.09µs | 37,016 | 362 | n/a |
| Fresh public embed, typed scalar/no JSON | 477.58µs | 815,586 | 6,575 | 188* |
| Fresh internal parse+link+scalar output | 539.06µs | 815,478 | 6,573 | 188 |
| Fresh public wire, pre-encoded input, no host output decoding | 685.85µs | 1,148,849 | 8,416 | 659* |
| Fresh public full wire, 1 transition | 746.92µs | 1,160,586 | 8,643 | 659* |
| Fresh internal full wire64 (discard output) | 2.108ms | 1,662,718 | 15,977 | 35,484 |
| Fresh public full wire64 | 3.421ms | 2,598,405 | 30,125 | 35,484* |
| Go 10k mixed checked | 0.513ms | 0 | 0 | n/a |
| Nutria 10k mixed checked, warm package one invocation | 30.848ms | 9,553,576 | 141,375 | 1,209,640 |
| Nutria 10k mixed checked, fresh package one invocation | 32.563ms | 11,643,189 | 157,055 | 1,209,640 |

\* Public embedding does not expose billing statistics; steps measured in an
internal fresh machine running exactly the same source and inputs. The full
wire run additionally calls the Nutria transition invariant and translates
records/enums to and from JSON Dicts; checks are not equivalent to raw Step.
The direct scalar run constructs typed records in source and checks exact
expected state/action, printing one Bool instead of JSON. No production run
limit raised. The existing public embed budget is 1,000,000 steps; its actual
10k invocation fails at the limit, confirmed in `TestCostFixturePins`. The
internal benchmark uses the existing configurable native maximum (10M) and
CLI batch uses `--max-steps 2000000` only for the explicit benchmark. The
64-input batch JSON also stays below the existing 64KiB argument cap.

At 10k, warm Nutria averages 3.085µs/transition including typed equality
checks (Go 51.3ns/transition, about 60x), fresh Nutria 3.256µs. This does **not**
contradict the full verifier's 21x: the Go verifier itself spends ~110ms on BFS,
invariants, JSON trace hashing and harness operations. Warm direct Step is
~64x Go direct on this specific dynamic record policy. A prepared-API redesign
will not erase that dynamic evaluator cost; but it avoids ~0.48ms per fresh
scalar call and most parse allocations. At 64 inputs, complete wire costs
~53.45µs per actual transition, more than an order of magnitude above the
checked 10k no-JSON batch. Do not subtract medians as an exact profile: workloads
have different verification checks, input mixes and allocations.

## Isolated codecs, exact existing wire representation

All inputs and outputs are pinned from the independent Go expected fixtures.
Decode input into Go typed values, decode response using the existing strict
`decodeOutcome` (including shape re-encoding and semantic comparison), versus
Nutria `json.Loads` on exact input and `json.Dumps` on pre-decoded exact output
Dicts. Output parity compares decoded JSON values and preserves legitimate
spacing differences. Nutria excludes record/enum conversion, Step, invariants
and linking; Go response decode is intentionally more than bare decoding. The historical
Dumps row included an output-string comparison and interface sink on each
iteration. The corrected benchmark retains each output in preallocated slots
and compares all outputs after stopping the timer; separate new measurements
are recorded below.

| Operation | Time (1) | B / alloc (1) | Time (64) | B / alloc (64) |
| --- | ---: | ---: | ---: | ---: |
| Go request `json.Marshal` | 1.097µs | 496 / 3 | 59.36µs | 27,313 / 3 |
| Go typed request `json.Unmarshal` | 1.814µs | 200 / 2 | 108.27µs | 27,001 / 84 |
| Go response decode (before duplicate-key fix) | 21.41µs | 10,865 / 221 | 1,350.84µs | 689,602 / 14,170 |
| Nutria JSON Loads | 4.861µs | 4,544 / 97 | 264.68µs | 221,568 / 4,948 |
| Nutria JSON Dumps (historical timed comparison/sink) | 2.434µs | 1,264 / 3 | 157.25µs | 72,832 / 192 |

Nutria Loads bills 19/1,153 steps (1/64), Dumps 21/1,344; the full wire bills
659/35,484. The representative Step alone bills 102, leaving the wrapper,
record conversion, invocation/loop and independent invariants as distinct
work. Strict response validation accounts for a large part of host cost per
row; it is useful correctness evidence, not something to remove blindly.

### Corrected codec measurements after review

Same historical model/19-case wire bytes, with the output validation moved
outside the timed Dumps loop and the host wire decoder now rejecting duplicate
decoded JSON object keys. Five 80ms regular samples, Apple M1/Go 1.27.4,
GOMAXPROCS=1, CGO disabled. These are separate corrected measurement rows;
wall times from sequential runs are not an optimization claim. The strict
wire decoder now retains full shape validation plus duplicate/depth/byte
checks. The permanent 4,096-transition benchmark and its baseline are unchanged.

| Corrected workload | Time/op | B/op | Alloc/op |
| --- | ---: | ---: | ---: |
| Nutria JSON Dumps 1 | 2.335µs | 1,248 | 2 |
| Nutria JSON Dumps 64 | 157.226µs | 71,808 | 128 |
| Go strict wire decode 1 | 18.319µs | 11,905 | 235 |
| Go strict wire decode 64 | 1,286.909µs | 753,257 | 14,871 |
| Public full wire 1 (historical model) | 721.672µs | 1,161,616 | 8,657 |
| Public full wire 64 (historical model) | 3,785.603µs | 2,663,698 | 30,871 |

The corrected Dumps row uses preallocated output slots, not an interface
assignment per result, and verifies all output strings after the timer stops.
This explains the one fewer allocation per serialization; it is not a compiler
allocation optimization. The corrected Go raw Step comparator uses the current
admission-hardened implementation (34.3ns one transition; 0.550ms for the same
19-case mixed 10k checked fixture, zero allocations), so it is not the same Go
source as the historical comparator. The [full current verification benchmark](README.md)
uses the new 27-case model and strict wire checks. Raw follow-up samples:
[serializer](evidence/review-fix/dumps.txt), [wire/Go](evidence/review-fix/wire.txt).

## Accelerated profile and explicit VM activation

Paired benchmark: five alternating regular/accelerated runs; every 10k result
checked. The separate benchmark medians above differ slightly due execution
order. Public `nutria.Run` has **no** `experimental-vm` option, so accelerated
build tags alone still use reference mode for this policy. Private VM-mode
benchmark sets the explicit existing runtime option, and CLI process below uses
`--experimental-vm`. `Step`'s negative plan cache was observed (no eligible
bytecode plan), and `vm_calls/op` is 0 for both representative Step and entire
10k batch. Do not confuse linked VM code with actual execution. Typed numeric
kernels do not apply to this record/enum/Result state transition.

| Profile | Warm Step | Fresh linked Step | Warm 10k checked |
| --- | ---: | ---: | ---: |
| Regular reference | 1.818µs | 2.464µs | 29.543ms |
| Accelerated reference | 1.740µs | 2.411µs | 28.404ms |
| Accelerated, explicit VM | 1.852µs | 5.888µs | 30.704ms |

Same 102 steps for the representative warm single Step and 1,209,640
steps for the entire checked mixed batch (not 102 per mixed transition),
392 B/8 allocs per warm call,
9,553,576 B/141,375 allocations per 10k warm batch. Fresh linked reference
uses 3,640B/12 allocations; VM uses 11,536B/39 allocations while planning
ineligible calls. No convincing benefit for this model. Do not enable it
by default for verification.

## Cold process and peak memory independently

Five alternating-order process trials. Host elapsed wall time includes launch
and `/usr/bin/time`, OS page/cache effects and program exit. Darwin `time -l`
reports peak resident bytes for the process; we report MiB. (The Python script
also supports Linux GNU `time -v`.) This is process peak RSS, not incremental
per-transition memory; test executables include Go runtime, fixtures and
untimed benchmark setup. CLI runs standalone compiled binaries with one real
checked scalar invocation or a fresh 10k checked batch.

| Profile | CLI single wall / peak RSS | CLI 10k wall / peak RSS |
| --- | ---: | ---: |
| Regular | 9.643ms / 12.03MiB | 40.237ms / 16.56MiB |
| Accelerated, no VM | 9.725ms / 12.09MiB | 40.968ms / 16.81MiB |
| Accelerated + runtime VM | 9.911ms / 12.11MiB | 40.697ms / 16.80MiB |

| Regular independent test process | Peak RSS |
| --- | ---: |
| Native Go direct Step | 16.73MiB |
| Native Go checked 10k | 16.88MiB |
| Nutria warm Step | 17.12MiB |
| Nutria warm checked 10k | 19.30MiB |
| Nutria fresh checked 10k | 19.47MiB |
| Public embed scalar/no JSON | 17.25MiB |
| Public embed full wire1 | 17.34MiB |
| Public embed full wire64 | 17.61MiB |

Full unchanged verification, five alternating standalone processes (same
28,307 outcomes, separately from Go benchmark memory totals):

| Full verification | Median elapsed | Peak RSS |
| --- | ---: | ---: |
| Go | 107.97ms | 25.25MiB |
| Go+Nutria | 1,998.67ms | 30.98MiB |

Peak resident memory is ~1.23x Go, despite the earlier ~44x **cumulative** bytes
allocated. Repeated short-lived allocations are the pressure, not a 44x retained
heap. Process elapsed throughput fluctuates across the independent run protocol.

The ~9.6ms process single is not the embedded ~0.48ms: OS process startup
and measurement overhead dominate cold short CLI calls. In the deployment
bot's Go hosting scenario, compare in-process results rather than paying a
subprocess for every transition. Note the relatively modest RSS delta despite
high cumulative allocation — many temporary objects die between operations.

## Prepared program feasibility, not an implementation

Existing public `compiler/embedded.go:embeddedProgram` validates options,
constructs a `machine`, parses the text, links a package, runs `Main` and drops
it. Naively reusing raw AST and relinking **failed**: `compiler/enum.go` resolves
and rewrites a member node's kind to `enumVariant` while putting the resolved
nominal value in the current machine's `enumValues` map. Relinking that already
mutated AST into another machine gives an undefined enum name. Link benchmark
therefore parses a fresh AST outside its timed interval on every operation.
Do not treat parsed AST as immutable today.

There is a useful existing precedent: `compiler/list_parallel.go` creates a
fresh worker with shared validated `closures`, `knownCalls`, `recordLiterals`,
`enumValues`, `hasEnums` and linked function/module metadata, not the parent's
scratch, context or capabilities. `TestPreparedPureStateMachineIsolation` uses
only that shared metadata for **the pinned pure model**; four concurrent sweeps
of all 19 immutable fixtures, each case on a new machine, passed the race
detector. The fresh linked benchmark allocates an independent machine on each
invocation; it is ~194x faster than freshly embedding the scalar fixture in
this test (0.478ms vs 2.464µs), but does not include external input decoding,
linked model setup, output serialization or invariant evaluation.

A future design can keep linked nominal types/variants, declarations, static
binding plans, verified effect snapshot and dependency/source digests read-only.
Keep execution-local frames, compact free lists, scratch/closures capture
instances, string-index cursor, typed-loop and VM lazy plans/register slabs,
parallel proof/workers/budget, input/output, host grants and adapter invocation
state, context, counters, diagnostics and mutable aggregate values separate.
Ensure identity of returned record/enum values stays associated with the
prepared program, never share mutable inputs or values accidentally; prove
thread safety for every shared cache and test cancellation/diagnostic cleanup.
The pure model uses no external capabilities, so no adapter or grant lifecycle
is proven here. A general prepared API needs independent validation, bounded
ownership/retention, program invalidation rules and API design. No production
API or optimization is introduced by this work.

## Reproduce

From the repository root:

```sh
export GOMAXPROCS=1 CGO_ENABLED=0
go test ./experiments/state-machine-verification -run '^TestCostFixturePins$'
go test ./compiler -run '^TestPreparedPureStateMachineIsolation$'
go test ./experiments/state-machine-verification -run '^$' -bench '^BenchmarkTransitionCosts$' -benchmem -benchtime=80ms -count=5
go test ./compiler -run '^$' -bench '^BenchmarkStateMachineCosts$' -benchmem -benchtime=80ms -count=5
go test -tags "$(cat scripts/accelerated-build-tags.txt)" ./compiler -run '^$' -bench '^BenchmarkStateMachineCosts$' -benchmem -benchtime=80ms -count=5
go test -tags "$(cat scripts/accelerated-build-tags.txt)" ./experiments/state-machine-verification -run '^$' -bench '^BenchmarkTransitionCosts$' -benchmem -benchtime=80ms -count=5
python3 experiments/state-machine-verification/cost-processes.py
python3 experiments/state-machine-verification/cost-processes.py --full-verifier-only
```

For timing with alternating profiles, compile regular and accelerated compiler
test binaries (`go test -c -o … ./compiler`); run them from `compiler/` five
alternating pairs with `-test.run '^$' -test.bench
'^BenchmarkStateMachineCosts$/^(reference|experimentalVM)$/^(WarmStep|FreshLinkedStep|WarmBatch10000)$'
-test.benchtime=80ms -test.benchmem`. Raw local measurements in `evidence/costs/`.

**Recommendation:** no optimization yet. For the next iteration, first sketch a
private prepared pure-model path with typed in-process arguments and repeat
this grid, measuring full verifier latency/allocations and isolation. Keep
independent fixtures, exact evidence, caps, and result validation. Treat the
intrinsic dynamic transition cost separately; use Nutria where inspectable
policy and replay value outweigh that cost, not as a replacement for Go on hot
numeric/control paths. No measured evidence presently justifies VM acceleration
or changing the production compiler.
