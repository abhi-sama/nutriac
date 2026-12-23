# ADR 0031: Use a measured private crossover policy for explicit parallel calls

**Status:** Experimental (activation unchanged).

**Source:** [Issue #77](https://github.com/nutria-lang/nutriac/issues/77),
following [PR #78](https://github.com/nutria-lang/nutriac/pull/78) and
[PR #79](https://github.com/nutria-lang/nutriac/pull/79).

## Context

Per-item interpretation and typed kernels have very different cost. The
worker setup that benefits an expensive callback can dominate a short
scalar expression. An unrestricted sequential Map is not a fair
performance baseline for ParallelMap: the latter must still prove purity,
validate scalar inputs and enforce the worker deny guards even when serial.

## Decision

Keep Map/Filter sequential and explicit ParallelMap/ParallelFilter
experimental. Select worker count deterministically, with no sampling,
timing probes, public flags or changes to logical budget rules.

* Unknown callback cost: allow at most one worker per 64 input items.
* Typed Map: require at least 4,096 fixed callback logical steps per worker.
* Typed Filter: require at least 8,192 fixed callback logical steps per worker,
  reflecting the extra mask materialization and stable copy.
* Cap normal workers by the runtime scheduler slots, eight workers, and the
  relevant work threshold. Round the per-worker minimum items upward; avoid
  multiplying input size by callback cost. Fewer than two workers switches
  to serial execution.
* JavaScript/WASM, WASI and nested calls cannot start workers. The
  experimental script APIs on WASM use guarded serial execution, not an
  unrestricted Map. Embedded parallel calls remain denied; no new host
  adapter, REPL or public Playground authority is introduced.
* Internal positive worker-count overrides force workers for tests;
  a negative override forces guarded serial execution for measurement.
  These cannot override the WASM/nested restrictions.

Keep the existing effects, scalar/capture/output and runtime deny checks in
both paths. Even when serial, the explicit parallel request invokes the
same strict evaluator used for replay. The typed kernel still checks
fixed logical budget fit before speculation and uses strict replay for an
explicit parallel request if a guard fails.

## Calibration

Apple M1, Go 1.27.4, 2 and 4 scheduler slots, three repetitions with the
same preloaded inputs, warmed effect proof, per-call plan lowering and
default 1M step limit. Compare forced guarded serial against forced workers
on the same explicit API. Ratios below 1 mean workers are slower.

| Callback | Items | Two slots | Four slots |
|---|---:|---:|---:|
| Interpreted square | 128 | 0.85× | 0.74× |
| Interpreted branch | 128 | 1.31× | 1.49× |
| Interpreted square | 512 | 1.51× | 1.92× |
| Typed square | 512 | 0.77× | 0.72× |
| Typed square | 2,048 | 1.30× | 1.18× |
| Typed polynomial | 512 | 1.20× | 1.14× |
| Typed positive predicate | 2,048 | 1.01× | 0.87× |
| Typed positive predicate | 8,192 | 1.18× | 1.24× |
| Typed heavy predicate | 2,048 | 1.48× | 1.72× |

Ordinary callbacks have unknown dynamic cost; the 128-item crossover
trades a small cheap-callback cost for throughput on more expensive
callbacks. The typed thresholds are intentionally conservative around
marginal speedups and limit worker count by estimated work. The thresholds
are not universal constants or performance guarantees.

Against the previous unconditional worker dispatch, a three-pair final
policy sweep at four slots observed typed Map of 32 squares 8.6 → 1.5 µs
(paired 5.65×), typed Filter of 32 positives 9.9 → 1.7 µs (5.84×), and
typed Map of 512 polynomials 36.0 → 34.5 µs (1.05×). Small requests
avoid launching workers; expensive larger requests still dispatch workers.
All outputs and logical steps matched the oracle. A noisy broad sweep
initially suggested regressions on some large inputs. Five additional
alternating pairs at 32,768 items on four slots found paired speed ratios
of 0.989–1.066 across seven ordinary and typed callback cases (no
repeatable meaningful large-input regression). All four default binary
size gates passed; Darwin ARM64 3,396,944 bytes against the 3,397,787
limit. No size limit changes.

## Semantic validation

Run the same policy and oracle tests on native macOS ARM64, actual
JavaScript/WASM in Node 24.6.0 and actual WASI in Wasmtime 52.0.1. Verify
exact default and boundary budgets, first diagnostics from multiple bad
inputs, signed-zero float bits, source order, no accidental worker
activation on WASM, nested calls, native and private mutation callbacks,
runtime denial despite a deliberately corrupted proof, and cancellation
during a tagged embedded sequential Map. Embedded ParallelMap remains
denied. Native CLI/WASM script evaluation has no cooperative cancellation
context; the embedding cancellation contract is not widened.

CI runs native conformance and race tests, the same selective JS/WASM
suite, checks the default JS/WASM build has no experimental exports, and
cross-compiles WASI. Actual local WASI execution used a verified temporary
runtime with access only to a disposable fixture directory; CI currently
does not execute WASI. Raw benchmark fixtures and observations are
held separately from this implementation.

## Alternatives

* One input-size threshold for every callback: ignores the measured
  difference in dispatch and arithmetic cost.
* Dynamically race or sample callbacks: adds overhead and risks evaluating
  fallible predicates twice, changing first-diagnostic and budget semantics.
* Automatically parallelize ordinary Map/Filter: deferred; the explicit
  experiment is still opt-in.

## References

- [ADR 0011](0011-deterministic-data-parallelism.md)
- [ADR 0029](0029-typed-parallel-kernels.md)
- [ADR 0030](0030-exact-filter-result-allocation.md)
- `compiler/list_parallel.go`, `compiler/typed_transform.go`,
  `compiler/parallel_platform_test.go`, and `.github/workflows/nutria.yml`
