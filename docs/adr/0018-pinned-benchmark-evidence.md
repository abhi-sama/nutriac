# ADR-0018: Pin workloads and distinguish correctness outcomes

**Status:** Accepted measurement practice; cross-language mutation harness remains a separate experiment.

## Context

Comparing a changed example to an old benchmark creates apparent regressions
or speedups unrelated to the implementation. A static error count alone also
misstates correctness if a program was already rejected at runtime, or the
mutation never produced an observed fault.

## Decision

Pin benchmark inputs separately from changing examples. Compare the same
fixture on an identified baseline and candidate using the same machine,
toolchain, settings and alternating sample order. Verify outputs and billed
steps; report wall time, allocation bytes/count and startup separately. List
previously measured workloads and new workloads separately; label changed
fixtures non-comparable.

For correctness experiments, use independently witnessed faulty variants
and valid controls, distinguish static rejection, runtime containment, budget
failure, silent wrong result, and unobserved fault, and keep the witnessed
comparison denominator fixed. Preserve experimental harnesses and raw
measurements independently of focused feature PRs when appropriate.

## Alternatives considered

Benchmark only dynamic examples, compare medians from incompatible machines,
rank languages on raw static error counts, or count unobserved mutations as
bugs. Those comparisons do not establish a causally attributable change.

## Consequences and evidence

The v0.45.0 pinned corpus compared 176 witnessed mutants across languages and
30 correct controls per language. PR #49 moved ten Nutria cases from runtime
rejection to static rejection, 3 → 13, without increasing false rejection or
reducing silent wrong results (125 unchanged). This is evidence of earlier
feedback on that corpus, not a real defect-prevalence estimate or language ranking.

## References

[Performance guide](../performance/README.md), [pinned workload sources](../../compiler/testdata/benchmarks/v1),
[PR #49 evidence](https://github.com/nutria-lang/nutriac/pull/49), [ADR-0009](0009-conservative-kind-proofs.md).
