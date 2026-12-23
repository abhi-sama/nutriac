# Experimental parallel collections

**Experimental, explicitly tagged source builds.** The temporary APIs
are not part of the released language specification or stable standard
library. They are not exported by the prebuilt downloads, Homebrew,
Go embedding, REPL or browser Playground. Automatic parallelism is not
enabled. APIs may change or be removed.

## Enable the experiment

With Go 1.21 or later:

```sh
git clone --branch v0.49.0 --depth 1 https://github.com/nutria-lang/nutriac.git
cd nutriac
go build -tags nutria_experimental_parallel -o nutria ./cmd/nutria
./nutria experiments/data-parallelism/main.nutria
```

## Example

```nutria
pkg main

import collections/list

fun Square(x: Int) Int {
    return x * x
}

fun Main() {
    let numbers = [1, 3, 2, 4]
    Println(list.Map(numbers, Square))
    Println(list.ParallelMap(numbers, Square))
}
```

Both print `[1, 9, 4, 16]`. The tagged build exposes these four temporary
functions: `list.Map(xs, f)`, `list.Filter(xs, p)` (sequential),
`list.ParallelMap(xs, f)` and `list.ParallelFilter(xs, p)` (parallel).
Filter predicates return a Bool. Results preserve input order and
the outer source list is read-only during mapping or filtering.

Parallel calls reject callbacks with external effects or unproven effects.
Inputs and map outputs must be scalar, and captures must be scalar or
a reviewed immutable compiled regex. Private collection mutation and
seeded random generation are permitted when proved private. Worker count
is runtime-managed; there is no public concurrency setting.
Nested parallel calls execute sequentially. In development builds following
v0.49.0, explicit parallel calls may also
execute sequentially when estimated work is too small or only one scheduler
slot is available. The same eligibility checks, runtime deny guards and
logical step accounting apply. Explicitly tagged JavaScript/WASM and WASI
script builds use the guarded sequential path; the distributed Playground
still does not expose these functions. A failing parallel execution
replays sequentially to preserve the first diagnostic, location and billed
steps. Shared credits bound successfully charged speculative work; a
replay may perform work again. Execution limits and capability rules still
apply. This is an experiment, not a production security boundary.

## Measurements

The [pinned benchmark report](../performance/data-parallel-experiment.md)
shows both wins and costs: on one M1, four-worker filtering of 100,000
synthetic log lines fell from 102.44 ms to 9.06 ms by using a compiled regex
capture, and dynamic scheduling improved skewed workloads. Small, cheap
callbacks can be slower in parallel. Measure your own workload;
the development runtime uses an internal, conservative work threshold rather than
assuming every explicit parallel request is faster with workers. Ordinary
Map and Filter remain sequential. No stable performance guarantee is provided.
