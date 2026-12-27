# 0045. Proven call argument checks

Status: Proposed (#83)

## Context

A call such as `F("x")` where `F` requires an Int, or `text.Split("x")`,
could pass preflight but fail at runtime. Agents should receive these
diagnostics before executing any user code. Nutria remains dynamically
typed; preflight must not invent types for values that are unknown.

## Decision

- Check argument counts, optional/variadic positions, correlated alternatives
  and provably incompatible outer kinds of directly resolved calls.
- Use literal kinds and existing proven contracts/facts. A write or
  possible loop backedge invalidates the corresponding local fact. Do not
  infer arbitrary callees, execute code or inspect data. Check all checked
  function bodies, including unreachable ones; test bodies remain opt-in.
- Store explicit native rules alongside the standard reference data. The
  checker and additive `nutria doc --format=json` metadata use these very
  same descriptors; neither parses the display signature. Null kind
  positions explicitly leave unknown/unchecked rules to runtime.
- Preserve existing runtime validation, including all grants, errors,
  resource limits and value constraints. Reuse the existing diagnostic
  code, including the generic N0000 wire code when appropriate. Highlight
  the offending argument at preflight rather than moving runtime spans.
- Resolve by actual binding, not spelling. Do not apply standard rules to
  shadowed names, aliases to function values, local packages, or host
  adapters, which have their own checker.
- Cache resolved native rules within each check only. No global registry
  initialization, generated code, new syntax or runtime type system.

## Evidence

Apple M1, Go 1.27.4, base 1193e39. Five paired runs, warm in-process
`Check`, 120 ms per sample, medians. Times include parsing and binding.

| Check | Base | Candidate |
| --- | ---: | ---: |
| Hello World | 62.4 us | 61.6 us |
| Sales Report | 168.3 us | 170.5 us |
| Records | 109.2 us | 110.9 us |
| Regex Log | 106.1 us | 109.2 us |
| Fractal | 65.0 us | 67.2 us |
| Text Format | 63.3 us | 68.3 us |
| Synthetic 1,000 native calls | 2.27 ms | 2.46 ms |

The synthetic fixture repeats `let _ = text.Split("a,b", ","); let _ =
math.Abs(-1)` 500 times. Per-check caching and avoiding per-call alternative
slice allocation reduced its initial overhead substantially. The existing
ordinary execution benchmarks (five paired runs, 100 ms) retain their
allocation counts; median changes for the measured evaluator workloads
are between -1.9% and +1.2%. End-to-end Sales Report was -2.9%.

The descriptor parity test exercises every active documented function,
including experimental exports when built, using runtime calls with
valid arguments and independently observed wrong arity and kind diagnostics.
Of 46 example entrypoints, 45 remain accepted; the deliberate fatal
contract example is now rejected early with N3001. No runtime language
behavior or existing budget is changed.

## Deferred

General inference, value constraint checking beyond existing literal checks,
inferred callback signatures, and a representation-independent type system
are outside #83. Revisit only with concrete evidence that they aid iteration.
