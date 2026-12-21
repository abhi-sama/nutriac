# ADR-0012: Specialized VM alongside the reference interpreter

**Status:** Experimental; separate branch, opt-in build, not a default engine.

## Context

Profiling exposed interpreter expression dispatch and boxing/call overhead.
A separate VM can reduce overhead, but maintaining two runtimes risks semantic
drift and binary growth. A prototype speedup does not prove all workloads benefit.

## Decision

Keep the experiment in the same repository on `experiment/bytecode-vm`, separate
engine, retaining the tree walker as the reference/default. Share parsing and
semantic machinery where practical; implement only eligible functions and fall
back for unsupported constructs. Compact instructions, tag integer registers,
use direct VM calls and optionally fuse instructions. Keep fusion independently
selectable so attribution remains testable. Compare outputs, diagnostic spans,
partial output and billed steps, including budget endpoints.

## Alternatives considered

A separate repository, immediate VM replacement, or adding the experimental
engine to every binary. The opt-in Go build tag keeps the default release
footprint and behavior unchanged; unsupported paths retain reference behavior.

## Consequences and evidence

Local Apple M1 seven-sample comparison, tree / compact-only / fused: LoopCalls
258.419 / 161.196 / 85.095 µs; Fractal128 2.229 / 1.559 / 0.927 ms, with
matching billed steps. YAML CLI timings were within noise because most parse
work remained in the tree walker. The VM build increased compressed size;
its release gate is evaluated separately. No claim of universal VM speedup.

## References

[Experimental branch](https://github.com/nutria-lang/nutriac/tree/experiment/bytecode-vm),
[ADR-0015](0015-fixed-release-size-gate.md). Measurements are local experiment
results, not published default release performance.
