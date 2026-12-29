# Nutria performance benchmarks

For implementation decisions, alternatives and measured tradeoffs, see the
[implementation decision records](../adr/README.md).

## Previously measured workloads

| Workload | Previous median | This run median | Allocations/op, previous → this run | Bytes allocated/op, previous → this run |
| --- | ---: | ---: | ---: | ---: |
| ParseSalesReport (fixture changed) | 24.32 µs | 86.60 µs | 433 → 961 | 52,480 → 105,576 |
| EvalLoopCalls | 648.13 µs | 400.99 µs | 8,610 → 2,605 | 717,264 → 20,856 |
| EvalWordCount1001 | 738.24 µs | 761.24 µs | 3,789 → 35 | 586,616 → 195,576 |
| EvalRankRows1024 | 12.10 ms | 8.45 ms | 114,506 → 6 | 6,087,248 → 18,584 |
| RunSalesReport (fixture changed) | 174.75 µs | 361.32 µs | 756 → 1,296 | 79,604 → 140,742 |
| CLIHello (fixture changed) | 3.26 ms | 8.98 ms | – | – |

The loop and sort were faster in this run and allocated less. Word count
allocated far less, but its median time was slightly higher. The two
sales-report rows use changed source fixtures, so they do not measure
an interpreter regression. CLIHello also changed: the newer example
adds a helper, a test, and a `core/test` import. A separate Mac rerun
with the same minimal Hello source for both builds still found a startup
slowdown (5.32 ms on `0f35644`, 9.14 ms before PR #24, and 8.94 ms
after PR #24; 75 shuffled samples per build).

## First measured in this run

These workloads have no result in the previous snapshot.

| Workload | Median per operation | Observed time range | Median allocations/op | Median bytes allocated/op | Billed steps/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| EvalFractal128 | 3.61 ms | 3.58–3.72 ms | 8,777 | 146,616 | – |
| StreamGlobFilter25000 | 35.93 ms | 35.35–36.53 ms | 25,376 | 713,923 | – |
| Enum state machine (TupleMatch) | 4.64 ms | 4.51–12.80 ms | 17,857 | 1,252,817 | 101,825 |

The **enum state machine** measures warm execution of a real Nutria
program: 14 states × 5 enum events × 40 passes = 2,800 transitions per
operation. The workload exercises record construction and reads, method
calls, enum checks, guarded tuple matching, and tuple unpacking. Source
loading and package preparation are outside the timer; construction of the
state/event lists and the transition loop are inside it. The harness
checks the checksum (5,520) before timing. It billed **101,825 steps/op**
(36.4 steps per transition, including setup and loop overhead). Billed
steps are interpreter budget units, not a substitute for wall time.

Run the main suite as shown below. To repeat the state-machine sample:

```sh
GOMAXPROCS=1 CGO_ENABLED=0 go test ./compiler -run '^$' \
  -bench '^BenchmarkTupleMatchStateMachine$/^TupleMatch$' \
  -benchtime=250ms -count=7 -cpu=1
```

## Measurement details

- **Previous run (2026-12-06 UTC):**
  [0f35644](https://github.com/nutria-lang/nutriac/commit/0f35644911096d364b2eec96d207c9ad52624c30),
  [raw samples and ranges](baseline-0f35644.txt).
- **This run (2026-12-18 UTC):**
  [286b2b4](https://github.com/nutria-lang/nutriac/commit/286b2b4a8a87ca9e7af4c28cfd91c27f2cc11bea),
  [raw samples and ranges](snapshot-286b2b4.txt).

Both runs used an Apple M1, macOS 26.7.3, Go 1.27.4 (darwin/arm64),
seven samples per workload, a 250 ms sample target, one Go execution
slot, and CGO disabled. Ranges are observed minima and maxima, not
confidence intervals. These are separate historical snapshots, not an
interleaved before/after trial of a single change.

## What is measured

- `ParseSalesReport`: lex and parse three already-read source files. Counts
  parsed functions; excludes source I/O, import resolution, and evaluation.
- `EvalLoopCalls`: 1,000 loop iterations calling a Nutria function,
  doing integer arithmetic, and updating a local. Lexer, parser, and setup
  are outside the timer. Checks the returned sum.
- `EvalFractal128`: render the fractal into a new in-memory output buffer.
  Excludes startup, source loading, and filesystem I/O.
- `StreamGlobFilter25000`: stream 25,000 in-memory input lines through
  the glob-filter script. The input is prepared before timing.
- `EvalWordCount1001`: count 1,001 distinct in-memory words with
  dictionary updates and explicit defaults. Checks all counts and order.
- `EvalRankRows1024`: stable list copy and callback sorting using a
  deterministic shuffled fixture. Checks every row against a Go reference
  ordering and verifies that the input order did not change.
- `RunSalesReport`: in-process public `Run` API on a copied, fixed bundle,
  including file reads, parsing, imports, JSON loading, and output. Checks
  exact report bytes. No separate process startup.
- `EvalReviewPolicyStep`: warm direct call to the frozen #125 policy's named
  `Step`, on one prepared representative partial-evidence Publish fixture.
  Checks exact next state/action outside timing; package and input construction
  excluded. Bills 102 steps/op.
- `EvalReviewPolicy4096`: warm linked package, 4,096 checked transitions cycling
  19 independent pinned fixtures. Every expected state, action or error code
  is checked, including 1,724 expected rejects. Bills 496,003 steps/op.
- `RunReviewPolicy4096`: fresh public native run of the same pinned workload,
  including source I/O, parse, link/runtime validation and output. Checks
  `4096\n`; bills 496,011 steps/op. No process launch, JSON transport, or
  full BFS verifier. See the [initial policy baseline](review-policy-regression.md).
- `BenchmarkStaticSite/Tar7`, `Book7`, `Tar25`, `Tar50`, `Tar100`,
  and `Tar200`: fresh public native runs of a frozen synthetic static-site
  generator, including exact read grants, data loading, parsing, rendering,
  SVG/HTML/XML and output assembly. Output digest checked on every timed
  invocation outside the timer. See the [static-site baseline](static-site-regression.md)
  for exact steps, allocation, CLI peak RSS and default-budget outcomes.
  The separate [ByteLen variant](text-byte-length.md) uses native byte sizing against
  identical v1 output digests; both variants remain benchmarked.
- `CLIHello`: build excluded; launch the CLI from outside the checkout
  and check stdout. Includes the parent process launch/output overhead and
  minimal script work. Child process allocations are not measured.

## Running and comparing

File-backed benchmark programs and data are pinned in
[`compiler/testdata/benchmarks/v1`](../../compiler/testdata/benchmarks/v1).
Their contents are the exact inputs used for the second snapshot, not
symlinks or generated copies of the current examples. The harness also
uses fixed inline programs and deterministic generated data. Do not
rewrite a pinned fixture when updating examples or formatting code.
If the workload needs to change, add a separately named or versioned
fixture and record a fresh baseline.

```sh
# From a baseline checkout with the same benchmark harness and fixtures:
scripts/bench.sh | tee /tmp/nutria-baseline.txt
# From the candidate checkout, on the same machine:
scripts/bench.sh | tee /tmp/nutria-candidate.txt
```

Use the **same command** for a before/after comparison, including sample
settings. Keep the machine, OS, Go version, power conditions, benchmark
harness, and fixtures the same. To isolate an interpreter change, use the
same benchmark test, runner script, and example files in both worktrees;
only vary the interpreter source. Compare repeated results and allocation
counts, not a single sample. The default command builds the CLI once before
measuring and does not install dependencies or change the source tree.

The exact accelerated build tags can be selected for both the test and CLI
binaries with `NUTRIA_BENCH_PROFILE=accelerated scripts/bench.sh`. The main
`BenchmarkNutria` policy rows still run the reference evaluator, regardless
of linked tags. A separate `BenchmarkReviewPolicyVM` explicitly enables the
VM for these same workloads; see the baseline for observed eligibility.

The separate GitHub Actions workflow publishes an informational Linux
sample to its job summary (including the static-site workload for both profiles). Do not compare shared-runner absolute timings
against this Mac baseline or enforce a timing threshold until there are
repeat measurements from a controlled runner.
