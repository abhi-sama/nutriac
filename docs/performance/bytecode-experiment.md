# Local Go bytecode spike

Base: Nutria main `022648d` (property testing already merged). Apple M1,
Darwin ARM64, Go 1.27.4. This initial measurement was local; later measurements
are labeled below.

The candidate keeps the tree walker as default. Native script runs opt in
with `--experimental-vm`. The VM lowers whole eligible functions once per
run, using register slots, shared checked operations, and exact source step
charges. Ineligible bodies take the tree path from entry, including records,
collection indexing and iteration, closures, and matches. Both paths use the
existing call contract, depth, and output machinery.

## Warm execution

Seven Go benchmark samples at 180ms, median. Parsed source and the first
execution are outside the timer; both paths reuse an output buffer. The
fixtures use the existing LoopCalls and Fractal128 source. For LoopCalls,
a Main wrapper prints Work's return, so use this table rather than historical
bare-Work timings as the baseline.

| Workload | Tree | VM | Speedup | B/op tree → VM | Allocations tree → VM | Billed steps, both |
|---|---:|---:|---:|---:|---:|---:|
| LoopCalls | 238 µs | 141 µs | 1.69× | 20,887 → 20,854 | 2,608 → 2,606 | 11,015 |
| Fractal128 | 2.205 ms | 1.262 ms | 1.75× | 81,160 → 78,064 | 8,767 → 8,638 | 102,464 |

First-use lowering alone (parse/validate already done) took 2.40 µs and
9.45 kB for LoopCalls, and 4.28 µs and 24.52 kB for Fractal128. The warm
execution savings on both fixtures exceed lowering cost on a single run;
process startup is still the larger cost for tiny programs.

## End-to-end CLI

50 runs per arm per program, five discarded warm-ups, a fixed randomized
interleave. Each run launches a new process and captures stdout and stderr.
A is the stripped main binary; B is the stripped dual-engine binary in
default tree mode; C is the same binary with the VM flag. Both use the
repository release build script and the same input data/permissions.

| Fixture | A: main | B: dual/tree | C: dual/VM |
|---|---:|---:|---:|
| Hello | 6.839 ms | 6.678 ms | 6.703 ms |
| LoopCalls | 7.046 ms | 6.889 ms | 6.853 ms |
| Fractal128 | 13.985 ms | 13.781 ms | 12.299 ms |
| LoopCalls50x (new fixture, calls Work 50 times) | 18.685 ms | 19.113 ms | 13.989 ms |
| Sales report (pinned) | 6.932 ms | 6.997 ms | 7.077 ms |
| Enum state machine (pinned) | 7.030 ms | 6.812 ms | 6.915 ms |

Default-mode differences and tiny/mostly-fallback differences were inside
overlapping interquartile ranges. Fractal and the 50× loop improved 11% and
27% respectively versus tree mode in the same binary. Darwin ARM64 stripped
binary size increased from 7,817,378 to 7,851,298 bytes (+33,920, 0.43%).

## Correctness and recommendation

The full Go suite and vet pass. The parity tests compare output prefixes,
typed diagnostics, source ranges/positions, and exit behavior across 270
small step budgets, including a tree-to-VM call boundary. They also test
runtime overflow, type contracts, closure-return diagnostics, Result discard,
lexical shadowing, recursion limits, and fallback without replaying effects.
This is subset parity, not evidence that the VM is release-ready.

Keep the spike opt-in. The throughput case is credible, but for the next
slice measure one real compute-heavy workload and add coverage for a useful
collection path before expanding the engine or making it a default.

```sh
go test -tags nutria_experimental_vm ./compiler -run TestBytecode -v
go test -tags nutria_experimental_vm ./compiler -run '^$' -bench '^BenchmarkBytecode(Lowering|Experiment)$' \
  -benchmem -benchtime=180ms -count=7
```

## YAML follow-up

Pinned Nutria YAML commit `250947c8a093af5c1c4090e2ad91f8f8c449a87c` and
Scharf workflow fixtures at `01b93563150cbf372ac1b83a305c201152befaac`.
Same M1 and Go 1.27.4. The second VM lowers indexed reads and record fields
through the existing runtime helpers, reuses temporary registers between
statements, and pools large call frames. Tokenization and tree construction
still fall back at whole-function entry.

Seven warm parse samples per mode, 250 ms per sample:

| Workflow | Tree | Extended VM | Billed steps in VM | Total billed steps (both) |
|---|---:|---:|---:|---:|
| binary-size-check | 5.955 ms | 5.957 ms | 5.8% | 259,254 |
| ci | 2.581 ms | 2.492 ms | 13.1% | 108,451 |
| release | 11.342 ms | 11.016 ms | 11.2% | 492,568 |
| security | 2.119 ms | 2.061 ms | 13.3% | 90,774 |

Warm allocation counts were identical. The full parse-and-walk CLI timings
across these four inputs and the YAML package's example had overlapping
interquartile ranges. Median differences between baseline and extended VM
were between 1.9% faster and 2.8% slower. CLI: 30 measured executions per
arm per input in randomized order, five warm-ups discarded. All five
parse and scan outputs and all 25 budget-limit diagnostics matched across
main, the integer-only VM, and the extended VM. All 15 YAML suite tests
passed on the default engine; VM parity was verified separately through
the parse-and-walk CLI. Native stripped size versus integer-only VM: +112 bytes
on this build.

For YAML in particular, profile and optimize the tokenizer and document
construction on the existing interpreter before implementing new VM
mutation and iteration opcodes. No broad migration is supported by this
measurement.

To rerun warm timings, put the four pinned Scharf workflow YAML files in
`benchmark-fixtures/` inside an isolated copy of the pinned YAML package:

```sh
NUTRIA_VM_YAML_DIR=/path/to/pinned/yaml-copy go test -tags nutria_experimental_vm ./compiler -run '^$' \
  -bench '^BenchmarkBytecodeYAML$' -benchmem -benchtime=250ms -count=7
```

## Tagged registers and direct-call follow-up

Apple M1, Go 1.27.4, same pinned fixtures. Seven warm samples interleaved
across binaries. The tagged variant stores Int and Bool without boxing in
registers; other values and shared built-ins retain the existing representation.
The direct-call variant also passes tagged arguments and results between
eligible uncontracted VM functions. Contracted or incompatible calls keep
the normal call path.

| Warm workload | Boxed VM | Tagged VM | Tagged + direct |
|---|---:|---:|---:|
| LoopCalls | 146 µs | 147 µs | 160 µs |
| LoopCalls allocs/op | 2,606 | 1,623 | 4 |
| Fractal128 | 1.309 ms | 1.232 ms | 1.198 ms |
| Fractal128 allocs/op | 8,638 | 8,638 | 8,638 |

Warm LoopCalls ranges overlap across variants, so the allocation decrease
does not establish a wall-time improvement. For the 50× loop CLI workload
(30 measured subprocesses per arm), tree → boxed VM → tagged/direct VM
was 18.484 → 13.901 → 13.409 ms. The incremental gain over the boxed VM
was 3.5%; the 27.5% net gain is mostly from the original VM. Other full
CLI cases did not show a stable incremental gain. Warm billed steps
matched. Tests exercise exact 64-bit values, overflow, mixed types, return
contracts and call depth. Status, stdout and diagnostic JSON matched on 70
native budget settings across all three binaries.

Keep the tagged and direct-call changes in the local experiment only.
The clearest benefit so far is reduced boxing and GC pressure on
call-heavy integer workloads; retain the tree walker for production.
Dictionary preallocation was not tested as part of this change.

## Compact instruction encoding and exact metering

Same local M1 and Go 1.27.4, pinned LoopCalls/Fractal programs. Seven
interleaved warm samples, one Go scheduler thread. The instruction struct
went from 72 to 18 bytes (source positions and meter sites are stored in
side tables). For the budget parity fixture, Main went from 118 to 59
instructions and Double from 7 to 3 with fusion.

The earlier compact-only versus fused timings are invalid: both runtime
modes lowered fused plans. The wide-versus-fused CLI result below is
historical and does not isolate the effects of encoding from fusion.

After fixing mode selection and merging main at `b98e8f8`, seven warm
samples per mode (180 ms each, one Go scheduler thread) gave these medians:

| Warm workload | Tree | Compact only | Compact + fused | Billed steps, all modes |
|---|---:|---:|---:|---:|
| LoopCalls | 250 µs | 163 µs | 87 µs | 11,015 |
| Fractal128 | 2.176 ms | 1.517 ms | 0.894 ms | 102,464 |

Fusion reduced warm time by 47% and 41%, respectively, versus compact
only, with identical billed steps and allocations between the VM modes.
These measurements exclude startup and first-use lowering.

Native CLI, 30 interleaved subprocesses: 50× LoopCalls was
16.624 ms tree → 11.745 ms wide VM → 9.385 ms fused VM. The final
variant is 20.1% lower than the wide VM and 43.5% below the tree baseline.
Fractal end to end was 10.301 → 10.427 ms across VM variants, with
overlapping interquartile ranges; the warm improvement did not carry
through. Stripped ARM64 VM binary: +16,768 bytes over the wide VM.

The packer never moves charges past an operation or branch target.
The fast case charges an adjacent group at once; when a limit could be
hit, it replays the exact original checks and source positions. Tests
exercise both encodings at 200 budgets, and a separate native mixed
caller/VM fixture matched stdout, diagnostic JSON, and exit status at
70 budgets. Depth-versus-budget priority, full Go suite, and vet passed.
Keep both modes opt-in. The corrected results support keeping fusion in
the experiment; they do not justify enabling the VM by default.

## Trying the experimental branch

The branch includes main through v0.43.0. The dictionary-literal patch
was already in both sides of the experimental branch size comparison.
Earlier measurements in this note use the base and fixtures stated above.

```sh
go build -tags nutria_experimental_vm -o /tmp/nutria-vm ./cmd/nutria
/tmp/nutria-vm examples/numeric_bounds/main.nutria
/tmp/nutria-vm --experimental-vm examples/numeric_bounds/main.nutria
/tmp/nutria-vm --experimental-vm --experimental-vm-fusion examples/numeric_bounds/main.nutria
```

An ordinary build omits the VM; the build tag includes it for local tests.
No runtime flag selects the existing tree walker. The first flag opts into compact
bytecode for eligible functions; the second additionally tests fused
metering. Unsupported functions are interpreted from entry. The switches
are limited to native script execution. Test runner, embedding, REPL and
Playground execution are not switched to bytecode. This branch is not a
release candidate.
