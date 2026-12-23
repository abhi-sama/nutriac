# ADR 0031: Use a measured private crossover policy for explicit parallel calls

**Status:** Accepted (v0.50.0, PR #89); graduated from the earlier experimental profile. The historical experiment decisions below are preserved; see [ADR 0032](0032-graduate-collection-transforms.md) for current activation.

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
same strict evaluator used for replay. The typed kernel checks fixed
logical budget fit before speculation and goes directly to the guarded
sequential evaluator if the known cost cannot fit. This avoids a second
speculative interpreted parallel pass. Runtime worker isolation denials
join guest diagnostic failures in ordered guarded replay: neither can
mask an earlier failure. Only internal, unexpected panics propagate
directly.

During existing scalar preflight, privately enabled typed parallel calls
collect the homogeneous Int/Float kind without an additional list scan.
A kind mismatch excludes the typed path but does not stop validation of
the remaining inputs. Per-element typed guards remain in place for
numeric values such as nonfinite floats; no language semantics change.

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

## Review hardening and tiny-list calibration

Reproduced a known 47-of-48-step budget launching interpreted workers and
discarding 39 speculative steps before replay. The new direct guard skips
both the workers and discarded work, preserving the exact diagnosis and
charge. A later worker isolation denial could also hide an earlier
division-by-zero (2 charged steps instead of 11); both now route through
source-order guarded replay. Regression tests exercise both orders, exact
budget fit and shortfall, and non-scalar input after a kind mismatch.

Five alternating pairs on the M1, same default budget, 4 scheduler slots,
comparing the original #80 head against the final numeric-prefix validation:

| Typed parallel case | Before | After | Median paired gain |
|---|---:|---:|---:|
| Identity, 8,192 Ints with final Float | 823.9 µs | 249.1 µs | 3.29× |
| Identity, 32,768 Ints with final Float | 3,303.1 µs | 1,283.1 µs | 2.58× |
| Square, 32,768 homogeneous Ints | 489.3 µs | 439.1 µs | 1.21× |
| Positive predicate, 32,768 homogeneous Ints | 433.1 µs | 393.3 µs | 1.19× |

Both mixed cases went from one typed replay to zero. Homogeneous cases
continued to specialize; output and logical steps remained identical.

A separate three-repetition sweep on the final candidate compared full
callback evaluation, including per-call planning, against interpreted
dispatch. Selected sequential medians in microseconds:

| Items | Square ordinary → typed | Positive Filter ordinary → typed | Polynomial ordinary → typed |
|---|---:|---:|---:|
| 1 | 0.18 → 0.85 | 0.23 → 0.91 | 0.76 → 2.35 |
| 2 | 0.32 → 0.85 | 0.32 → 0.94 | 1.22 → 2.37 |
| 4 | 0.56 → 0.87 | 0.58 → 0.97 | 2.67 → 3.16 |
| 8 | 1.08 → 0.96 | 1.08 → 0.99 | 10.58 → 6.32 |
| 16 | 2.10 → 1.08 | 2.07 → 1.09 | 12.41 → 4.20 |
| 32 | 4.45 → 1.46 | 4.05 → 1.30 | 22.11 → 5.11 |

The explicit parallel API with serial scheduling shows the same qualitative
break-even: planning loses at 1–4 items, begins paying off at 8, and wins
clearly by 16. Choose an eight-item minimum rather than a plan cache.
Both sequential and explicit parallel calls skip typed planning below
eight items; parallel scalar validation still runs, without the unnecessary
numeric-kind proof. The worker selection and API availability are unchanged.

Three alternating pairs after applying the minimum confirmed the expected
allocation and latency savings. On explicit square Map, one item dropped
from 0.92 to 0.29 µs and 1,576 to 64 B/op; four items dropped from 0.95 to
0.80 µs and 1,624 to 112 B/op. Eight and sixteen items retained the typed
path with approximately unchanged timing and allocations. All three
callback types were checked across lengths 0–10 for identical values and
logical charges and exact specialization eligibility.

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

CI runs native conformance and race tests and the expanded parallel
collection suite on actual JavaScript/WASM and WASI, including legacy
parity, sparse Filter, typed transform, and the new review regressions.
It also checks that default JS/WASM builds do not export the experiment.
Forced-worker test assertions expect no launches on WASM, but all output,
step, diagnostic, and alias checks remain. The CI WASI runtime is the
official Wasmtime 52.0.1 release pinned by SHA-256, with only a disposable
fixture directory exposed. Raw benchmark fixtures and observations are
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
