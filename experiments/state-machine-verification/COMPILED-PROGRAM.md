# #156: checked, immutable Go embedding program (experimental)

**Opt-in only.** See [issue #156](https://github.com/nutria-lang/nutriac/issues/156),
[ADR 0052](../../docs/adr/0052-immutable-compiled-programs.md), and the
[signed stage 1 evidence](COMPILED-PROGRAM-STAGE1.md). Stage 2 extends stage 1
with named-only typed execution (historical stage 1 signed revision `95296c68551be1decbb6fd81a1bd4d6309b690a0`), detached descriptors and restricted
entry effects. It does not change legacy Run, the ordinary/accelerated
release profiles, language syntax, or the permanent policy benchmark.

## Go API

Build Go hosts explicitly with `-tags nutria_experimental_prepared_program`.
For example, this source needs no Main:

```nutria
pkg main
import core/result

record Counter { value: Int }

fun Step(state: Counter) Result {
    if state.value < 0 {
        return result.Failure("invalid_count", "negative counter")
    }
    return result.Success(Counter {value: state.value + 1})
}
```

```go
program, err := nutria.Compile(ctx, nutria.CompileOptions{
    Source: source,
    Entrypoints: []string{"Step"},
    AllowedEffects: []string{}, // known pure entries only
})
if err != nil {
    return err
}
descriptor := program.Descriptor()
result, err := program.Run(ctx, nutria.ProgramRunOptions{
    Entry: "Step",
    Inputs: []any{nutria.ProgramRecord{
        Type: "main.Counter",
        Fields: map[string]any{"value": int64(41)},
    }},
    MaxSteps: 10000,
})
// result.Value is a detached nutria.ProgramResultValue.
// A Failure is ordinary data, not a Go error.
// Stats reports actual consumed steps even on fatal error.
```

The program may be invoked concurrently. Retain it using ordinary Go
references; discard the last reference when no longer needed. Each Run
gets fresh runtime state, counters, output, context, adapters, host grants
and host bindings. No global cache, program serialization, package
discovery, automatic VM use or physical heap guarantee.

With no entry list, ordinary Main must exist. Explicit lists allow Main
alongside named entries, or named-only sources. An empty Run.Entry defaults
to Main only if allowed; explicit names are exact, up to 128 entries, no
duplicates. Named entries require all parameter contracts and a return
contract; the Go caller cannot invoke unlisted helpers. Main accepts
Args/stdout as before, no typed Inputs or returned value. The experimental
Run options cannot supply replacement source. Compile uses the actual
ordinary checker **and** finalizes execution linking over the parsed
snapshot. It is not a bypass of preflight checks. Compile checks cancellation before and between these bounded stages; the execution context and budget are independent. All named function
bodies still receive the existing checker even if not listed.

### Types, detached data and billing

| Go boundary | Nutria data |
|---|---|
| `int64`, finite `float64`, `bool`, valid UTF-8 `string`, nil | Int, Float, Bool, String, null |
| `[]any` | List; a typed nil slice is an empty List, not null |
| `ProgramRecord{Type, Fields map[string]any}` | Nominal Record with exact canonical type and all declared fields |
| `ProgramEnum{Type, Variant}` | Exact nominal enum variant |
| `ProgramTuple{Items []any}` | Tuple (ordered, at least two slots, distinct from List) |
| `ProgramResultValue{OK, Value, Code, Message}` | Success payload, or Failure code/message; never both |
| `ProgramDict{Entries []ProgramDictEntry}` | Dict in insertion order; distinct String/Int/Bool keys, no duplicates |

Read exact canonical names/field contracts from Descriptor. For example
`main.Counter` and `host/catalog.Box` are distinct nominal labels. Declared
nested host record/List shapes are validated recursively. A Go wrapper is
ordinary validated data, not an authority/provenance token. Ordinary
script-created Result codes retain their rules; a native host Failure
may carry its existing bounded host-code grammar. Set, ranges, timestamps,
compiled regexes, generators, streams, closures, arbitrary Go maps,
pointers/handles and unsupported numeric types are not this boundary.
Direct Set/Timestamp named contracts and required nominal record fields of
those kinds (including transitively nested fields) are rejected at Compile.
Untyped and generic collection contents remain checked during conversion. The existing
language has Result return contracts but no Result parameter contract;
nested Results in other containers are representable, with no new type
syntax introduced.

Both boundary directions copy data trees, including UTF-8 payload strings.
Transient input nominal labels refer to canonical prepared schema and are
validated and metered without a temporary copy.
Shared Go container aliases expand to detached copies; ordinary alias
operations within the resulting guest run still behave normally. No
mutable object is retained after a call. Callers must not concurrently
mutate input containers or options maps/slices during conversion.

The cumulative input **plus** output boundary limit is **16,384 value
nodes** (each scalar or container), **1,048,576 text bytes** including
nominal labels, field names, and Result codes/messages, and **32 value
levels** including the root. Bounds are checked before container allocation
or text copy; the minimum future child-node step charges must also fit
before container backing allocation. Rejected reservations do not bill
unperformed conversions; cycles are rejected (not silently truncated). Each node
charges one step and each text value charges ceil(bytes/16) additional
steps. Boundary steps are included in `Stats.Steps` and separately reported
in `BoundarySteps`; `GuestSteps` is the rest, including existing guest
native-operation and host call metering. Input/output nodes and text
bytes report actual consumed boundary work, not total Go heap allocation.
MaxSteps=0 uses 1,000,000 safe default; a positive value may not exceed
10,000,000. Each run and each host boundary budget is fresh. The existing
guest runtime caps are unchanged, and no actual heap budget is promised.

Wrong kind/arity, malformed or cyclic host input, and missing nominal
types fail before policy code executes. Input boundary diagnostics refer
to the declared parameter; invalid output refers to the return declaration.
Existing contract/fatal codes and runtime diagnostics are preserved. A
fatal during output conversion returns nil typed Value and actual stats.
**Earlier host effects or writes are not rolled back**, and the runtime
does not retry a provider automatically.

### Host declarations and effects

`CompileOptions.HostModules` takes `ProgramHostModule` and
`ProgramHostFunction` declaration types, without callback/grant fields.
Each invocation supplies `HostBindings map[string]HostCallback` and
`HostGrants map[string]HostGrant` under exact module/function keys (for
example `host/catalog.Read`). Callbacks and grants are independent,
trusted per-run Go functions. Unknown keys are configuration errors.
Missing known callback/grant denies only when the guest calls it;
an unused denied branch does not block execution. The canonical linked
host type graph is immutable; native slots resolve a fresh run binding,
including cached direct calls, first-class function values and closures.
Registration and effect metadata grant no authority. Existing argument
copying (separate grant and provider copies), result validation, host
payload budgets, 16 default/128 hard call caps and cooperative context
cancellation stay in force.

The existing language has no new effect-annotation syntax in this pilot.
The ordinary parameter/return contracts and checker are enforced, and
the existing conservative effect analyzer reports transitive effects
including declared host labels. Nil AllowedEffects is unrestricted
static effect checking; nonnil empty permits existing pure/private-local
mutation work, with MayFail separate. A nonempty allowlist adds exact
effect labels. Unknown or disallowed effects fail closed when restricted.
Guest mutation.shared remains conservative even when a particular Run
receives detached host copies. Effects are static declarations/inference,
not a runtime permission proof or attestation.

`Program.Descriptor()` returns a detached schema-versioned object with
entry contracts, nominal schemas, effects, host signatures and exact
source SHA-256. The program SHA-256 is over compact encoding/json of the
descriptor with its ProgramSHA256 field empty; source digest, canonical
entry/schema/effect order, allowlist (including nil vs empty), and
reported compiler/build identity are included. Module version/sum and
compiler repository revision are explicit unknown when not available
in Go build metadata; never substitute the Go host application's own
revision for the compiler's. When the compiler is a replaced dependency,
`Module` remains the logical import module; `ReplacementModule` identifies
the replacement whose version and sum are reported (unknown for local
replacements without version or sum). Feature flags and Go version/platform are
reported. The digest binds those reported data, not a security receipt,
permission, proof of correctness or detached binary attestation.

## Matched current #125 policy experiment

**Historical stage 2 cohort.** PR #157 review tightened the timed outcome
validation schedule. See the [corrected five-sample rerun](COMPILED-PROGRAM-REVIEW-157.md); use that cohort for current results. The original results below and raw evidence are preserved.

Apple M1, Go 1.27.4, CGO disabled, GOMAXPROCS=1. Both profiles include the
prepared-program tag; the accelerated build still uses the reference
embedded evaluator. Five alternating timing samples per row: 100ms
ordinary rows and one complete verification per full row. Raw output
and samples are retained. Source is the **same 14,538-byte snapshot**
for all matched paths (SHA-256
`9460525d1ade284f7d1322b8175437485606c55e522aaeeafa3a5f6cfbac0092`).
It contains current #125 hardened Step and TransitionInvariant, one
shared CheckedStep returning a typed outcome, a CheckedBatch loop, and
Main that calls CheckedStep then encodes/prints the same checked fields.
Typed entries call CheckedStep/Batch, not a raw transition alone. Direct
Step is separately tested as a Result with the independent fixtures.

| Path | Transport included in timing |
|---|---|
| Fresh JSON | Same source, legacy fresh Run; Go JSON marshal, guest decode, CheckedStep + invariant, guest encode/print, hardened Go framing/strict response validation |
| Compiled JSON | Same exact source and JSON work, compiled Main, fresh machine |
| Compiled typed | Same checked transition/invariant, Go typed input materialization, metered detached value conversion, typed batch wrapper, exact typed outcome shape validation |
| Full verifier | Same independent Go verifier, every accepted/rejected outcome, digest and consistency check, actual 747 batches |

Identical fixture/case sequence, bounds and independent expected outcomes.
The shared transition wrapper differs from the original #125 JSON wrapper
in transport plumbing; therefore original #125 rows are retained as separate
controls, not subtracted across different source lengths or wrappers.
The verifier's independent effect inspection is performed once outside measured
microbenchmark rows for every path, included in separate process tests.
Compile itself **does** perform full checking plus execution linking and
effect descriptor generation.

### Regular profile (medians)

| Work | Fresh JSON | Cold compile + JSON | Warm JSON | Cold compile + typed | Warm typed |
|---|---:|---:|---:|---:|---:|
| Compile only | — | 1.209 ms | — | same | — |
| Single checked transition | 681.33 µs | 1,256.10 µs | 48.47 µs | 1,196.17 µs | 18.55 µs |
| Checked batch 64 | 3.574 ms | 4.027 ms | 2.779 ms | 2.265 ms | 0.989 ms |
| Full verifier, 28,315 outcomes | 1.949 s | — | 1.327 s | — | 0.499 s |

Repeated single typed calls are ~36.7× faster than matched legacy fresh
JSON, ~2.61× faster than compiled JSON. Typed batch64 is ~3.61× vs fresh,
~2.81× vs compiled JSON. Full typed verifier ~3.90× vs fresh, ~2.66×
vs compiled JSON. Paired warm typed samples were faster than fresh in all
five samples for every workload (median elapsed reductions 97.27%,
72.07%, 74.36%). These are measured checked end-to-end results, not raw
Step compared with verification.

One-shot single **cold compile is slower**, especially because of full
static checking and descriptor generation. Cold typed batch64 wins
despite checking because transport work is lower. Avoid claiming arbitrary
cold speedup or caching everything automatically.

| Work | Fresh JSON allocated B / allocs | Warm JSON B / allocs | Warm typed B / allocs |
|---|---:|---:|---:|
| Single | 1,510,612 / 9,421 | 28,387 / 408 | 10,704 / 171 |
| 64 | 3,017,197 / 31,708 | 1,534,798 / 22,695 | 409,256 / 9,916 |
| Full verifier | 1,819,815,080 / 16,911,754 | 712,537,104 / 10,178,784 | 208,117,576 / 4,474,151 |

The full verifier allocates ~88.6% fewer cumulative bytes versus matched
fresh and ~70.8% fewer versus warm JSON. These are allocation traffic,
**not** peak memory.

### Accelerated build

| Work | Fresh JSON | Warm JSON | Warm typed |
|---|---:|---:|---:|
| Single | 683.76 µs | 48.59 µs | 18.62 µs |
| 64 | 3.544 ms | 2.782 ms | 0.991 ms |
| Full verifier | 1.959 s | 1.329 s | 0.505 s |

Cold compile only 1.207 ms, cold single typed 1.193 ms, cold batch64 typed
2.313 ms; allocation counts essentially identical to regular. All five
paired warm JSON and typed samples improved over fresh across all matched
workloads. The gain is reuse and transport, **not**
VM/Typed IR graduation.

### Exact billed work and original controls

| Matched checked work | Legacy/compiled JSON steps (guest) | Typed guest steps | Typed boundary steps | Typed total |
|---|---:|---:|---:|---:|
| Single | 795 | 517 | 122 | 639 |
| 64 | 41,081 | 25,467 | 7,511 | 32,978 |
| Full verifier | 15,743,827 (compiled JSON) | 8,777,095 | 3,354,556 | 12,131,651 |

The compiler fixture directly measures fresh legacy execution against
compiled Main for 1/64, identical stdout (460/26,213 bytes) and billed steps.
Full compiled JSON and typed report totals directly; legacy Go API does
not expose stats and full fresh step total is not independently instrumented.
The full typed boundary consumes 510,417 input and 595,362 output nodes,
11,099,196 input and 9,990,165 output text bytes across separate bounded
runs, no stdout; JSON emits 11,683,734 bytes across the same verifier
batches. These are real transport/wrapper differences, not a reduced policy
or a raised budget.

Original #125 hardened JSON model/wire controls: regular single
952.83→46.26 µs fresh→compiled, 64 3.744→2.690 ms; accelerated
937.62→46.46 µs and 3.747→2.703 ms. Do not interpret the different matched
source's fresh timing as an optimization of #125. Nested two-call fake
host roundtrip regular 34.88→4.42 µs (644→78 allocs; 51,370→8,192 B)
and accelerated 34.75→4.39 µs. Cold compile+host 62.61 µs regular.
No real external providers or services were invoked.

### Separate process high-water RSS

Five alternating separate test-binary invocations per mode/workload.
Includes process startup, effect inspection and one Compile only in the
compiled modes. Peak RSS is process high water, not live heap; these
runs include validation of 1000 single outcomes or the full verifier.

| Profile/work | Fresh JSON ms / peak MiB | Compiled JSON ms / peak MiB | Compiled typed ms / peak MiB |
|---|---:|---:|---:|
| Regular, 1000 singles | 846.03 / 22.06 | 60.24 / 19.44 | 30.47 / 18.58 |
| Accelerated, 1000 singles | 846.48 / 21.95 | 60.37 / 19.39 | 30.57 / 18.70 |
| Regular, full verifier | 1959.59 / 31.31 | 1337.05 / 29.03 | 514.78 / 25.83 |
| Accelerated, full verifier | 1961.89 / 49.95 | 1341.38 / 28.42 | 512.17 / 29.00 |

Single-call repeated workload reduces sampled RSS in both profiles. Final
full verifier RSS is lower than fresh in both profiles; accelerated typed
is slightly higher than compiled JSON. The earlier provisional run before
the final tuple-shape check already showed mixed full-verifier RSS (e.g.
accelerated fresh 28.06 MiB, typed 31.19 MiB). Retained metadata, GC
scheduling and high-water variation prevent asserting a universal peak-
memory reduction; the cumulative allocation improvement is robust.

## Correctness and release scope

- Actual checker, exact allowlist and named-only source; private functions
  not exposed, Main only when permitted, exact typed arguments before
  guest body. Unsupported kinds, cycles, duplicate Dict keys, malformed
  Results, invalid nominal/host nested fields, null, empty/singleton Tuple rejection, tuple/Result nesting,
  at/below/above cumulative node/byte/depth and output step budgets.
- Copies across input/output, independent simultaneous runs, existing
  guest alias semantics (Go aliases expanded), detached descriptor and
  deterministic digest changes for entries/schema/allowlist/source,
  transitive declared host effects and restricted unknown rejection.
- A allow, B deny, C allow, actual simultaneous callback overlap, fresh
  host call/payload, file-create and stdout quotas, context/writer, cancellation/denial and exact fresh diagnostics,
  unknown binding configuration errors, unused denied branch succeeds.
  Malformed typed host input stops before callback. One valid granted
  callback followed by final output conversion failure yields Go error
  and no partial typed output, count=1, no rollback or retry.
- All eight original historic Main fixtures exact outputs, billed steps.
  Direct typed Step checked against all 27 independent oracle fixtures;
  full 28,315 outcomes, 747 batches, 512 reachable states, 14,976 declared
  pairs: all JSON/typed reports identical except label/time. All ten
  deliberate mutants fail with independent Go traces and replay witnesses.
  No publication, deployment, normal build tag or size cap change.

## Reproduce and decide

```sh
CGO_ENABLED=0 go test -tags nutria_experimental_prepared_program ./compiler -run '^TestProgram' -v
CGO_ENABLED=0 go test -tags nutria_experimental_prepared_program ./experiments/state-machine-verification -run '^TestTypedCompiledVerificationParity$' -v
python3 experiments/state-machine-verification/compiled-program-benchmark.py
```

[Paired timing, allocation and process RSS samples](evidence/compiled-program/stage2/measurements.json),
[exact boundary and Main parity](evidence/compiled-program/stage2/parity.txt),
[full verifier and mutant replay](evidence/compiled-program/stage2/typed-verifier.txt),
[validation matrix](evidence/compiled-program/stage2/checks.txt).

The evidence supports the agreed **experimental** Go API, not default
graduation. Before considering graduation, examine read-only plan
ownership for all future library extensions, explicit build provenance
when the compiler is a local module replacement, larger/or multiple
retained programs, real host-policy throughput and cross-platform Linux
measurements. Preserve the existing legacy fresh API for one-off runs.
