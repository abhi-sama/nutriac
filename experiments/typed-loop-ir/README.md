# Typed loop IR: experimental benchmark (2026-12-22)

The default collection runtime shares the scalar IR but does not enable ordinary typed-loop execution. The typed-loop-only build tag deliberately selects the isolated loop-research profile so existing differential tests and worker-accounting safeguards remain meaningful.

Base: v0.47.0 (4cec6f8), Apple M1 arm64, Go 1.27.4, Homebrew clang/LLVM 21.1.8.
Nothing is enabled in the default build. No syntax, dependencies, capabilities
or public APIs added. The private benchmark harness enables the experimental
path and compiles native code outside the language runtime.

## Design

Lower the actual Nutria AST for eligible ascending integer-range loops to one
typed IR. The range expression is still evaluated by the normal interpreter.
Guard each incoming local/parameter against its proven scalar slot type
(Int, Float, Bool); every assignment must preserve its type. Keep values
unboxed in a register file. Handle scalar literals, assignments, comparisons,
arithmetic and if/else. The same IR drives a Go instruction executor and a
native backend generated through C -> optimized LLVM IR -> shared library.
Clang is used only by the local test harness; no automatic JIT or subprocess
execution by a Nutria guest.

The original interpreter handles unsupported loops, changed types, cancellable
embedding contexts, parallel accounting, unsupported nesting, overflow,
division by zero and exhausted budgets. The speculative engine publishes
neither local writes nor billed steps on failure, then replays the original
loop. This preserves the exact first error and budget location without exposing
partial effects. It can repeat CPU work on errors; it does not duplicate
attributed steps. Native compilation is not enabled for cancellable contexts;
precise in-flight cancellation is an unresolved design requirement, not a
property of the native executor.

## Before this run vs newly added

Each workload runs the exact same Nutria program and arguments in all three
modes, 20,000 iterations. Source is loaded before measurement. Warm median
of three Go test benchmark samples (250ms each); first native compile/load
is separately measured. The old evaluator is the before-run baseline
(run with experimental mode disabled, same checkout). No claim about
full CLI speed, arbitrary programs, or the existing bytecode VM.

| Workload | Before: interpreter | New: Go IR | New: LLVM warm | Steps in every mode |
|---|---:|---:|---:|---:|
| Integer sum of squares | 2.143 ms | 0.378 ms (5.67x) | 0.0201 ms (106.8x) | 120,008 |
| Branch arithmetic | 3.991 ms | 0.756 ms (5.28x) | 0.0236 ms (169.0x) | 213,340 |
| Float recurrence | 3.618 ms | 0.456 ms (7.94x) | 0.0533 ms (67.8x) | 140,008 |

| Workload | Before allocations / bytes | New Go IR and LLVM allocations / bytes |
|---|---:|---:|
| Integer | 59,724 / 477,931 B | 4 / 2,208 B |
| Branch | 46,286 / 370,425 B | 4 / 2,208 B |
| Float | 99,747 / 798,116 B | 4 / 2,208 B |

LLVM compilation (emit optimized IR, link library, dlopen) took 396–402 ms
median and produced a 16,776-byte shared library for each loop. The cached
Go IR needs no external compiler. At these sizes, estimated break-even for
native compilation relative to the Go IR is 550–1,116 repeated invocations,
relative to the interpreter 102–188. This is an AOT-style experiment, not
measurement of LLVM ORC JIT latency. A real adaptive JIT/caching strategy
requires separate evidence and a process isolation/resource budget design.

Normalized stripped darwin/arm64 binaries (CGO_ENABLED=0, -trimpath,
-buildvcs=false, -ldflags='-s -w'; gzip -n -9):

| Build | Raw | gzip |
|---|---:|---:|
| Before | 7,902,706 | 3,311,786 |
| New default | 7,902,738 (+32) | 3,311,847 (+61) |
| New opt-in Go path | 7,936,690 (+33,984) | 3,321,396 (+9,610) |

These are normalized local measurements, not release archive size-gate
results. LLVM native libraries and the external compiler are not included
in the normal Nutria binary. The experimental branch is local only.

## Reproduce

```sh
export NUTRIA_LLVM_CLANG=/opt/homebrew/opt/llvm/bin/clang
go test -tags nutria_experimental_typed_loop ./compiler -run '^TestTypedLoop' -count=1 -v
go test -tags nutria_experimental_typed_loop ./compiler -run '^$' -bench '^BenchmarkTypedLoop' -benchmem -benchtime=250ms -count=3
go test ./...
go test -tags nutria_experimental_typed_loop ./...
go vet ./...
go vet -tags nutria_experimental_typed_loop ./...
```

Differential tests check exact values (including Float bits), steps, every
budget boundary for short input, overflow/division diagnostics, range extremes,
type guard failure, unsupported constructs and cancellation fallback.
See benchmark-m1.txt for raw samples.

## Next decision

The strongest immediate production candidate is unboxed typed execution:
it delivers substantial improvement without LLVM and without compilation
latency. Measure other eligible hot loops, including small cold runs, and
profile IR dispatch and register-frame allocation before adding instructions.
LLVM's warm gain is real on these kernels; wait for a JIT break-even and
conservative cancellation/accounting design before integrating it.


## Review follow-up (same pinned workloads, December 22)

Only successful specializations are cached. An incompatible first invocation
does not prevent a subsequent numeric invocation from lowering the same AST.
A successful cache entry remains monomorphic; other types use the interpreter.

Separating the Go and native register files removes the Go path's unnecessary
256 × 8-byte heap allocation. Escape analysis now reports that only the
register file in executeNativeTypedLoop moves to the heap. A warmed register-only
Go loop is checked with testing.AllocsPerRun and must allocate zero times.

| Workload | Before this run: Go IR warm | After review: Go IR warm | Before → after allocations | Before → after bytes |
|---|---:|---:|---:|---:|
| Integer sum | 0.378 ms | 0.374 ms | 4 → 3 | 2,208 → 160 |
| Branch arithmetic | 0.756 ms | 0.760 ms | 4 → 3 | 2,208 → 160 |
| Float recurrence | 0.456 ms | 0.454 ms | 4 → 3 | 2,208 → 160 |

The frame fix removes 2,048 heap bytes per invocation (92.75% fewer
allocated bytes on all three Go IR workloads). Timing changes are noise-sized.
Native execution retains 4 allocations and 2,208 B/op; exact billed steps
remain unchanged. Raw new samples: benchmark-review-m1.txt.

The Go differential suite is now buildable with CGO_ENABLED=0 and never
depends on native compilation. LLVM parity is tested separately with an
explicit Clang executable; when absent only the LLVM-specific tests skip.
CI explicitly runs the pure-Go suite and requires Clang for the native suite.

```sh
CGO_ENABLED=0 go test -tags nutria_experimental_typed_loop ./...
NUTRIA_LLVM_CLANG=clang CGO_ENABLED=1 go test -tags nutria_experimental_typed_loop ./compiler -run '^TestTypedLoopLLVM' -count=1
```
