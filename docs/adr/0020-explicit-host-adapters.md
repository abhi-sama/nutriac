# ADR-0020: Explicit per-run Go host adapters

**Status:** Accepted (PR #62; merged). Included in v0.47.0.

**Source:** [Prototype PR #61](https://github.com/nutria-lang/nutriac/pull/61).

## Context

Embedded Nutria scripts need existing Go SDKs without giving guest programs
ambient access to the SDK ecosystem or adding SDK dependencies to the core.
A reviewer and an operator may run the same source with different authority.

## Decision

Register a bounded typed module catalog per run, with exact function grants
and separate argument predicates. The same schema drives preflight and
runtime conversion. Validate and copy arguments before invoking the grant;
pass an independent copy to the trusted callback. Recursively validate and
copy results before returning them to the guest. Operational failures are
Result values; denial, malformed transfers and provider panics stop the run.
Every call consumes a bounded counter; aggregate transfers have depth, node
and string-byte ceilings. Effects are declared metadata, not purity proofs.

## Alternatives considered

Arbitrary Go package imports, reflection and opaque Go handles would expose
an unbounded API and complicate auditing. Per-SDK builtins would repeatedly
expand the runtime. Per-run registration keeps SDKs in the host application.

## Consequences and evidence

The inventory example exercises the same script with two grant sets: read-only
cannot reserve, while the narrowly scoped operator can. Regression tests
exercise invalid schemas, argument copies, concurrent runs, cancellation,
transfer limits and denial before callback. The boundary is not OS isolation;
Go callbacks must enforce provider limits and no rollback is implied.

## References

- [Embedding reference](../language/host-adapters.md)
- [Runtime](../../compiler/embedded_host.go) and [tests](../../compiler/embedded_host_test.go)
- [Runnable inventory example](../../examples/embedded_inventory)
