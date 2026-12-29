# 0052: Immutable reusable embedded programs

- **Status:** Experimental, opt-in; not graduated
- **Issue:** [#156](https://github.com/nutria-lang/nutriac/issues/156)
- **Related:** [ADR 0020](0020-explicit-host-adapters.md),
  [ADR 0051](0051-state-machine-verification-pilot.md)

## Context

The Go embedding API parses and links one source per invocation. The state
machine experiment found repeated parsing dominated short fresh policy
runs. Caching a raw AST or the existing linked host module is unsafe:
linking lowers enum syntax, while imported native host method values can
bind a particular run's callback and grant.

## Decision

Add a **build-tag-only** Go API under
`nutria_experimental_prepared_program`, with no language syntax or normal
release profile change. `nutria.Compile` parses one in-memory source,
performs the ordinary checker pass, then finalizes the linked execution
plans. No guest or host provider runs during preparation. Share only the
immutable linked metadata. Do not cache machines, adaptive plans, guest
values, counters, contexts, permissions, providers or writers.

```mermaid
flowchart TD
    S[Source and signature-only host registry] --> P[Parse once]
    P --> C[Check declarations and bodies]
    C --> L[Link execution plans and entry allowlist]
    L --> D[Detached descriptor with source and program digest]
    L --> I[Immutable program]
    I --> A[Fresh machine A]
    I --> B[Fresh machine B]
    RA[Typed inputs, grants, bindings and quotas A] --> A
    RB[Typed inputs, grants, bindings and quotas B] --> B
    A --> OA[Detached value, stats or diagnostic]
    B --> OB[Detached value, stats or diagnostic]
```

Compile signature-only host declarations into canonical nominal types and
native dispatch slots before either link pass. Each Run supplies separate
callback bindings and grants keyed by exact declared function. A missing
known slot denies when invoked; an unknown key is an option error. Existing
host argument/result validation, cumulative host limits and cancellation
remain in force. A declaration alone is not authority. Already performed
effects and output are not rolled back after later fatal failure; the
runtime never retries a provider implicitly.

Without an explicit Entrypoints list, require ordinary Main. Explicit
named-only programs need no Main; named entries must have complete
parameter and return contracts. An omitted Entry defaults to Main only
when permitted. No calling unchecked/private helpers through the Go
boundary. Main remains a procedure with existing Args/stdout behavior;
named invocations return detached typed data.

The ordinary checker and runtime contracts are retained. Reuse the source
effect analyzer with bounded transitive propagation of declared host
effects. If AllowedEffects is non-nil, require known effects from each
entry and reject effects not allowed. Empty allows pure work (including
existing private local mutation classification); MayFail is not authority.
Nil means unrestricted static effect checks, still subject to runtime
grants. There is no new per-function effect syntax or physical Go heap
quota in this prototype.

The boundary copies exact, bounded value trees: native Int/Float/Bool/
String/null, List, explicit nominal record/enum, Tuple, Result, ordered
Dict. Reject unsupported runtime handles, cycles, nonfinite floats,
malformed input and incompatible nominal/deep declared kinds before
invocation. Preserve guest alias operations; expand Go container aliases
on conversion, never share mutable storage across the boundary. Caller
must not mutate option maps/slices or input data concurrently with
conversion. Charge all conversion nodes and text bytes to the run's
existing step budget. Limit cumulative input+output to 16,384 value
nodes and 1 MiB text bytes, maximum 32 value levels. Report boundary and
guest steps separately; no partial typed value on fatal error, even if
effects already happened.

A detached descriptor exposes entry signatures, record/enum shapes,
static effects, host signatures, source SHA-256 and deterministic
program digest over those fields plus compile options and build identity.
Unreported build provenance is explicit unknown. It is not an approval,
receipt, or security attestation.

## Consequences and alternatives

Cold Compile includes full checking plus execution linking, so no
one-shot speedup is expected; legacy Run stays available. Reuse avoids
per-call preparation and typed transport avoids JSON work, without VM
activation or giving an LLM authority to bypass runtime checks.
Caller-owned Go references control lifetime and GC. No global cache,
serialization, multi-package discovery or JIT; future cache retention,
versioning and immutable ownership tests remain separate decisions.

See [stage 1 measurements](../../experiments/state-machine-verification/COMPILED-PROGRAM-STAGE1.md)
and [stage 2 typed boundary and performance report](../../experiments/state-machine-verification/COMPILED-PROGRAM.md).
Keep the permanent numeric and policy benchmark fixtures unchanged.
The tag is not added to the regular or accelerated release profile and
no size budget is changed. Graduation is a separate measured decision.
