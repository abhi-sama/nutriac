# Specialization entry policy

Local experiment on top of signed fusion head 8104676. No default enablement,
no language syntax or public runtime flag, no added dependency.

The same lowering walk performs a shape-only eligibility check without reading
runtime values, building instructions or fusing them. Cache structural
rejections for the lifetime of the machine and immutable AST site. This
includes unsupported statements/expressions/operators, iterator assignment,
literal parsing failure, and structural register/instruction/nesting limits.
Do not classify type-dependent mismatches as permanent failures.

For an eligible site, try its positive plans by entry guards. Retry lowering
on guard miss; do not store a negative dynamic result. Cache up to four
successful type shapes and replace an old plan in bounded round-robin order
for Go execution. Thus alternating Int/Float shapes do not continually
compile, and five or more successful shapes cannot grow one site's cache
without limit. The optional test-only native callback does not evict loaded
library variants; when full it interprets a new shape instead. No native code
generation is introduced in this slice.

The threshold check precedes any cache/shape work. Use signed endpoint order
then unsigned distance, without overflowing even for MinInt64..MaxInt64.
A loop with fewer than the measured minimum iterations interprets normally.
Direction/step, body effects, input type and budget guardrails are unchanged.

## Choosing the minimum

Apple M1, Go 1.27.4, CGO_ENABLED=0, median of three 80 ms benchmark samples.
Compare exactly the same loaded Nutria function and inputs: interpreter,
forced specialization with the site cache cleared per invocation (cold),
and cached specialization (warm). Source parsing/process startup are excluded
from both modes; this measures loop-entry planning and execution. Sweep
1, 4, 8, 16, 32, 64, 128, 256 and 512 iterations over five workloads.

| Workload | 32 iterations: interpreter / cold | 64: interpreter / cold | 64: cold improvement | 64: warm |
|---|---:|---:|---:|---:|
| Sum of squares | 3.344 / 2.158 us | 6.454 / 2.388 us | 2.70x | 0.767 us |
| Branch arithmetic | 6.041 / 4.421 us | 11.990 / 4.935 us | 2.43x | 1.216 us |
| Float recurrence | 5.728 / 2.400 us | 11.309 / 2.761 us | 4.10x | 0.974 us |
| Cheap increment | 2.031 / 1.478 us | 3.881 / 1.602 us | 2.42x | 0.509 us |
| Empty loop | 0.713 / 0.657 us | 1.291 / 0.716 us | 1.80x | 0.317 us |

32 iterations is the first sampled count where all cold variants win, but
the empty-loop margin is only about 9%. Choose **64 iterations** as the
initial conservative cutoff: every cold variant is at least 1.8x faster.
This is a provisional local heuristic, not a universal platform guarantee.
Cold lowering still allocates roughly 1.4–9.4 KB depending on the plan;
cached execution uses only 152–160 bytes including the enclosing call.
The release decision must account for this initial cost in real programs.

A second paired benchmark measures the actual gate instead of forced
specialization. For inputs 1, 32 and 63 iterations, the gate performs no
planning; median timings were within approximately 1% of the interpreter
and bytes/allocations were identical. At exactly 64, the gated cold path
was 1.80–4.14x faster, and at 128 it was 2.86–6.46x faster. No hidden
step-budget changes.

Raw results:
- benchmark-threshold-m1.txt (original three kernels)
- benchmark-threshold-cheap-m1.txt (increment and empty loop)
- benchmark-threshold-gated-m1.txt (actual activation guard)

```sh
CGO_ENABLED=0 go test -tags nutria_experimental_typed_loop ./compiler -run '^TestTypedLoop' -count=1
CGO_ENABLED=0 go test -tags nutria_experimental_typed_loop ./compiler -run '^$' -bench '^BenchmarkTypedLoopThreshold$' -benchmem -benchtime=80ms -count=3
CGO_ENABLED=0 go test -tags nutria_experimental_typed_loop ./compiler -run '^$' -bench '^BenchmarkTypedLoopGated$' -benchmem -benchtime=80ms -count=3
```

Tests validate shape rejection after a dynamic first invocation, bounded
positive variants, re-specialization on changed types, type-specific operator
mismatch, structural plan limits, exact range boundaries, threshold and
interpreter parity. Still pending: read-only numeric list traversal and
representative app-workload measurements before any default enablement.

Normalized stripped opt-in Darwin arm64 binary size before/after: 7,953,602
→ 7,953,730 raw bytes (+128); gzip 3,326,748 → 3,328,123 bytes (+1,375).
This is not the release archive size gate.
