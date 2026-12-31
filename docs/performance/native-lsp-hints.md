# Native API editor hints (#189)

The editor uses the same generated native API records as `nutria doc`; it
does not load a second catalog or execute guest code. Completion projects only
signature, description, arity, effects, grants, and curated examples rather
than decoding the structured return/failure contracts for each candidate.

## Apple M1, Go 1.27.4

Five interleaved paired samples (150 ms, one Go benchmark CPU), compared
with main at `6c203f8`. The regular checker and evaluator workloads use their
unchanged pinned fixtures. Times below are medians.

| Workload | Main | Native hints | Main / candidate allocs |
| --- | ---: | ---: | ---: |
| EvalLoopCalls | 175.51 µs | 176.69 µs | 2605 / 2605 |
| RunSalesReport | 195.35 µs | 195.82 µs | 1344 / 1344 |
| Check text_format | 61.90 µs | 62.41 µs | 434 / 434 |
| Check 500 pairs of native calls | 2735.56 µs | 2751.22 µs | 39705 / 39705 |
| Complete after `text.` | 50.51 µs | 111.10 µs | 224 / 332 |
| Complete after `text.Byte` | 46.10 µs | 48.23 µs | 219 / 224 |

The richer completion response incurs additional editor-only work: the
full-package request went from 28,600 to 39,992 allocated bytes; the
single-prefix request from 25,864 to 26,432 bytes. The ordinary checker and
evaluator have unchanged allocation counts and no material measured speed
regression. The initial complete-package projection via full descriptor
decoding allocated 53,784 bytes / 610 allocations; the final implementation
avoids decoding contracts and argument rules just for display.

Repeat from each checkout:

```sh
go test ./compiler -run '^$' \
  -bench 'BenchmarkNativeEditorCompletion|BenchmarkCheck83/(text_format|synthetic)$|BenchmarkNutria/(EvalLoopCalls|RunSalesReport)$' \
  -benchtime=150ms -count=5 -cpu=1
```

For the old checkout, copy only the new completion benchmark fixture. For
interleaved pairs, compile the test binaries separately and execute each
from its corresponding checkout's compiler directory.

## Release size

Go 1.27.4 stripped release builds, gzip BestCompression. No rebaseline.

| Target | Regular gzip bytes | Accelerated gzip bytes |
| --- | ---: | ---: |
| macOS AMD64 | 3,760,699 | 3,806,502 |
| macOS ARM64 | 3,472,339 | 3,514,573 |
| Linux AMD64 | 3,707,441 | 3,749,551 |
| Linux ARM64 | 3,357,328 | 3,394,727 |

The previous macOS ARM64 regular and accelerated sizes were 3,460,874
and 3,503,280 bytes respectively. The candidate adds 11,465 and 11,293
compressed bytes. The previous 8.0% regular and 9.3% accelerated caps failed. The maintainer
approved 8.4% regular and 9.7% accelerated on Dec 30, 2026, without changing
the original reviewed baselines. All eight targets pass the approved gates.
