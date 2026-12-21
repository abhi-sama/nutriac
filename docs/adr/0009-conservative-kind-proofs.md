# ADR-0009: Conservative static kind proofs over validated expressions

**Status:** Accepted (PRs #24, #37, #49)

## Context

Nutria is dynamic, but directly known expression kinds and nominal contracts
allow earlier rejection of certain mistakes. Full inference would increase
complexity and risk rejecting valid dynamic programs.

## Decision

Reuse the binding walk and collect only nodes needed for kind proofs; traverse
them in reverse so child facts are available to parent expressions without
repeated chain walks. Track explicit contracts, known literals, direct local
facts and resolved members/callees. Invalidate facts at potentially changing
assignments and loop writes. Diagnose proven mismatches, not unknown values;
runtime boundary checks remain authoritative. Recognize definite return
fallthrough only for simple, proven cases. Do not require static completeness
for all dynamic paths or infer types through collection elements.

## Alternatives considered

Full static inference, globally strict all-path returns, and speculative
rejections of unknown kinds. These are broader than optional runtime contracts.

## Consequences and evidence

PR #49 moved 10 of 176 witnessed pinned mutations from runtime diagnostics to
static rejection (3 → 13); all 30 correct controls remained accepted. Silent
wrong results were unchanged. This measures earlier detection, not ten
additional prevented silent bugs. The experimental index-bounds checker was
not included. Built-in parameter/field checks are still runtime-only here.

## References

[PR #49](https://github.com/nutria-lang/nutriac/pull/49),
[proof pass](../../compiler/check_nominal_contracts.go), [return checker](../../compiler/check_return_contracts.go),
[bindings](../../compiler/bindings.go), [specification](../language/spec.md).
