# #156 stage 1: checked reusable Main

Separate opt-in implementation of [#156](https://github.com/nutria-lang/nutriac/issues/156)
on merged #155 main `818fdb3e20e963bdda120f55d52997abc0830c2f`. The prior
exploration was signed on an independent local branch at
`8f108dfff6103305af5696d3e76fe1364013abf5` and remains distinct; its
link-only cold costs are not this implementation's cold costs.

This stage introduces a tagged Go `nutria.Compile(ctx, CompileOptions)`
and `Program.Run(ctx, ProgramRunOptions)`. Compile parses once, uses the
existing **full static binding checker**, then finalizes execution linking
on the parsed snapshot. No checker bypass in preparation. That requires
two validation passes today because check mode intentionally does not
produce runtime plans or lower enum expressions. Run accepts no source,
starts a fresh isolated machine, and executes ordinary Main. Legacy
`nutria.Run` and normal release profiles are unchanged.

Host declarations at Compile are distinct signature-only types; no Go
callback or grant is a field of a compile declaration. The existing
schema validator checks nested record/list types against inert callbacks,
then discards placeholders and replaces native dispatch entries with
path/name slots before linking. Each Run binds trusted callbacks and
grants by exact compiled key, using the same canonical record identities.
Unknown keys are config errors; missing known callback or grant denies
when invoked, without calling either provider or predicate, not at setup.
No capability is inferred from a signature/effect declaration.

Run owns all mutable frames/values, argument snapshot, context, clock,
writer, FS/network adapters, host budgets and counters. Return stats even
on errors, including steps, host calls and actual written bytes. Zero
MaxSteps preserves the existing safe default; positive maximum bounded
by the existing hard limit. No independent physical Go heap limit is
claimed; the interpreter's existing step/allocation-related bounds apply.
Stage 2 adds explicit typed input/output boundary budgets, named entries,
detached descriptors and compile allowlist enforcement.

## Measurements

Apple M1, Go 1.27.4, CGO off, GOMAXPROCS=1, five alternating samples,
same current hardened #125 source, oracle inputs, effect inspection
outside timed work, strict wire framing and validation. Both legacy and
compiled use the same transport. Full verifier includes 28,315 outputs
and 747 batches. Baseline legacy Run skips full checker in fresh
execution; this comparison deliberately includes true checking at
Compile and shows its extra cold cost.

| Regular | Fresh | Cold Compile+Run | Warm compiled | Warm allocated B / allocations |
|---|---:|---:|---:|---:|
| Compile only (check+link) | — | 1.122 ms | — | 1,577,113 / 9,396 |
| Wire single | 912.98 µs | 1,104.99 µs | 45.78 µs | 26,874 / 396 |
| Wire batch 64 | 3.698 ms | 3.918 ms | 2.680 ms | 1,528,968 / 22,609 |
| Nested 2-call host | 34.78 µs | 45.62 µs | 4.23 µs | 8,096 / 77 |
| Full verifier | 2.053 s | — | 1.289 s | 710,518,800 / 10,163,321 |

Fresh allocation counts/bytes: 9,177/1,487,576 (single);
31,392/2,989,854 (64); 644/51,370 (host);
16,722,948/1,801,660,528 (full). Warm compiled single ~19.94×, 64 ~1.38×,
host ~8.22×, full ~1.59×. Actual check+link makes cold calls slower.
Use legacy Run for one-shot workloads. Full verifier has 60.6% fewer
cumulative allocated bytes, not a guarantee of reduced peak memory.

Accelerated build: same reference embedding path (no VM), single
920.74 → 45.83 µs, 64 3.684 → 2.686 ms, nested host 34.78 → 4.25 µs,
full 2.052 → 1.291 s. Cold single 1,095.56 µs, compile alone 1.169 ms.
Full RSS and matched typed transport results follow in stage 2.

## Correctness

- Actual checker rejects proven bad calls, invalid sources and missing Main.
  Exact output and fatal diagnostic parity with legacy for runnable sources.
- Signature-only snapshot; A allowed, B denied, C allowed, concurrent
  callback overlap, fresh context/writer, independent host argument and result
  copies, mutated declarations after Compile, invalid nested provider
  result, unknown key setup failure, known unbound call denial, unused denied
  branch succeeds, direct cached/first-class/closure host calls and fresh quotas.
- Eight historical matched fixture paths exact stdout and billed steps,
  host fixture 95 steps; step limits, cancellation before compile/run and
  inside a grant, FS/clock isolation and mutable guest state exercised.
- Current full verifier exact match on every report field except name/time:
  28,315 outcomes, 747 batches, 512 reached states, 14,976 declared pairs,
  27 independent fixtures. All ten mutants fail with same independent Go
  digests and replayed counterexamples. Three repeated race runs pass.

[Paired samples](evidence/compiled-program/stage1/measurements.json),
[compiler parity](evidence/compiled-program/stage1/parity.txt),
[race](evidence/compiled-program/stage1/race.txt).
Reproduce with `python3 experiments/state-machine-verification/program-stage1-benchmark.py`
and `CGO_ENABLED=0 go test -tags nutria_experimental_prepared_program ./experiments/state-machine-verification -run '^TestCompiledVerificationParity$' -v`.

The code is experimental and tag-only; the final candidate will retain the
agreed named-entry/typed-boundary design without changing either size cap.
