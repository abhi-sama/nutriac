# Nutria performance benchmarks

The interpreter baseline is commit [0f35644](https://github.com/nutria-lang/nutriac/commit/0f35644911096d364b2eec96d207c9ad52624c30).
The first snapshot measured the interpreter without changing its source.

## First measurement (2026-12-06 UTC)

Apple Silicon: Apple M1; macOS 26.7.3; go version go1.27.4 darwin/arm64.
Seven samples per workload, 250 ms target per sample, one Go execution
slot (GOMAXPROCS=1), CGO disabled. These are warm-process or warm-filesystem measurements,
not cold disk or battery/performance-mode characterizations. Range is the
observed sample min/max, not a confidence interval. The original samples
are in [baseline-0f35644.txt](baseline-0f35644.txt).

| Workload | Median per operation | Sample range | Median bytes allocated/op | Median allocations/op |
| --- | ---: | ---: | ---: | ---: |
| ParseSalesReport | 24.3 µs | 24.1 µs–25.7 µs | 52,480 | 433 |
| EvalLoopCalls | 648.1 µs | 626.5 µs–772.9 µs | 717,264 | 8,610 |
| EvalWordCount1001 | 738.2 µs | 730.6 µs–805.1 µs | 586,616 | 3,789 |
| EvalRankRows1024 | 12.10 ms | 11.87 ms–12.90 ms | 6,087,248 | 114,506 |
| RunSalesReport | 174.7 µs | 171.9 µs–177.0 µs | 79,604 | 756 |
| CLIHello | 3.26 ms | 3.22 ms–3.46 ms | – | – |

## Second measurement (2026-12-18 UTC)

Measured on [286b2b4](https://github.com/nutria-lang/nutriac/commit/286b2b4a8a87ca9e7af4c28cfd91c27f2cc11bea)
(main after PR #24), on an Apple M1 with macOS 26.7.3 and Go 1.27.4
(darwin/arm64). Same sample settings as above: seven samples per workload,
250 ms target, one Go execution slot, CGO disabled. See the
[raw samples](snapshot-286b2b4.txt).

| Workload | Median per operation | Sample range | Median bytes allocated/op | Median allocations/op |
| --- | ---: | ---: | ---: | ---: |
| ParseSalesReport | 86.60 µs | 85.24–87.20 µs | 105,576 | 961 |
| EvalLoopCalls | 400.99 µs | 391.89–589.02 µs | 20,856 | 2,605 |
| EvalFractal128 | 3.61 ms | 3.58–3.72 ms | 146,616 | 8,777 |
| EvalWordCount1001 | 761.24 µs | 747.61–779.97 µs | 195,576 | 35 |
| StreamGlobFilter25000 | 35.93 ms | 35.35–36.53 ms | 713,923 | 25,376 |
| EvalRankRows1024 | 8.45 ms | 8.45–8.47 ms | 18,584 | 6 |
| RunSalesReport | 361.32 µs | 351.04–364.42 µs | 140,742 | 1,296 |
| CLIHello | 8.98 ms | 8.59–9.32 ms | – | – |
| Enum state machine (TupleMatch) | 4.64 ms | 4.51–12.80 ms | 1,252,817 | 17,857 |

This is a snapshot, not a matched before/after trial. In particular,
the sales-report source fixture changed since the first measurement,
so the two sales-report rows cannot isolate interpreter speed. Keep the
observed ranges in view: the state-machine wall times varied while billed
steps and allocations per operation stayed constant.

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
- `CLIHello`: build excluded; launch the CLI from outside the checkout
  and check stdout. Includes the parent process launch/output overhead and
  minimal script work. Child process allocations are not measured.

## Running and comparing

```sh
# From the baseline checkout:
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

The separate GitHub Actions workflow publishes an informational Linux
sample to its job summary. Do not compare shared-runner absolute timings
against this Mac baseline or enforce a timing threshold until there are
repeat measurements from a controlled runner.
