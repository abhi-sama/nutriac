# Deterministic data-parallelism experiment

Local experiment from merged main `433b687`, not a release or a public
API commitment. Opt in with Go build tag `nutria_experimental_parallel`;
the default release build exposes none of the four temporary APIs. Apple M1, macOS arm64, Go 1.27.4, eight logical CPUs.
The normal tree-walking interpreter is used, not the experimental VM.

## Semantics

- `list.Map(xs, f)` and `list.Filter(xs, p)` have ordinary sequential
  behavior and return fresh outer lists. Filter requires a Bool. The
  source **outer** list cannot be resized or replaced through an alias
  during the call; nested objects remain shallowly shared in sequential
  execution. Other sequential callback effects are allowed.
- Experimental `list.ParallelMap` and `list.ParallelFilter` reject
  unproven or impure callbacks before executing them, using inference
  over the already-linked runtime declarations rather than rereading
  source. Inputs and Map outputs are scalars (including immutable enums).
  Captures may also be a compiled regex, whose matching API is
  read-only and concurrency-safe; all other non-scalar captures remain
  rejected. The regex exception is opt-in with this build tag, even for
  ordinary closures. Local collection mutation and seeded random
  generators are permitted if proven private. Effects are not permissions.
- Workers are isolated interpreter machines with immutable linked plans,
  separate mutable scratch state and no I/O grants. A secondary
  runtime function/native guard rejects unexpected calls. Its native
  code-pointer guard is experimental, not a production safety boundary.
  Native scripts only; embedded, REPL and WASM parallel execution is
  out of scope. Nested parallel calls run sequentially in the worker.
- Both ordered results and billed steps equal sequential execution.
  Workers acquire disjoint contiguous chunks dynamically, sharing a
  bounded pool of step credits. Each worker consumes local credits and
  returns unused credits at chunk boundaries. Near exhaustion it releases
  unspent credits and waits only while another active worker can make
  progress. If any worker encounters a language diagnostic
  or aggregate budget exhaustion, results are discarded and the original machine
  replays sequentially with the same safety guard; the exact serial
  diagnostic location and steps win. Successful speculation can consume
  at most the remaining budget, and a replay at most that much again.
  Successfully charged speculative steps plus replay steps are therefore
  bounded by twice the remaining budget, not a wall-time guarantee.
- Worker count is internal: up to min(GOMAXPROCS, 8, input length).
  The benchmark can force 1/2/4/8 privately. No worker count is exposed
  in Nutria.

## Warm execution: before (sequential) vs experimental

Pinned Go benchmark in `compiler/list_parallel_test.go`. Inputs are
scalars; callbacks execute 0, 16, or 128 integer loop iterations. The
Filter predicate delegates to the same computation and keeps even
results. Three samples per cell, 100 ms per sample. Median wall time in
microseconds, with source loading and first-time proof inference excluded.
Every measured execution checked result parity, exact billed steps and
zero speculative replay. Allocation metrics were measured separately.

| API | Items | Loop iterations/item | Seq µs | 1 worker µs | 2 workers µs | 4 workers µs | 8 workers µs | 8-worker speedup | Steps (all modes) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Map | 32 | 0 | 4.9 | 9.9 | 13.4 | 16.6 | 22.7 | 0.22× | 320 |
| Filter | 32 | 0 | 11.4 | 22.2 | 26.2 | 32.2 | 50.2 | 0.23× | 576 |
| Map | 32 | 16 | 107.0 | 112.7 | 87.1 | 97.8 | 80.5 | 1.33× | 4,928 |
| Filter | 32 | 16 | 109.8 | 121.8 | 92.6 | 99.2 | 86.2 | 1.27× | 5,184 |
| Map | 32 | 128 | 802.0 | 798.5 | 446.2 | 302.0 | 301.5 | 2.66× | 37,184 |
| Filter | 32 | 128 | 798.1 | 806.0 | 449.8 | 307.1 | 309.0 | 2.58× | 37,440 |
| Map | 256 | 0 | 39.1 | 52.7 | 45.3 | 48.6 | 48.4 | 0.81× | 2,560 |
| Filter | 256 | 0 | 91.6 | 118.1 | 91.0 | 93.4 | 84.2 | 1.09× | 4,608 |
| Map | 256 | 16 | 850.8 | 842.6 | 468.7 | 313.1 | 318.3 | 2.67× | 39,424 |
| Filter | 256 | 16 | 889.3 | 914.6 | 502.0 | 332.3 | 340.5 | 2.61× | 41,472 |
| Map | 256 | 128 | 6,514.8 | 6,388.8 | 3,325.9 | 1,903.2 | 1,678.6 | 3.88× | 297,472 |
| Filter | 256 | 128 | 6,431.4 | 6,440.3 | 3,359.0 | 1,912.8 | 1,711.8 | 3.76× | 299,520 |
| Map | 2,048 | 0 | 314.3 | 380.3 | 223.8 | 175.9 | 182.5 | 1.72× | 20,480 |
| Filter | 2,048 | 0 | 734.4 | 884.0 | 479.3 | 318.1 | 319.9 | 2.30× | 36,864 |
| Map | 2,048 | 16 | 6,842.2 | 6,727.3 | 3,504.1 | 1,994.9 | 1,772.6 | 3.86× | 315,392 |
| Filter | 2,048 | 16 | 7,133.5 | 7,274.8 | 3,794.7 | 2,141.8 | 1,965.1 | 3.63× | 331,776 |
| Map | 2,048 | 128 | 52,208.4 | 51,050.4 | 26,260.4 | 14,477.0 | 13,416.5 | 3.89× | 2,379,776 |
| Filter | 2,048 | 128 | 51,354.1 | 51,325.6 | 26,604.2 | 14,680.1 | 13,649.5 | 3.76× | 2,396,160 |
| Map | 8,192 | 0 | 1,262.4 | 1,509.7 | 811.9 | 512.8 | 498.8 | 2.53× | 81,920 |
| Filter | 8,192 | 0 | 2,965.0 | 3,485.5 | 1,835.6 | 1,043.2 | 1,030.7 | 2.88× | 147,456 |
| Map | 8,192 | 16 | 27,498.0 | 26,868.6 | 14,016.9 | 7,869.1 | 7,292.6 | 3.77× | 1,261,568 |
| Filter | 8,192 | 16 | 28,675.1 | 29,030.6 | 15,121.9 | 8,487.5 | 7,808.3 | 3.67× | 1,327,104 |

Representative 2,048-item, 128-iteration Map: sequential 52.208 ms
versus 13.417 ms with eight workers, about 3.89×. Filter: 51.354 ms
versus 13.649 ms, about 3.76×. The 32-item cheap Map was 4.912 µs
sequential versus 22.685 µs in parallel, so blindly parallelizing small
work would be counterproductive. Prefer a conservative workload-based
selective policy after more platforms and workloads are measured.

## Real-world workloads: fixed partitions vs dynamic scheduling

Baseline is the original PR #47 prototype (commit `4c39b94`), measured
with seven warm samples per mode. The revised scheduler and capture
implementation uses 14 warm samples per mode on the same M1, Go 1.27.4,
GOMAXPROCS=4 and four workers. These are separate runs, not paired
wall-time measurements; input creation and linking are excluded.
The previous warm table above remains the historical first experiment.

| Workload | Before (ms) | New (ms) | Change |
|---|---:|---:|---:|
| Log filter, compile regex per callback, 4 workers | 102.436 | 100.270 | approximately unchanged |
| Log filter, compile once, 4 workers | unavailable | 9.061 | 11.3× vs previous compile-each parallel path |
| Balanced 2,048 items, 4 workers | 4.578 | 4.814 | 5.2% slower |
| Skewed items, generous budget, 4 workers | 17.201 | 4.863 | 3.54× |
| Skewed items, exact serial budget, 4 workers | 22.088 | 4.864 | 4.54× |

The synthetic log input contains 100,000 lines (20,000 matches).
The new callback captures a compiled regex in a read-only snapshot.
Sequential captured filtering was 26.628 ms; parallel captured filtering
was 9.061 ms (2.94×). Allocated bytes fell from 323.5 MB in the old
parallel compile-each path to 2.57 MB. Both captured modes bill
2,200,027 steps; per-line compilation bills 4,200,000. A hand-written
sequential compile-once loop took 28.108 ms, with 1.57 MB allocated.
All output lists were compared in source order.

Both skew and balanced workloads execute 262,144 loop iterations and
bill exactly 1,069,056 steps. The skewed list places all heavy callbacks
in the last quarter. The old exact-budget path replayed 280,576 charged
steps; the new exact-budget path had zero replay or discarded steps in
all 14 timed runs. Sequential skew median was 17.975 ms. The scheduler
incurs modest overhead on balanced work but avoids the fixed-partition
bottleneck. Automatic parallelism remains deferred. All four local default release
builds pass unchanged compressed-size caps; Darwin ARM64 has just 15 bytes
of headroom, so the exact signed commit must be rechecked before pushing.

Reproduce the standalone benchmark (no source generation or data
downloads needed):

```sh
NUTRIA_REAL_BENCH=1 go test -tags nutria_experimental_parallel ./compiler -run '^TestRealWorldParallelExperiment$' -count=2 -v
```

## End-to-end CLI (cold process)

Pinned fixture: `compiler/testdata/benchmarks/parallel_v1/main.nutria`.
2,048 inputs, 128 callback loop iterations, default eight-worker pool,
10 million step limit, 20 alternating-order samples per mode with one
warmup each. Includes CLI startup, building the input, first-time
effect analysis, callback execution and printing a result summary.

| Workload | Sequential | Parallel | Speedup |
|---|---:|---:|---:|
| Map | 54.398 ms | 18.903 ms | 2.88× |
| Filter | 55.549 ms | 18.994 ms | 2.92× |

Outputs matched in every run. A preliminary run before pinning the
formatted fixture gave 2.90× Map and 3.49× Filter; report the
reproducible pinned run rather than the best observed timing.

## Existing interpreter workload checks

Reverse-order recheck of pinned v1 workloads, three samples at 300 ms.
Before: signed PR #46 source (identical runtime to merged main).
After: experimental branch.

| Workload | Before | After | Change | Allocations/op before and after |
|---|---:|---:|---:|---:|
| EvalLoopCalls | 225.830 µs | 228.176 µs | +1.0% | 2,605 |
| EvalFractal128 | 2.095 ms | 2.143 ms | +2.3% | 8,777 |

Initial shorter samples showed a larger baseline timing difference for
Fractal, which did not repeat. These measurements do not establish a
general speedup or regression outside the parallel APIs.

## Validation and remaining gates

- Full Go suite and vet pass. Targeted parallel tests under the race
  detector pass. Full race suite passes excluding the existing
  `TestStreamFilterAllocations` threshold, which also fails on the
  unchanged baseline under race instrumentation (1.71–1.76 allocations
  per line vs threshold 1.5). No detected race.
- Exact result, step and complete diagnostic parity checked across 190
  budgets × four worker counts × four different callbacks. Tested
  successful execution at exact budgets under imbalanced workloads, failures in different
  chunks, source alias mutation, scalar capture, recursive imports,
  nested calls, private mutation and native runtime guard.
- Native CLI example at `experiments/data-parallelism/main.nutria`, check, formatter, test runner, and inspection pass.
- Unrestricted prototype (before gating it from normal release builds) compressed sizes: Darwin AMD64 3,665,016 (cap 3,662,925);
  Darwin ARM64 3,371,794 (cap 3,365,733); Linux AMD64 3,612,088 (passes);
  Linux ARM64 3,261,089 (passes). The two Darwin targets fail the
  existing gate; no limit change. The experiment is now compiled only with the opt-in tag; the default
  release-size budget and baseline remain fixed.

## Reproduce

```sh
go test ./...
go vet ./...
go test -tags nutria_experimental_parallel ./...
go test -race -tags nutria_experimental_parallel ./... -skip '^TestStreamFilterAllocations$'
go test -tags nutria_experimental_parallel ./compiler -run '^$' -bench '^BenchmarkListParallelExperiment$' -benchmem -benchtime=100ms -count=3
go build -tags nutria_experimental_parallel -trimpath -ldflags='-s -w' -o /tmp/nutria-parallel ./cmd/nutria
python3 scripts/bench-data-parallel.py /tmp/nutria-parallel
```

The intended stable public API remains Map/Filter only; sequential
internals stay as correctness oracle and fallback. The explicit
parallel names are temporary experiment entry points. No automatic
selection policy, bytecode VM changes, or production release yet.
