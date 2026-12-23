# ADR 0032: Graduate explicit collection transforms

**Status:** Proposed (graduation branch).

**Source:** [Issue #77](https://github.com/nutria-lang/nutriac/issues/77);
[#78](https://github.com/nutria-lang/nutriac/pull/78),
[#79](https://github.com/nutria-lang/nutriac/pull/79), and
[#80](https://github.com/nutria-lang/nutriac/pull/80) established the
typed kernels, exact Filter allocation, crossover and platform parity.

## Decision

Expose four regular functions in the default compiler and runtime:
`list.Map`, `list.Filter`, `list.ParallelMap` and `list.ParallelFilter`.
Ordinary Map and Filter remain sequential. Explicit parallel calls retain
the effect proof, scalar and immutable-capture restrictions, source-list
protection, ordered results and guarded serial replay. Worker scheduling
remains runtime-managed; small/nested requests and WASM scripts use guarded
serial execution. Explicit parallel requests remain denied in Go embedding
and REPL; ordinary sequential callbacks preserve embedding cancellation.

The shared pure-Go scalar IR and typed collection kernels compile in the
default build. Eligible script callbacks specialize automatically at
eight or more inputs. This is not automatic parallelization. A private
test control can disable specialization for differential checks; unrelated
typed range/list-loop execution remains gated by the existing research tag
and a separate private mode. The historical typed-loop-only tag selects
the isolated loop test profile without collection transforms, preserving
its previous guard and test methodology; the old parallel tag and combined
tags continue to select the regular collection runtime.

The reviewed fixed compressed-size tolerance increases from 6% to 7%,
without changing any of the four baseline values or linker settings.

## Why

The three merged PRs and their review fixes established deterministic output,
first-diagnostic and exact step parity on native Linux/macOS, JS/WASM and
actual Wasmtime WASI. Sparse Filter no longer retains the source-sized
backing, small transforms avoid unnecessary worker start and typed-plan
construction, and mixed-kind scalar validation does not speculate a typed
kernel. Graduating these explicit APIs does not require enabling the
separate typed-loop execution experiment or an LLVM runtime dependency.

The initial release-profile assessment on signed main 4f72dea found:

| ARM64 macOS profile | Compressed bytes |
| --- | ---: |
| Original default | 3,396,936 |
| Interpreted parallel tag | 3,411,922 |
| Prototype typed-enabled collections | 3,428,735 |

Both enabled candidates exceeded the old 6% limit. The executable-only
increase of approximately 32 KB (less than 1% over current main) was
accepted for the typed collection functionality. Initial no-tag graduation
build with the same pinned toolchain passed all four 7% gates:
Darwin ARM64 3,429,190 (limit 3,429,842), Darwin AMD64 3,721,253,
Linux AMD64 3,669,471, Linux ARM64 3,315,696. The Darwin ARM64 margin
is narrow, so do not adjust the baseline or relax the gate further.
A separate build probe showed that omitting bundled HTTP/2 would save
about 154 KB on Darwin ARM64, but retain it for future use; this decision
does not change the HTTPS transport or release build flags.

A worker-only call guard avoids unnecessary purity-check dispatch in
ordinary scripts. Five alternating M1 benchmark pairs after this change
showed approximately 2% overhead in the function-call loop, 4% in word
count and 1.5% in the fractal example, with identical allocations. The
initial end-to-end CLI measurements (Hello World, GCD, state machine,
fractal and sales report) were stable within 1%.

## Validation

Default source builds must expose the same functions in checker, editor
completion and runtime. Embedding and REPL must not acquire worker or
host-adapter authority; WASM must not spawn workers. The default build's
shared IR must not activate ordinary range/list loops. CI exercises the
full native suite, default race checks, JS/WASM and pinned Wasmtime WASI
parity, and the isolated ordinary typed-loop and LLVM research tests.

## References

[ADR 0011](0011-deterministic-data-parallelism.md),
[ADR 0015](0015-fixed-release-size-gate.md),
[ADR 0029](0029-typed-parallel-kernels.md),
[ADR 0030](0030-exact-filter-result-allocation.md),
[ADR 0031](0031-parallel-crossover-and-platform-fallback.md).
