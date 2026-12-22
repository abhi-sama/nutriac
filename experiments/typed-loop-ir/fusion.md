# Go typed-loop instruction fusion

Local experimental slice on top of 6d7f8c0. Normal execution is still untouched;
LLVM consumes the original IR and is not required for the Go optimization.

## Findings

Profiling the original Go IR on the three 20,000-iteration fixtures attributed
83% of CPU samples directly to the executor and another 9% to loopArithmetic.
Choose dispatch reduction rather than adding native compilation.

The optimization derives a compact Go-specific bytecode from the validated IR.
It charges one exact step total per basic block, hoists immutable literal
registers, emits eight-byte typed instructions, fuses single-use result copies
and comparison branches. A charge or arithmetic failure still discards
speculative state and replays the original interpreter. This means block
precharging may fail earlier internally but the user sees the original first
diagnostic, billed steps, and cancellation behavior. No float multiply/add
fusion is used: preserve the existing intermediate rounding.

## Before this run vs newly added

Apple M1, Go 1.27.4, CGO_ENABLED=0. Median of three warm benchmark samples,
same source, arguments, and build; only original vs fused execution changes.
Both modes derive the same IR at entry; first-plan-ns includes lowering and
fusion even in the comparison mode, not process startup.

| Workload | Existing Go IR (32 iterations) | Fused (32 iterations) | Existing Go IR (20k iterations) | Fused (20k iterations) | Large speedup |
|---|---:|---:|---:|---:|---:|
| Integer sum | 844.6 ns | 489.7 ns | 381.559 us | 163.203 us | 2.34x |
| Branch arithmetic | 1454 ns | 710.8 ns | 768.215 us | 299.537 us | 2.56x |
| Float recurrence | 970.7 ns | 591.9 ns | 460.024 us | 227.222 us | 2.02x |

All six sizes retain 3 allocations, 160 B/op. Large inputs bill 120,008,
213,340 and 140,008 logical steps respectively in both modes.
Static body instructions (including all branch arms) shrink 9→3, 27→9 and 12→3.
Raw samples are in benchmark-fusion-m1.txt.

Stripped normalized opt-in Darwin arm64 binary: before 7,936,690 bytes
(3,322,194 gzip); fused 7,953,602 bytes (3,326,748 gzip). Delta 16,912 raw,
4,554 gzip. This excludes external LLVM and is not a release archive size-gate
measurement. The normal CLI remains unchanged. Independently, 60 alternating
process runs compared PR #64's normal build with v0.47.0: help 5.069→5.055 ms,
Hello World 5.190→5.218 ms. No meaningful startup difference; this does not
measure future default activation.

## Reproduce

```sh
CGO_ENABLED=0 go test -tags nutria_experimental_typed_loop ./compiler -run '^TestTypedLoop' -count=1
CGO_ENABLED=0 go test -tags nutria_experimental_typed_loop ./compiler -run '^$' -bench '^BenchmarkTypedLoopFusion$' -benchmem -benchtime=220ms -count=3
```

Differential coverage includes arithmetic and relational operators, bool and
float results, nested branches, every budget boundary, arithmetic failure
ordering, signed integer extremes and zero-divisors. The Go register frame
still allocates zero times in its isolated warmed test. Existing native test
harness continues to pass. No merge, push or default activation.

Next: numeric read-only list traversal, then measure eligibility cost on
cold short scripts, ordinary workloads, unsupported loops, and stable
hot loops. Do not enable by default before a measured threshold and binary
size review. Avoid retrying structurally impossible sites on every call.
