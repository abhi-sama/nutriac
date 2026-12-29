# PR #157 review hardening: corrected benchmark evidence

The original [stage 2 measurements](COMPILED-PROGRAM.md) and
[raw evidence](evidence/compiled-program/stage2/measurements.json) are
retained as historical results at signed revision
`dc902c9d977f3e5665bb233ef7aa995b9f2de727`. This rerun measures the
signed fixes at `57df6bb615b5a41ec97997d81db2bc99b7c5486b`
on the same M1, Go 1.27.4, CGO=0, GOMAXPROCS=1, with the same
14,538-byte matched source, checked fixtures and alternating five samples
per row. The only benchmark-method change: checked microbenchmark
outcomes are validated **at every iteration**, in blocks of at most 32
results retained until the timer stops. Validation runs outside timed
work, blocks are released, and timing resumes. This amortizes
timer/alloc-counter overhead and does not retain all b.N results.
Full-verification and process RSS harnesses are unchanged.

The old and new timing cohorts are not a controlled code-only A/B:
the changed measurement schedule can affect GC and timing. In
particular legacy FreshJSON single is ~24% slower in the new cohort
despite no change to the legacy implementation; do not attribute that
difference to a runtime regression or inflate claims about optimization.
Use the corrected *within-cohort* comparison. Warm typed allocation
counts and successful metered work remain unchanged.

## Review findings

- Required fields of directly or transitively exposed named record
  contracts cannot require Set or Timestamp, in either parameter or
  return position. Traversal is keyed by resolved record identity;
  required nominal cycles remain rejected by the ordinary checker.
  Valid host schemas and untyped/generic collections retain behavior.
- Before allocating argument, List, Tuple, Record and Dict backing
  storage in either direction, remaining budget must cover at least
  the immediate children's node charges (two per Dict entry).
  Reservation failure has the existing step-limit diagnostic and
  does not bill unconverted children. Successful exact-limit runs
  retain identical metering; no partial typed output on failure.
- Preserve logical module path with explicit replacement path in
  build descriptors. Effective replacement version/sum are reported
  together; unresolved local version/sum remain unknown.
- Bound entrypoint names before sorting; retain exact duplicate checks.
- Test explicit and omitted unlisted Main using the exact
  InvalidEmbedConfig diagnostic and no guest work.
- Verify every timed matched invocation, with bounded retained results.

## Time comparison: old historical → corrected (µs/op)

### Regular profile

| Work | Historical fresh JSON | Corrected fresh JSON | Historical warm JSON | Corrected warm JSON | Historical warm typed | Corrected warm typed |
|---|---:|---:|---:|---:|---:|---:|
| Single | 681.33 | 842.66 | 48.47 | 48.67 | 18.55 | 18.72 |
| Batch 64 | 3,574.04 | 3,654.05 | 2,779.17 | 2,875.28 | 989.14 | 1,008.67 |
| Full verifier | 1,948,587.17 | 1,949,339.67 | 1,327,433.75 | 1,332,927.17 | 499,045.71 | 504,893.00 |

| Work (corrected) | Fresh JSON B / allocs | Warm JSON B / allocs | Warm typed B / allocs |
|---|---:|---:|---:|
| Single | 1,510,631 / 9,421 | 28,387 / 408 | 10,704 / 171 |
| Batch 64 | 3,017,370 / 31,710 | 1,534,817 / 22,695 | 409,257 / 9,916 |
| Full verifier | 1,819,815,096 / 16,911,767 | 712,536,552 / 10,178,777 | 208,117,768 / 4,474,151 |

Corrected compile-only: 1,212.87 µs; cold single JSON/typed: 1,260.65/1,198.62 µs; cold batch 64 JSON/typed: 4.111/2.262 ms.

### Accelerated profile

| Work | Historical fresh JSON | Corrected fresh JSON | Historical warm JSON | Corrected warm JSON | Historical warm typed | Corrected warm typed |
|---|---:|---:|---:|---:|---:|---:|
| Single | 683.75 | 852.22 | 48.59 | 49.60 | 18.61 | 18.82 |
| Batch 64 | 3,543.80 | 3,661.65 | 2,781.50 | 2,875.39 | 991.43 | 1,006.15 |
| Full verifier | 1,958,846.71 | 1,966,889.58 | 1,329,258.04 | 1,333,481.67 | 504,572.33 | 503,909.12 |

| Work (corrected) | Fresh JSON B / allocs | Warm JSON B / allocs | Warm typed B / allocs |
|---|---:|---:|---:|
| Single | 1,510,615 / 9,421 | 28,387 / 408 | 10,704 / 171 |
| Batch 64 | 3,017,230 / 31,709 | 1,534,808 / 22,695 | 409,257 / 9,916 |
| Full verifier | 1,819,815,520 / 16,911,758 | 712,536,344 / 10,178,779 | 208,117,432 / 4,474,147 |

Corrected compile-only: 1,206.35 µs; cold single JSON/typed: 1,259.27/1,198.37 µs; cold batch 64 JSON/typed: 4.160/2.272 ms.

One-shot compilation still loses on a single checked transition; warm reuse and typed transport still win on every matched workload. Both profiles retain identical billed steps.

## Separate process high-water RSS

| Profile/work | Fresh JSON ms / peak MiB | Compiled JSON ms / peak MiB | Compiled typed ms / peak MiB |
|---|---:|---:|---:|
| regular, single1000 | 883.74 / 22.20 | 61.56 / 19.30 | 30.81 / 18.78 |
| regular, full | 2007.82 / 42.88 | 1349.75 / 30.67 | 514.25 / 31.14 |
| accelerated, single1000 | 866.61 / 22.42 | 60.97 / 19.27 | 31.55 / 18.75 |
| accelerated, full | 2012.13 / 27.80 | 1418.28 / 27.70 | 571.04 / 29.88 |


Repeated singles show lower sampled process high-water RSS; full typed
RSS is mixed (accelerated typed exceeds fresh and compiled JSON). RSS
includes retained metadata and GC high-water variation; no universal peak
memory reduction is claimed.

## Verification

Both tagged regular and accelerated full native suites, Go 1.21.13,
three repeated targeted race runs per profile, vet, real JS/WASM and
Wasmtime 52.0.1 WASI public API and selected compiler parity tests
passed on signed runtime fix `6c9ec67fa0292cbfad5807e30434e7641d3094e8`.
The additional return-only test at signed `57df6bb` passed both tagged
native profiles. The full matched verifier reconfirmed 28,315 outcomes,
747 batches, independent fixture results, and all 10 mutant trace
digests/replays; JSON single/batch guest steps remain 795/41,081,
typed total steps 639/32,978, full compiled JSON 15,743,827 and typed
12,131,651 (8,777,095 guest + 3,354,556 boundary).
All eight regular/accelerated release gates passed unchanged on the
signed runtime fix; the opt-in tag remains outside both release
profiles. No live provider calls were made.

[Corrected raw five-sample measurements](evidence/compiled-program/review-157/measurements.json),
[parity log](evidence/compiled-program/review-157/parity.log),
[test log](evidence/compiled-program/review-157/tests.log) and
[gate log](evidence/compiled-program/review-157/size.log).

## Follow-up patches

Reject host signatures declaring `mutation.local`, regardless of the
entry allowlist: only the guest analyzer can establish private local
mutation. Other host labels remain supported. The typed input converter
now meters and validates lookup-only record/enum labels without cloning
them; it retains canonical linked types/variants, not caller strings.
Actual string payloads and all guest→Go output strings remain detached.

Five alternating before/after samples (150ms each, same corrected
matched benchmark, Apple M1, Go 1.27.4, CGO=0, GOMAXPROCS=1), starting at
the signed `f81dd87`:

| Warm typed workload | Before → after time | Before → after B/op | Before → after allocs/op |
|---|---:|---:|---:|
| Regular single | 21.33 → 21.91 µs | 10,704 → 10,456 | 171 → 144 |
| Regular 64 | 1.145 → 1.107 ms | 409,257 → 392,696 | 9,916 → 8,188 |
| Accelerated single | 19.08 → 18.55 µs | 10,704 → 10,456 | 171 → 144 |
| Accelerated 64 | 1.032 → 1.002 ms | 409,256 → 392,696 | 9,916 → 8,188 |

The allocation reduction is consistent (27 fewer allocations per transition;
15.8% single, 17.4% batch64). The regular single timing was 2.7% slower,
so we make no blanket latency claim. Reproduce either profile with
`CGO_ENABLED=0 GOMAXPROCS=1 go test -tags nutria_experimental_prepared_program ./experiments/state-machine-verification -run '^$' -bench '^BenchmarkTypedProgram$/^Batch(1|64)$/^WarmTyped$' -benchmem -benchtime=150ms -count=5 -cpu=1`;
append the accelerated build tags for that profile. For a paired comparison
build both revisions' test binaries and alternate their invocation order.

Both profiles' tagged Program/CompiledProgram tests and targeted race
checks, Go 1.21 and vet passed. Exact policy parity (28,315 outcomes,
747 batches and ten mutant digests/replays) and total steps unchanged.

## Consolidated Medium hardening

Known signature-only host calls borrow guest arguments for escape analysis:
grants and providers only receive separate typed copies. Their declared
effects still propagate, and mutation of genuinely shared guest values
still requires the shared effect. Unknown call targets remain conservative.
Required nominal record contracts must fit the 32-level boundary at
compile time, with memoized minimum depth, including mandatory Tuple
children; optional generic collection contents are runtime-checked.
Outstanding sibling/ancestor reservations constrain both node and minimum
step capacity before backing allocation. A pathological nested 9,000 ×
9,000 list fails immediately after converting two nodes in either
direction, not after allocating a second wide backing array; no partial
output or billing for unperformed work. Host-effect propagation uses a
bounded FIFO with at most one pending entry per graph node.

Five alternating 150ms paired samples against `44a5065` using the same
validated benchmark and M1/Go 1.27.4/GOMAXPROCS=1/CGO=0:

| Profile/work | Before → after time | Before → after B/op | Allocations/op |
|---|---:|---:|---:|
| Regular compile | 1.442 → 1.502 ms | 1,659,067 → 1,659,066 | 10,160 |
| Regular single | 20.82 → 21.02 µs | 10,456 → 10,472 | 144 |
| Regular 64 | 1.089 → 1.113 ms | 392,696 → 392,712 | 8,188 |
| Accelerated compile | 1.322 → 1.322 ms | 1,659,131 → 1,659,131 | 10,161 |
| Accelerated single | 22.60 → 20.83 µs | 10,456 → 10,472 | 144 |
| Accelerated 64 | 1.017 → 1.020 ms | 392,697 → 392,712 | 8,188 |

No allocation-count change; the stricter boundary adds 16 bytes per
warm invocation. Mixed timings are not an optimization claim. Both
full tagged native profiles, targeted race checks, Go 1.21, vet,
JS/WASM and Wasmtime public API and selected compiler tests passed.
The matched verifier still agrees on all 28,315 outcomes, 747 batches,
ten mutant trace digests/replays, and exact successful metering
(JSON 15,743,827; typed 12,131,651 steps).
