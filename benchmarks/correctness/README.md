# Nutria correctness benchmark, corpus v1

This is a baseline for evaluating source-only correctness improvements
before implementing them, not a language popularity or general safety
ranking. It ships no new language/runtime code and adds no third-party
dependencies.

## Corpus

- 30 independent small program contracts in six categories.
- 180 named, single-site intentional faults (six edits per program).
- 155 independently hand-specified input/output witnesses.
- Four equivalent implementations generated deterministically from a small
  imperative subset. Every witness checks the returned value **and**
  caller-observable list state.
- Six separately scored Nutria-only historical reproductions of the
  December 13 tester feedback; four were reconstructed from the report
  and two use its reported idioms. Never tune against these to inflate
  the cross-language score.

Input values are supplied at runtime, not substituted into the program's
business logic. The fixtures use signed 64-bit domain constraints where
specified, require nonnegative indexes, and restrict division examples
to nonnegative operands on valid paths. Python's negative indexing and
unbounded integers are not inherently bugs: they are a failure only if
the independently defined program contract requires a different outcome.
Rust uses immutable slices for explicit read-only contracts and mutable
slices for the one intentionally mutating program. The benchmarks do not
claim equivalent full static type systems or test all language-specific
features.

## Run

Use a prebuilt, identified Nutria executable, Python 3, Go, and Rust.
The runner uses only standard libraries, isolated temporary directories,
offline Go compilation, bounded concurrency, and per-process timeouts.

```sh
cd benchmarks/correctness
python3 -m unittest -v test_benchmark
python3 run.py --nutria /absolute/path/to/nutria \
  --nutria-label v0.45.0 --jobs 4 --out /tmp/nutria-baseline.json
python3 historical.py --nutria /absolute/path/to/nutria \
  --out /tmp/nutria-historical.json
python3 snapshot.py /tmp/nutria-baseline.json \
  --historical /tmp/nutria-historical.json --out /tmp/nutria-snapshot.json
```

Try only the controls with `--controls-only`, select scenarios with
`--only lookup checked_add`, or rerun just Nutria against a new checker
using `--languages nutria`. To inspect a specific emitted program:

```sh
python3 emit.py lookup nutria --variant upper_off_by_one
```

The default lanes are `nutria --check`, Python's native compile check
(not mypy), `go build`, and `rustc` in a debug-equivalent mode with
explicit overflow checks enabled. Python annotations are not claims of
static checking. Optional linters/type checkers belong in separate lanes.
Compiler/linker timing is deliberately not compared against check-only
timing across languages, and the recorded parallel timings are not a
controlled performance benchmark. A same-language before/after check
timing run can use `--jobs 1` and a fixed device.

## Outcomes and scoring

A control must pass every hand-specified witness before mutations are
scored. A rejected control is surfaced as a failed correctness gate,
not silently removed to improve scores.

For each mutant and language, record an exclusive outcome:

- **Static reject**: native checking/build fails before execution.
- **Static hygiene**: an incidental unused-variable compile error,
  reported separately from direct semantic checking.
- **Runtime contained**: nonzero execution diagnostic without successful
  wrong output on any tested witness.
- **Runtime budget**: execution step limit reached, reported separately.
- **Timeout**: external harness timeout, not a language safety guarantee.
- **Silent wrong**: any witness exits successfully with incorrect output
  or input state; this dominates another witness's runtime diagnostic.
- **No witness**: no fault observed in the tested inputs; not proof of
  correctness.
- **Tool error**: infrastructure failure; no credit.

To prevent counting static diagnostics as their own ground truth, only
admit a mutant to the cross-language denominator when at least one
implementation has independently witnessed wrong output, runtime failure,
or timeout, with no infrastructure error. Unconfirmed mutants remain in
the report and are excluded from the pinned denominator. Incidental
compile hygiene is not counted as direct semantic prevention.

New Nutria checker results can be compared using:

```sh
python3 compare.py baseline-v0.45.0.json /tmp/nutria-snapshot.json
```

The comparator verifies that corpus and runner digests match, keeps the
baseline's witnessed denominator fixed, and lists new static detections,
lost detections, bad controls and other outcome changes. The toolchain
and environment must also be held constant when claiming a causal
improvement; the snapshots record their exact versions. Proof coverage
is not claimed by this baseline and should be measured separately once
the checker has a proof-reporting interface. Avoid tuning this corpus
to the new checker; introduce new fixtures as a new version and keep
this baseline immutable.

## First baseline: Nutria v0.45.0

Apple M1, Go 1.27.4, Python 3.14.5, Rust 1.97.1 (overflow checks enabled).
30/30 correct controls passed in each language, zero false rejections.
All 840 program/language pairs were checked; 176/180 mutations had
independent witnesses, four were unconfirmed and were excluded.
No infrastructure errors.

| Language | Static | Hygiene | Runtime diagnostic | Step budget | Timeout | Silent wrong | No witness |
|---|---:|---:|---:|---:|---:|---:|---:|
| Nutria | 3 | 0 | 47 | 1 | 0 | 125 | 0 |
| Python | 0 | 0 | 19 | 0 | 1 | 153 | 3 |
| Go | 28 | 1 | 18 | 0 | 1 | 127 | 1 |
| Rust | 39 | 0 | 22 | 0 | 1 | 113 | 1 |

This is a measurement of the **fixed corpus**, not a general-purpose
ranking. Nutria, Go and Rust all statically catch zero of the 30 dynamic
index-bound mutations in these fixtures. Of the 28 confirmed arithmetic
mutations, Nutria and Rust contain six at runtime, Go and Python contain
two. The 28 confirmed domain-policy faults are silent in every language:
ordinary type checking cannot verify intent without additional contracts
or tests. Rust's 12 static rejections of forbidden input mutation show
the value of an explicit immutable input boundary.

The historical probes are separate: wrong arity, misspelled record field,
mixed literal operands and returning a closure fail Nutria's checker;
discarded Result is contained at runtime; the original inclusive-range
idiom on an empty list still executes backwards by documented design, so
its silent wrong outcome demonstrates the need for the half-open idiom
rather than a claim that the inclusive operator itself is broken.

The reproducible per-mutant data (including diagnostics and witnessed
failures) are saved in [baseline-v0.45.0.json](baseline-v0.45.0.json).
