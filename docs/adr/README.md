# Implementation Decision Records (ADRs)

Nutria's implementation contains decisions that are easy to rediscover but
expensive to relearn. These records preserve the problem, chosen technique,
rejected alternatives, invariants, and measured consequences. They complement
the [language specification](../language/spec.md), which describes behavior,
and the [benchmark guide](../performance/README.md), which describes measurement.
They are not new language requirements or guarantees of universal speedups.

## Index

| ADR | Decision | Status |
| --- | --- | --- |
| [0001](0001-dictionary-literal-preallocation.md) | Bounded exact dictionary literal preallocation | Accepted |
| [0002](0002-mixed-radix-property-enumeration.md) | Lazy mixed-radix enumeration of finite property products | Accepted (PR #51) |
| [0003](0003-call-frame-slots.md) | Parameter slots and compact local scopes | Accepted |
| [0004](0004-value-only-iteration.md) | Avoid boxing unused list and string indices | Accepted |
| [0005](0005-string-index-cursor.md) | One-entry Unicode string-index cursor | Accepted |
| [0006](0006-nominal-record-enum-representation.md) | Indexed record layouts and interned enum values | Accepted |
| [0007](0007-shallow-record-update.md) | Shallow record copy with ordered overrides | Accepted |
| [0008](0008-seeded-property-generation-shrinking.md) | Deterministic sampling, coverage and bounded shrinking | Accepted |
| [0009](0009-conservative-kind-proofs.md) | Conservative static kind proofs over validated expressions | Accepted |
| [0010](0010-effect-propagation.md) | Monotone effect bitsets and reverse-edge worklist | Accepted |
| [0011](0011-deterministic-data-parallelism.md) | Isolated workers with deterministic accounting and replay | Accepted (v0.50.0, PR #89) |
| [0012](0012-specialized-bytecode-vm.md) | Specialized bytecode VM alongside the reference interpreter | Experimental, separate branch |
| [0013](0013-pinned-timezone-data.md) | Pinned timezone data and explicit time access | Accepted |
| [0014](0014-formatter-prefix-sums.md) | Parser-confirmed formatting with prefix sums | Accepted |
| [0015](0015-fixed-release-size-gate.md) | Fixed per-target compressed release-size baseline | Accepted |
| [0016](0016-symbolic-resource-inspection.md) | Conservative symbolic collection-growth inspection | Deferred, draft experiment |
| [0017](0017-exact-capability-grants.md) | Explicit exact capability grants and strict policy loading | Accepted |
| [0018](0018-pinned-benchmark-evidence.md) | Pinned workloads and witnessed correctness comparisons | Accepted practice |
| [0019](0019-shared-editor-checker.md) | Share checker facts across editor integrations | Accepted (PR #53) |
| [0020](0020-explicit-host-adapters.md) | Explicit per-run Go host adapters | Accepted (PR #62) |
| [0021](0021-typed-loop-specialization.md) | Guarded typed-loop specialization and dedicated reductions | Experimental (PRs #64–#68) |
| [0022](0022-json-ordered-object-insertion.md) | Reuse validated JSON object keys | Accepted (PR #69) |
| [0023](0023-direct-json-serialization.md) | Validate then serialize JSON directly | Accepted (PR #70) |
| [0024](0024-expression-leaf-fast-paths.md) | Bypass recursive evaluator bookkeeping for leaves | Accepted (PR #71) |
| [0025](0025-direct-plain-string-output.md) | Write plain top-level strings directly | Accepted (PR #72) |
| [0026](0026-canonical-record-spelling.md) | Canonical record declaration spelling with contextual compatibility | Accepted (PR #73) |
| [0027](0027-canonical-method-declarations.md) | Canonical fun-prefixed record method declarations | Accepted (PR #74) |
| [0028](0028-canonical-return-keyword.md) | Canonical explicit return keyword with legacy ret alias | Accepted (PR #75) |
| [0029](0029-typed-parallel-kernels.md) | Specialize straight-line scalar collection callbacks | Accepted (v0.50.0, PR #89) |
| [0030](0030-exact-filter-result-allocation.md) | Exact Filter allocation using an ordered predicate mask | Accepted (v0.50.0, PR #89) |
| [0031](0031-parallel-crossover-and-platform-fallback.md) | Private crossover policy and guarded serial platform fallback | Accepted (v0.50.0, PR #89) |
| [0032](0032-graduate-collection-transforms.md) | Regular typed collection APIs, isolated loop research, 7% fixed size tolerance | Accepted (v0.50.0, PR #89) |
| [0034](0034-hybrid-executor-selection.md) | Hybrid executor selection at guarded range boundaries | Experimental (merged PRs #98, #100) |
| [0035](0035-referenced-slot-bridge.md) | Referenced-slot transfer and transactional write-back | Experimental (merged PR #100) |
| [0036](0036-borrowed-typed-lowering-frame.md) | Borrow the runtime frame explicitly during typed lowering | Experimental (merged PR #102) |
| [0037](0037-typed-conditional-collection-callbacks.md) | Prove complete scalar conditional returns with exact dynamic path metering | Accepted (issue #92, graduated after v0.52.0) |
| [0038](0038-specialized-numeric-list-storage.md) | Investigate homogeneous numeric backing for mutable Lists | Proposed; isolated feasibility |
| [0039](0039-direct-self-tail-calls.md) | Reuse physical frames for direct self-tail calls | Experimental (issue #111) |
| [0040](0040-flat-numeric-json-decoding.md) | Decode validated flat numeric arrays into exactly sized Lists | Accepted (PR #115) |
| [0041](0041-bounded-jsonpath.md) | Bounded RFC 9535 JSONPath over existing Nutria JSON values | Experimental (issue #112) |
| [0042](0042-adaptive-lexer-token-capacity.md) | Bounded, lazy lexer token preallocation | Accepted (v0.52.0, PR #126) |
| [0043](0043-separate-accelerated-edition.md) | Separate experimental accelerated native distribution | Accepted CI profile (v0.52.0 edition published) |
| [0044](0044-single-return-closure-scopes.md) | Avoid empty lexical scopes for single-return closures | Proposed (#93) |
| [0045](0045-proven-call-arguments.md) | Proven call argument checks and native descriptors | Proposed (#83) |
| [0046](0046-native-api-descriptor-pilot.md) | Generate native API descriptors for agent discovery | Proposed (#117) |
| [0047](0047-membership-operators.md) | Native membership operators | Accepted |
| [0048](0048-compact-match-arms.md) | Compact match arms | Proposed |
| [0049](0049-binding-free-match-scopes.md) | Compact storage for binding-free match arms | Accepted (PR #152) |
| [0050](0050-binding-aware-match-scopes.md) | Compact storage for named match bindings | Proposed (#151) |
| [0051](0051-state-machine-verification-pilot.md) | Offline finite state-machine verification | Experimental (#125) |
| [0052](0052-immutable-compiled-programs.md) | Immutable checked reusable programs and isolated typed Go invocation | Experimental (#156) |
| [0053](0053-sealed-virtual-workspaces.md) | Immutable input snapshots, bounded mutable outputs, runner-authorized publication | Experimental (#164) |
| [0054](0054-sealed-input-discovery.md) | Deterministic discovery from sealed workspace input names | Experimental (#162) |
| [0055](0055-strict-json-documents.md) | Immutable strict JSON documents for typed boundaries | Experimental (#119) |
| [0056](0056-typed-json-decode.md) | Typed JSON decoding and standard schema export | Experimental (#119) |
| [0057](0057-typed-json-encode.md) | Typed JSON encoding and round-trip validation | Experimental (#119) |

## How to maintain these records

- Add an ADR alongside a meaningful implementation change, including a failed
  experiment if the result saves future work. Link the implementing PR/commit,
  relevant code, regression tests, and evidence; use relative links for files
  in main and immutable commit/PR links for experiments.
- Use the next unused number; don't renumber older decisions. Mark a changed
  decision as **Superseded by ADR NNNN** and link back from its successor.
- Distinguish **Proposed**, **Accepted** (merged), **Experimental** (not a
  default release commitment), **Deferred**, and **Rejected**. Update status
  after the corresponding change actually merges; record release status separately.
- Keep raw benchmark results and pinned workloads in the performance area or
  the separate experiment that produced them. Quote only comparative evidence
  whose workload, baseline, toolchain and limits are clear. Do not convert an
  allocation improvement into a latency claim. No benchmark harness is
  required in an ADR-only change.
- Start with the [template](template.md). A short record is preferable to
  duplicating implementation details already visible in source.

This initial collection was reconstructed from the linked implementation PRs,
source and local measurements on 2026-12-20. It describes those decisions as
of that date, rather than pretending they were written before implementation.
