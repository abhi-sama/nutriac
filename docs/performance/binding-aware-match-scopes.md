# Binding-aware match scopes (#151)

Base: `a24e16289b539f6f31324b9dc10b2c3b1d4834ac` (stage one, merged PR #152).
Candidate: selected typed and Result arms bind names directly into the
existing compact frame. Same eight live slots, guard/evaluation order,
step accounting and pinned workload sources. Regular build; no changes to
experimental storage or VM.

Apple M1, pinned Go 1.27.4, `CGO_ENABLED=0`, `GOMAXPROCS=1`. Five alternating
paired 250 ms samples of the final one-loop binding implementation; time
columns report separate medians and percentage reports median paired time
change. Allocation counts and bytes/op are Go benchmark metrics, not Nutria
logical step or retained-state budgets.

| Warm workload | Before | After | Paired time change | Allocations/op | Bytes/op | Billed steps/op |
|---|---:|---:|---:|---:|---:|---:|
| Mixed named match | 8.537 µs | 4.327 µs | −49.31% | 76 → 27 | 8,776 → 992 | 213 → 213 |
| Guarded typed arm | 381 ns | 114 ns | −70.35% | 6 → 0 | 696 → 0 | 9 → 9 |
| Prebuilt success Result | 228 ns | 63 ns | −71.73% | 4 → 0 | 360 → 0 | 4 → 4 |
| Prebuilt failure Result | 262 ns | 114 ns | −54.26% | 6 → 2 | 392 → 32 | 4 → 4 |
| Existing braced match fixture | 3.611 µs | 1.905 µs | −46.26% | 28 → 11 | 2,632 → 224 | 122 → 122 |
| Existing arrow match fixture | 3.606 µs | 1.880 µs | −46.99% | 28 → 11 | 2,632 → 224 | 122 → 122 |
| Stage-one binding-free match | 1.440 µs | 1.402 µs | −2.97% | 6 → 6 | 136 → 136 | 112 → 112 |
| Enum state machine | 1.719 ms | 1.663 ms | −2.69% | 6,657 → 6,657 | 244,816 → 244,816 | 96,585 → 96,585 |
| Tuple state machine | 1.656 ms | 1.606 ms | −2.84% | 6,657 → 6,657 | 244,816 → 244,816 | 101,825 → 101,825 |

The mixed workload mutates shared aggregates through named patterns, rejects
one guard, executes nested typed/Result arms, destructures a tuple, and uses
loop control. The checksum is 71. Every mixed, isolated and existing named
match pair improved. The isolated cases prebox values, including Result
failure/success, to measure arm dispatch rather than Result construction.
Two remaining failure allocations are for boxing its two error strings;
zero warmed allocations are required for the simple typed guard and success
Result in a native regression test. State-machine workloads continue to
perform 2,800 transitions with checksum 5520; unchanged allocations and steps
show their stage-one benefit is retained, not a new named-binding speedup.

| Cold or ordinary workload | Before | After | Paired time change | Allocations/op |
|---|---:|---:|---:|---:|
| Mixed match, complete Run | 260.660 µs | 242.749 µs | −7.16% | 2,626 → 2,524 |
| Stage-one fixture, complete Run | 237.066 µs | 219.402 µs | −7.35% | 2,175 → 2,150 |
| Wide enum match Check | 306.894 µs | 286.835 µs | −6.54% | 3,233 → 3,233 |
| Wide enum match Run | 318.342 µs | 297.349 µs | −6.01% | 3,248 → 3,248 |
| Parse Sales Report | 48.321 µs | 48.489 µs | +1.52% | 944 → 944 |
| Eval loop calls | 185.154 µs | 189.794 µs | +2.51% | 2,605 → 2,605 |
| Eval Fractal 128 | 1.510 ms | 1.542 ms | +1.99% | 266 → 266 |
| Eval Word Count 1001 | 332.310 µs | 327.080 µs | −0.59% | 35 → 35 |
| Eval Rank Rows 1024 | 3.693 ms | 3.676 ms | −0.44% | 6 → 6 |
| Run Sales Report | 215.683 µs | 203.265 µs | −4.99% | 1,255 → 1,247 |

Cold runs include loading, validation and execution. The original stage-one
fixture's complete run also invokes functions with named matches outside the
pinned warm Work function; that explains its cold allocation improvement.
Sales Report similarly exercises named Result arms and allocates 936 fewer
bytes per run. Ordinary non-match workload allocation counts and bytes are
unchanged. The initial broad run showed a small possible parse/loop/fractal timing
regression. Seven additional alternating 400 ms samples reduced the paired
parse and fractal differences to +0.75% and +0.50%; loop measurements remained
noisy (+2.07% paired median, one +28.8% outlier). Eleven further isolated
600 ms loop-call pairs gave 182.769 → 181.385 µs (−0.65% paired median), with
10 of 11 pairs faster. Together with unchanged allocations/bytes, there is
no convincing ordinary performance regression. This is local comparative
evidence, not a universal latency guarantee.

An initial two-loop arm implementation was 92 gzip bytes over the accelerated
ARM64 release-size cap in provisional builds. The final shared name loop
writes either compact slots or the existing map, removing the duplicate
helper rather than increasing the cap or optimizing unrelated code. Fixed
release-size budgets remain 7.8% regular and 9% accelerated.

Validation: native full suites (Go 1.27.4 and both CI versions, 1.21.13 and
1.26.2), exact accelerated tags, isolated typed-loop and numeric storage,
combined tail/VM/typed-loop/parallel/numeric profile, native docs consistency,
vet, race, JS/WASM and pinned Wasmtime 52.0.1. Both WASM modes also exercise
optional self-tail reentry. The new regression sweeps all step budget
boundaries of the fixture against a forced ordinary map evaluator and verifies
full diagnostic and result parity, aggregate identity, selected and rejected
guards, exact slot limits and released references.

Reproduction: copy the final `compiler/binding_aware_match_test.go` (which
contains the identical benchmark fixtures) into the base checkout. Build
`CGO_ENABLED=0 go test -c -o /path/to/compiler.test ./compiler` once in each
checkout; from the `compiler` directory alternate execution order for five
pairs:

```sh
GOMAXPROCS=1 /path/to/compiler.test -test.run='^$' \
  -test.bench='^(BenchmarkBindingAwareMatch|BenchmarkBindingAwareArm|BenchmarkBindingFreeMatch|BenchmarkCompactMatch|BenchmarkEnumStateMachine|BenchmarkTupleMatchStateMachine|BenchmarkEnumReturnMatchCold|BenchmarkNutria)$/(warm|cold|typedGuard|resultSuccess|resultFailure|eval|Enum|TupleMatch|Run|Check|ParseSalesReport|EvalLoopCalls|EvalFractal128|RunSalesReport|EvalWordCount1001|EvalRankRows1024)$' \
  -test.benchmem -test.benchtime=250ms
```
