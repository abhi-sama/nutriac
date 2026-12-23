# Collection transforms

Standard builds of this source provide four collection functions in
`collections/list`. They were an opt-in experiment in v0.49.0; this
reference describes the graduated implementation.

| Function | Callback | Execution |
| --- | --- | --- |
| `list.Map(xs, f)` | One input item; returns a storable value | Sequential |
| `list.Filter(xs, p)` | One input item; returns Bool | Sequential |
| `list.ParallelMap(xs, f)` | Provably pure, scalar input and output | Runtime-managed workers or guarded sequential |
| `list.ParallelFilter(xs, p)` | Provably pure, scalar input, Bool output | Runtime-managed workers or guarded sequential |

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

Both print `[1, 9, 4, 16]`. Results preserve input order, use independent
output list storage, and the outer source list is read-only during the
transform. A Filter returns the original selected values, not their
predicate results.

## Parallel eligibility and runtime behavior

Explicit parallel calls reject external or unproven callback effects.
Inputs and Map outputs must be scalar (Int, Float, Bool, String, enum
or null). Captures must be scalar or an approved immutable compiled
regex. Private collection mutation and seeded random generation are
permitted when proved private. An impure callback is rejected even
for an empty input or on a runtime that cannot launch workers.

Native script runs may execute callbacks in isolated workers; the
runtime chooses the count based on work and available scheduler slots.
Small or nested parallel requests and JavaScript/WASM and WASI scripts
use the same guarded sequential evaluator. Go embedding and REPL reject
explicit parallel requests. Ordinary Map and Filter remain available
as sequential transforms, with their usual runtime capability checks
and embedding cancellation.

When speculation fails, replay determines the first source-order
diagnostic, exact location and logical step charge. Isolation denials
remain fail-closed. Unused worker credits are returned; speculative work
may be repeated during replay. Resource limits and capability rules
still apply. This is not a production security boundary.

Eligible straight-line numeric callbacks with eight or more inputs may
use a typed scalar kernel. This changes implementation cost, not language
semantics. Ordinary range/list-loop specialization is still private
research and is not activated by these APIs.

Worker scheduling and plan eligibility are implementation details, not
public concurrency controls. Map and Filter never launch workers on
their own. No automatic parallelization is enabled.

## Measurements and research builds

See the [pinned experimental benchmark report](../performance/data-parallel-experiment.md)
for the earlier opt-in implementation, and
[ADR 0031](../adr/0031-parallel-crossover-and-platform-fallback.md)
for crossover, memory, and parity measurements. Performance depends on
input size, callback work, selection density and hardware.

The standard build uses no feature tags. The old
`nutria_experimental_parallel` tag still selects the regular collection
runtime. For isolated ordinary typed-loop research, the
`nutria_experimental_typed_loop` tag alone deliberately keeps collection
transforms out of that test profile; the historical combined-tag build
selects the regular collection runtime and leaves ordinary typed-loop
execution disabled.
