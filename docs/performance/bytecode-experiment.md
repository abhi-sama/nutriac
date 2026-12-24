# Local Go bytecode spike

Base: Nutria main `022648d` (property testing already merged). Apple M1,
Darwin ARM64, Go 1.27.4. This initial measurement was local; later measurements
are labeled below.

The candidate keeps the tree walker as default. Native script runs opt in
with `--experimental-vm`. The VM lowers whole eligible functions once per
run, using register slots, shared checked operations, and exact source step
charges. Ineligible bodies take the tree path from entry, including records,
collection indexing and iteration, closures, and matches. Both paths use the
existing call contract, depth, and output machinery.

## Warm execution

Seven Go benchmark samples at 180ms, median. Parsed source and the first
execution are outside the timer; both paths reuse an output buffer. The
fixtures use the existing LoopCalls and Fractal128 source. For LoopCalls,
a Main wrapper prints Work's return, so use this table rather than historical
bare-Work timings as the baseline.

| Workload | Tree | VM | Speedup | B/op tree → VM | Allocations tree → VM | Billed steps, both |
|---|---:|---:|---:|---:|---:|---:|
| LoopCalls | 238 µs | 141 µs | 1.69× | 20,887 → 20,854 | 2,608 → 2,606 | 11,015 |
| Fractal128 | 2.205 ms | 1.262 ms | 1.75× | 81,160 → 78,064 | 8,767 → 8,638 | 102,464 |

First-use lowering alone (parse/validate already done) took 2.40 µs and
9.45 kB for LoopCalls, and 4.28 µs and 24.52 kB for Fractal128. The warm
execution savings on both fixtures exceed lowering cost on a single run;
process startup is still the larger cost for tiny programs.

## End-to-end CLI

50 runs per arm per program, five discarded warm-ups, a fixed randomized
interleave. Each run launches a new process and captures stdout and stderr.
A is the stripped main binary; B is the stripped dual-engine binary in
default tree mode; C is the same binary with the VM flag. Both use the
repository release build script and the same input data/permissions.

| Fixture | A: main | B: dual/tree | C: dual/VM |
|---|---:|---:|---:|
| Hello | 6.839 ms | 6.678 ms | 6.703 ms |
| LoopCalls | 7.046 ms | 6.889 ms | 6.853 ms |
| Fractal128 | 13.985 ms | 13.781 ms | 12.299 ms |
| LoopCalls50x (new fixture, calls Work 50 times) | 18.685 ms | 19.113 ms | 13.989 ms |
| Sales report (pinned) | 6.932 ms | 6.997 ms | 7.077 ms |
| Enum state machine (pinned) | 7.030 ms | 6.812 ms | 6.915 ms |

Default-mode differences and tiny/mostly-fallback differences were inside
overlapping interquartile ranges. Fractal and the 50× loop improved 11% and
27% respectively versus tree mode in the same binary. Darwin ARM64 stripped
binary size increased from 7,817,378 to 7,851,298 bytes (+33,920, 0.43%).

## Correctness and recommendation

The full Go suite and vet pass. The parity tests compare output prefixes,
typed diagnostics, source ranges/positions, and exit behavior across 270
small step budgets, including a tree-to-VM call boundary. They also test
runtime overflow, type contracts, closure-return diagnostics, Result discard,
lexical shadowing, recursion limits, and fallback without replaying effects.
This is subset parity, not evidence that the VM is release-ready.

Keep the spike opt-in. The throughput case is credible, but for the next
slice measure one real compute-heavy workload and add coverage for a useful
collection path before expanding the engine or making it a default.

```sh
go test -tags nutria_experimental_vm ./compiler -run TestBytecode -v
go test -tags nutria_experimental_vm ./compiler -run '^$' -bench '^BenchmarkBytecode(Lowering|Experiment)$' \
  -benchmem -benchtime=180ms -count=7
```

## YAML follow-up

Pinned Nutria YAML commit `250947c8a093af5c1c4090e2ad91f8f8c449a87c` and
Scharf workflow fixtures at `01b93563150cbf372ac1b83a305c201152befaac`.
Same M1 and Go 1.27.4. The second VM lowers indexed reads and record fields
through the existing runtime helpers, reuses temporary registers between
statements, and pools large call frames. Tokenization and tree construction
still fall back at whole-function entry.

Seven warm parse samples per mode, 250 ms per sample:

| Workflow | Tree | Extended VM | Billed steps in VM | Total billed steps (both) |
|---|---:|---:|---:|---:|
| binary-size-check | 5.955 ms | 5.957 ms | 5.8% | 259,254 |
| ci | 2.581 ms | 2.492 ms | 13.1% | 108,451 |
| release | 11.342 ms | 11.016 ms | 11.2% | 492,568 |
| security | 2.119 ms | 2.061 ms | 13.3% | 90,774 |

Warm allocation counts were identical. The full parse-and-walk CLI timings
across these four inputs and the YAML package's example had overlapping
interquartile ranges. Median differences between baseline and extended VM
were between 1.9% faster and 2.8% slower. CLI: 30 measured executions per
arm per input in randomized order, five warm-ups discarded. All five
parse and scan outputs and all 25 budget-limit diagnostics matched across
main, the integer-only VM, and the extended VM. All 15 YAML suite tests
passed on the default engine; VM parity was verified separately through
the parse-and-walk CLI. Native stripped size versus integer-only VM: +112 bytes
on this build.

For YAML in particular, profile and optimize the tokenizer and document
construction on the existing interpreter before implementing new VM
mutation and iteration opcodes. No broad migration is supported by this
measurement.

To rerun warm timings, put the four pinned Scharf workflow YAML files in
`benchmark-fixtures/` inside an isolated copy of the pinned YAML package:

```sh
NUTRIA_VM_YAML_DIR=/path/to/pinned/yaml-copy go test -tags nutria_experimental_vm ./compiler -run '^$' \
  -bench '^BenchmarkBytecodeYAML$' -benchmem -benchtime=250ms -count=7
```

## Tagged registers and direct-call follow-up

Apple M1, Go 1.27.4, same pinned fixtures. Seven warm samples interleaved
across binaries. The tagged variant stores Int and Bool without boxing in
registers; other values and shared built-ins retain the existing representation.
The direct-call variant also passes tagged arguments and results between
eligible uncontracted VM functions. Contracted or incompatible calls keep
the normal call path.

| Warm workload | Boxed VM | Tagged VM | Tagged + direct |
|---|---:|---:|---:|
| LoopCalls | 146 µs | 147 µs | 160 µs |
| LoopCalls allocs/op | 2,606 | 1,623 | 4 |
| Fractal128 | 1.309 ms | 1.232 ms | 1.198 ms |
| Fractal128 allocs/op | 8,638 | 8,638 | 8,638 |

Warm LoopCalls ranges overlap across variants, so the allocation decrease
does not establish a wall-time improvement. For the 50× loop CLI workload
(30 measured subprocesses per arm), tree → boxed VM → tagged/direct VM
was 18.484 → 13.901 → 13.409 ms. The incremental gain over the boxed VM
was 3.5%; the 27.5% net gain is mostly from the original VM. Other full
CLI cases did not show a stable incremental gain. Warm billed steps
matched. Tests exercise exact 64-bit values, overflow, mixed types, return
contracts and call depth. Status, stdout and diagnostic JSON matched on 70
native budget settings across all three binaries.

Keep the tagged and direct-call changes in the local experiment only.
The clearest benefit so far is reduced boxing and GC pressure on
call-heavy integer workloads; retain the tree walker for production.
Dictionary preallocation was not tested as part of this change.

## Compact instruction encoding and exact metering

Same local M1 and Go 1.27.4, pinned LoopCalls/Fractal programs. Seven
interleaved warm samples, one Go scheduler thread. The instruction struct
went from 72 to 18 bytes (source positions and meter sites are stored in
side tables). For the budget parity fixture, Main went from 118 to 59
instructions and Double from 7 to 3 with fusion.

The earlier compact-only versus fused timings are invalid: both runtime
modes lowered fused plans. The wide-versus-fused CLI result below is
historical and does not isolate the effects of encoding from fusion.

After fixing mode selection and merging main at `b98e8f8`, seven warm
samples per mode (180 ms each, one Go scheduler thread) gave these medians:

| Warm workload | Tree | Compact only | Compact + fused | Billed steps, all modes |
|---|---:|---:|---:|---:|
| LoopCalls | 250 µs | 163 µs | 87 µs | 11,015 |
| Fractal128 | 2.176 ms | 1.517 ms | 0.894 ms | 102,464 |

Fusion reduced warm time by 47% and 41%, respectively, versus compact
only, with identical billed steps and allocations between the VM modes.
These measurements exclude startup and first-use lowering.

Native CLI, 30 interleaved subprocesses: 50× LoopCalls was
16.624 ms tree → 11.745 ms wide VM → 9.385 ms fused VM. The final
variant is 20.1% lower than the wide VM and 43.5% below the tree baseline.
Fractal end to end was 10.301 → 10.427 ms across VM variants, with
overlapping interquartile ranges; the warm improvement did not carry
through. Stripped ARM64 VM binary: +16,768 bytes over the wide VM.

The packer never moves charges past an operation or branch target.
The fast case charges an adjacent group at once; when a limit could be
hit, it replays the exact original checks and source positions. Tests
exercise both encodings at 200 budgets, and a separate native mixed
caller/VM fixture matched stdout, diagnostic JSON, and exit status at
70 budgets. Depth-versus-budget priority, full Go suite, and vet passed.
Keep both modes opt-in. The corrected results support keeping fusion in
the experiment; they do not justify enabling the VM by default.

## Trying the experimental branch

The original branch included main through v0.43.0; the local revisit below
synchronizes v0.50.0. The dictionary-literal patch
was already in both sides of the experimental branch size comparison.
Earlier measurements in this note use the base and fixtures stated above.

```sh
go build -tags nutria_experimental_vm -o /tmp/nutria-vm ./cmd/nutria
/tmp/nutria-vm examples/numeric_bounds/main.nutria
/tmp/nutria-vm --experimental-vm examples/numeric_bounds/main.nutria
```

An ordinary build omits the VM; the build tag includes it for local tests.
No runtime flag selects the existing tree walker. After the review follow-up
below, `--experimental-vm` opts into fused bytecode for eligible functions;
the previous combination with `--experimental-vm-fusion` is still accepted
as a compatibility alias. Compact-only mode is private benchmark/test
control. Unsupported functions are interpreted from entry. The switches
are limited to native script execution. Test runner, embedding, REPL and
Playground execution are not switched to bytecode. This branch is not a
release candidate.


## Revisit against v0.50.0 (Dec 23, 2026)

Main was 86 commits ahead of experimental head `8738cec`; synchronized
`fb3527b` locally. Preserve canonical and legacy return spelling in contract
diagnostics. A new regression test deliberately marks an impure callback pure
and demonstrates that the old VM could write during guarded serial replay
(the original machine has VM state, unlike forked workers). VM execution now
falls back from entry for guarded worker callbacks, including replay, so the
reference native/function guards stay authoritative. This is defense in depth
against an invalid proof; no actual unmodified static-analysis bypass was
demonstrated. The default CLI, checker, embedding, REPL and collection
implementation are unchanged in intent; the VM is still opt-in and native-only.

### Warm execution (same existing benchmark, new baseline)

Apple M1, Go 1.27.4, GOMAXPROCS=1, seven samples at 180 ms; parse/first
execution outside the timer. Both modes use the same output buffer and
verify output and billed steps against tree.

| Workload | Current tree | Compact | Fused | Tree → fused allocs/op | Billed steps |
|---|---:|---:|---:|---:|---:|
| LoopCalls | 360.34 µs | 255.21 µs | 133.21 µs | 2,607 → 3 | 11,015 |
| Fractal128 | 2.747 ms | 2.068 ms | 1.072 ms | 256 → 127 | 102,464 |

Lowering only: LoopCalls 6.23 µs / 12,448 B/op; Fractal128 11.21 µs /
29,960 B/op. Fused warm speedups 2.70× and 2.56×.

### Native CLI (startup included)

25 randomized blocks, three discarded warm-ups, same sources and stdout
per arm. GOMAXPROCS=1. Main binary is the exact current checkout rebuilt
with matching stripped flags, not the old historical release binary.
Tagged-tree and branch-default controls also ran; both stayed close to main.
The 50× call fixture repeats the pinned LoopCalls function; the 20k numeric
fixtures reuse the typed-loop experiment's integer, branch and float bodies.

| Workload | Main (ms) | Tagged tree (ms) | Compact (ms) | Fused (ms) |
|---|---:|---:|---:|---:|
| Hello | 8.052 | 8.016 | 8.022 | 8.027 |
| LoopCalls50x | 27.356 | 26.933 | 22.767 | 16.573 |
| Fractal128 | 17.779 | 17.964 | 17.032 | 16.153 |
| Integer20k | 11.539 | 11.709 | 10.635 | 9.492 |
| Branch20k | 14.332 | 14.388 | 12.961 | 10.832 |
| Float20k | 14.448 | 14.294 | 14.490 | 14.516 |
| Sales report (pinned) | 8.509 | 8.563 | 8.593 | 8.550 |
| Enum state machine (pinned) | 8.408 | 8.409 | 8.415 | 8.439 |

### VM versus genuinely enabled typed-loop executor

Separate local overlay harness, both experimental tags, five 120 ms
warm samples, GOMAXPROCS=1, private `typedLoopMode` explicitly true for
the Typed arm only. This intentionally disables parallel transforms
under the existing typed-loop tag. A typed-loop-tagged CLI alone does
**not** activate typed loop specialization. Match exact output and billed
steps across all four modes; instrumented first-hit counts confirm activation.

| Workload | Tree (ms) | Compact (ms) | Fused (ms) | Typed (ms) | Typed hits / VM calls on first fused run |
|---|---:|---:|---:|---:|---:|
| Integer20k | 3.645 | 2.509 | 2.100 | 0.273 | 1 / 2 |
| Branch20k | 6.309 | 4.555 | 2.433 | 0.497 | 1 / 2 |
| Float20k | 6.246 | 6.450 | 6.334 | 0.376 | 1 / 0 |
| LoopCalls50x | 25.891 | 12.642 | 6.644 | 25.817 | 0 / 50,051 |
| Fractal128 | 2.776 | 2.048 | 1.070 | 2.786 | 0 / 1 |

Do not compare the two warm tables directly: wrapper, iteration counts
and build tags differ. Fixed typed loops are significantly faster for
homogeneous arithmetic, while the VM uniquely improves function-call
and output-heavy control workloads. Float literal lowering is unsupported
and the float example falls back entirely. Neither engine currently
accelerates every workload; avoid duplicating semantic machinery.

### Size and validation

Matched stripped Darwin ARM64 builds, `-trimpath -buildvcs=false`,
`-ldflags='-s -w -buildid='`, CGO_ENABLED=0, Go gzip level 9:

| Binary | Raw bytes | Gzip bytes |
|---|---:|---:|
| v0.50.0 main checkout | 7,988,082 | 3,427,936 |
| Revisit untagged | 7,988,146 | 3,429,237 |
| Revisit VM-tagged | 8,055,698 | 3,451,883 |

The tagged binary adds about 24 KB compressed versus main and exceeds
the current Darwin arm64 release threshold (3,429,842 bytes) in this
matched local measurement; this is not the full signed-release size gate.
The untagged VM code is excluded, but shared refactors still change
compression/layout. Do not enable by default or change the 7% cap.

Full default and tagged Go 1.27.4 tests, combined typed/VM compiler
suite, Go 1.21.13 tagged suite, vet and targeted race checks passed.
Thirty deterministic current CLI examples matched across main, untagged
revisit, tagged tree, compact and fused; 110 budget settings matched
stdout, JSON diagnostics and exit status for each VM encoding. Canonical
return spans and guarded serial replay regressions passed. The benchmark
harness and raw local evidence are kept outside production changes.

Recommendation: retain the fused/native experiment. Focus next on
single-engine allocation/dispatch profiles and coverage of useful
float and collection paths, preserving reference fallbacks. Avoid a
second general-purpose runtime or enabling both optimizers without a
clear plan-selection policy.


## Review follow-up: plan lifetime (Dec 23, 2026)

Two independent retention bugs were reproduced on the exact v0.50
revisit tree:

1. Dynamic anonymous closure instances are always ineligible. The old
   plan cache nevertheless inserted a nil entry keyed by each instance,
   retaining its captured values until run end. Reject anonymous functions
   before the cache, preserving negative caching for stable named declarations.
2. Returning an interior pointer to an embedded plan in the lowerer kept
   the entire scratch lowerer alive, including wide operations and the
   bindings map. Allocate the compact plan independently; the lowerer
   and scratch buffers now die when lowering returns.

Same Apple M1, Go 1.27.4, three samples each; post-GC heap allocation
deltas with the machine/plan slice kept alive (not peak RSS, total
allocation traffic, or whole-program memory). A synthetic closure loop
creates and calls 50,000 capturing closures. The other experiment retains
10,000 fused plans for the same pre-parsed budget fixture; each has 59
instructions, with capacity 118, before and after.

| Retention measurement | Before | After |
|---|---:|---:|
| 50,000 closure calls: cache entries | 50,001 | 1 (named Main) |
| 50,000 closure calls: retained heap delta | 36,380,496 B (34.69 MiB) | 2,512 B (2.45 KiB) |
| Finalized plan: retained bytes/plan | 19,656 | 8,368 (−57.4%) |

The closure outputs matched (1,250,075,000) and both paths billed 650,012
steps. The reference evaluator's retained delta was 2,368 B. An assertion
test with capturing and captureless closures, positive and negative cached
named functions, and repeat execution failed before the fix (2,003 keys
instead of 3) and passed afterward. The existing compact instruction
capacity and side-table layout remain unchanged; no extra copying pass.

Seven randomized before/after matched benchmark blocks, GOMAXPROCS=1,
180 ms, existing warm/pinned fixtures:

| Measurement | Before | After | B/op before → after |
|---|---:|---:|---:|
| Fused LoopCalls | 82.52 µs | 82.26 µs | 24 → 24 |
| Fused Fractal128 | 657.05 µs | 674.82 µs | 2,032 → 2,032 |
| Lowering LoopCalls | 3.88 µs | 3.79 µs | 12,448 → 12,160 |
| Lowering Fractal128 | 6.89 µs | 6.72 µs | 29,960 → 29,864 |

Warm ranges overlap; Fractal reference tree also moved +2.7% over
the matched runs. No stable warm regression established. Do not compare
these timings directly with the previous session on the same machine.
Billed steps unchanged. Match stripped builds: tagged raw
8,055,698 → 8,039,058 B; gzip 3,451,883 → 3,451,000 B. Untagged gzip
3,429,237 → 3,429,117 B. These are local matches, not the full release gate.

The runtime opt-in now enables fused metering by default. The old
experimental fusion flag and Go field remain compatibility aliases;
unfused mode is retained only in internal correctness tests and benchmarks.
The main evaluator and tagged build still default to the reference engine
without explicit VM activation. No automatic typed-loop/VM selection yet.

Validation: default and tagged Go 1.27.4 suites, tagged Go 1.21.13 suite,
combined experimental compiler tests, vet, targeted race, 30 deterministic
examples, eight pinned CLI workloads and 110 budget settings across old
fused/new fused/legacy alias. No changes to release-size limits, parallel
worker fallback, or public language semantics. Benchmark harness and raw
measurements remain outside production source.

## Hybrid executor selection (stacked experiment)

The previous VM-first call boundary hid eligible numeric ranges from the
typed-loop executor. Selecting both experiments now preserves the faster
executor at a finer granularity: the VM executes a function's prefix and
evaluates its range exactly once, then attempts typed IR immediately before
the first iteration. The VM's existing lexical register mapping supplies the
outer scalar bindings to the same checked typed-loop planner used by the
reference evaluator. On success, publish scalar updates and billed source
steps once, skip the completed VM range, and resume the next instruction.

If the range is descending, non-unit stride, empty, smaller than 64
iterations, structurally unsupported, dynamically incompatible, or cannot
finish within the budget, continue through the ordinary VM range without
re-evaluating the prefix. Type mismatches can retry on later invocations.
A failed typed attempt publishes no register or step changes. The existing
reference evaluator remains responsible for functions the VM cannot lower
(including closures and numeric-list traversal), and its ordinary typed
range/list and dictionary-sum paths still work. The existing typed
collection transforms retain their independent entry guards. Guarded
parallel worker execution/replay never enters either experimental executor;
outside a worker, the caller owns its ordinary budget.

```mermaid
flowchart TD
    A[Function call] --> B{Fused VM eligible?}
    B -->|No| C[Reference evaluator]
    B -->|Yes| D[VM prefix and range evaluation]
    D --> E{Typed range structure, types, size and budget}
    E -->|Success| F[Typed IR: commit registers and steps once]
    E -->|Unsupported or failed speculation| G[Ordinary VM range]
    F --> H[Resume VM]
    G --> H
    C --> I[Existing guarded typed range/list and collection paths]
```

### Activation

The ordinary release and both tagged builds without runtime activation
remain unchanged. For a native experiment with all regular collection
parallel APIs linked:

```sh
go build -tags 'nutria_experimental_vm nutria_experimental_typed_loop nutria_experimental_parallel' -o /tmp/nutria-hybrid ./cmd/nutria
/tmp/nutria-hybrid --experimental-vm examples/numeric_bounds/main.nutria
```

The existing VM-only build tag selects just fused bytecode. A combined
VM/typed-loop build without the parallel tag retains the historical isolated
typed-loop profile (regular parallel APIs excluded). Both combined profiles
are exercised in CI on both supported Go versions; the three-tag profile
also runs targeted race/isolation tests. No LLVM dependency or new default
activation.

### Paired warm evidence

Same five pinned workloads, Apple M1, Go 1.27.4, CGO_ENABLED=0,
GOMAXPROCS=1, five randomized before/after blocks at 120 ms, loaded source
and warmed plans. Both experiments explicitly enabled in the before arm
(PR #98 at ea6f7e4) and after arm. Each mode verified byte-identical output
and the exact same billed steps; measurements exclude CLI process startup.

| Workload | Reference after (ms) | Previous both (ms) | Typed alone after (ms) | Fused alone after (ms) | Hybrid after (ms) | Typed hits / VM calls (first) |
|---|---:|---:|---:|---:|---:|---:|
| Integer 20k | 3.723 | 1.296 | 0.272 | 1.326 | 0.270 | 1 / 2 |
| Branch 20k | 6.397 | 2.435 | 0.492 | 2.471 | 0.495 | 1 / 2 |
| Float 20k | 6.393 | 0.374 | 0.373 | 6.446 | 0.373 | 1 / 0 |
| Call-heavy 50× | 25.233 | 9.454 | 26.043 | 6.729 | 6.731 | 0 / 50,051 |
| Fractal128 | 2.862 | 1.051 | 2.875 | 1.067 | 1.061 | 0 / 1 |

Integer and branch loops improve 4.81× and 4.92× over the previous
combined mode, matching typed-only throughput while retaining VM function
execution. Float was already routed through the typed reference path because
float literals are not VM-lowerable. Call-heavy and fractal workloads match
the fused-only measurements on the same new build; the between-build
call-heavy timing difference is not attributed to typed IR (zero typed hits).
The bridge adds fixed per-loop boundary allocations (integer 600 B/8,
branch 584 B/8 vs previous fused 168 B/4 and 152 B/4); no per-iteration
boxing or allocation. Float, call-heavy and fractal allocation counts
are unchanged. Billed steps: 120,017; 213,349; 140,017; 550,662; 102,464.
The benchmark harness and raw samples are kept outside the production PR.

Differential tests assert executor hits, 63/64 boundaries, changed runtime
types, ordinary and nested scopes, larger binding frames, closures,
read-only numeric-list traversal, exact diagnostics/step counts and
output for arithmetic and budget failures, no repeated effects, and
the real API's explicitly activated path. Cancellable contexts and
guarded worker replay retain ordinary metering. Existing typed Map and
ParallelMap kernels remain selected in the combined parallel build.

Local Darwin arm64 size, stripped builds with the same Go toolchain:
VM-only before 8,039,058 raw / 3,451,671 gzip bytes; VM-only after
8,055,698 / 3,452,746; combined three-tag experiment 8,088,994 /
3,467,871. Tagged executables are not the default distribution. The
ordinary release-script build retains exactly 7,988,146 raw bytes
(before and after); local gzip before 3,429,698 / after 3,429,708.
These local measurements include build metadata differences in the
release-script build; the signed-tree release-size gate remains authoritative.

### Referenced-slot bridge follow-up

The initial hybrid bridge copied every lexically visible VM register into
a temporary frame and copied every value back on successful execution.
The existing bounded structural typed-loop walk can also describe the
outer slots it references. During VM lowering it now captures only those
slots and marks every potentially written slot (including either branch).
The iterator and already-evaluated range bounds do not need bridge slots.
Unsupported bodies retain no bridge mapping. The runtime still uses its
original type/shape guards and reconstructs the VM state only for the
write set after success. Dynamic failure and step-budget replay are unchanged.
The ordinary structural-only walk does not collect slots.

Pinned narrow-loop fixture: `total += delta*i`, with two referenced locals
(total and delta), one range-bound parameter (n), and 0–64 unrelated
visible variables declared before the range. Five randomized paired warm
blocks, M1/Go 1.27.4/GOMAXPROCS=1; verified output, typed + VM hits, and
identical steps for every call. Each row has 64 iterations; timing includes
the entire prepared function, including the other local declarations.

| Visible locals | Time before → after | B/op before → after | Allocations before → after |
|---|---:|---:|---:|
| 3 | 1.429 → 1.414 µs | 560 → 560 | 5 → 5 |
| 7 | 1.684 → 1.501 µs | 592 → 560 | 9 → 5 |
| 15 | 2.739 → 1.659 µs | 1,904 → 560 | 22 → 5 |
| 35 | 4.399 → 2.150 µs | 3,216 → 560 | 42 → 5 |
| 67 | 7.128 → 2.844 µs | 6,032 → 560 | 74 → 5 |

The 67-local, 20,000-iteration workload changes 274.897 → 269.833 µs
(6,040 → 560 B/op, 75 → 5 allocations). Compute dominates that longer
loop; the primary win is eliminating proportional bridge allocation and
work, especially for shorter ranges. Cold VM lowering (same pinned
LoopCalls and Fractal128 benchmarks, five randomized paired blocks):
6.342 → 6.503 µs / 12,432 → 12,608 B/op; 11.431 → 11.329 µs /
30,504 → 30,712 B/op respectively. The extra structural walk is bounded
and the existing runtime planning threshold remains unchanged.

A new test asserts the exact four captured slots (two read-only, two
potentially written) in a branch-bearing loop surrounded by 32 unrelated
locals and the separately evaluated bound. It exercises either branch and
checks identical output, billed steps and actual typed/VM execution.
