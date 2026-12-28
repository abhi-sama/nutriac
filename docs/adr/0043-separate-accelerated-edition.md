# ADR-0043: Separate accelerated native distribution

**Status:** Accepted CI profile; experimental edition published in v0.52.0.

## Context

The hybrid execution path improves compute-heavy programs without forcing
every user to adopt experimental semantics or pay the additional binary size.
The v0.52.0 stock gate is 7%; larger experimental builds exceed it.
The regular interpreter, Playground and Homebrew formula remain unchanged.

## Decision

Build from the same signed version using a fixed native profile: fused VM,
typed loops, explicit parallel collection support and conditional collection
callbacks. Parallel support must be included with typed loops, otherwise
the standard collection exports are absent under the historical research tag.
Do not enable LLVM, JSONPath, WASI packaging or direct self-tail-call tags.
The hybrid executor remains explicitly activated with `--experimental-vm`.
Conditional collection callbacks are compiled in, now also in the regular
build after ADR 0037 graduation; remove their formerly necessary fourth tag.
Do not imply additional
capability grants or weaken budget/error semantics.

Keep separate archive/executable names, checksum manifest and Homebrew formula.
Use a separate CI size gate of 9% against the unchanged, fixed baseline and
separate filenames. The default stock path has its own regular growth limit (7% at v0.52.0; 7.7% with ADR 0047; 7.8% proposed with ADR 0048).
The same pinned toolchain and linker flags apply. Do not overwrite released
archives or change existing tags.

## Evidence

Exact v0.52.0 signed source, Go 1.27.4, Apple Silicon:

| Target | Stock gzip bytes | Accelerated gzip bytes | Growth vs fixed baseline |
| --- | ---: | ---: | ---: |
| darwin-amd64 | 3,720,078 | 3,767,749 | 8.00% |
| darwin-arm64 | 3,427,947 | 3,473,459 | 8.36% |
| linux-amd64 | 3,667,475 | 3,720,505 | 8.07% |
| linux-arm64 | 3,315,495 | 3,359,570 | 8.12% |

All four pass the separate 9% gate (minimum headroom 20,492 bytes).
The actual edition matched stdout, diagnostic bytes and exit codes for 11
pinned workloads, five step-limit failures and three denied read grants on
macOS ARM64. Fifteen randomized paired CLI samples per workload showed
1.78x Diamonds Map, 1.51x float loop and 1.47x function-call workload;
Hello World remained approximately unchanged. These are not universal
speedup or cross-platform semantic proof claims. Full tagged Go tests and
vet passed locally, and the new CI job checks the exact Linux profile.
Keep experiments opt-in while gathering broader execution evidence.

## References

- [ADR 0015](0015-fixed-release-size-gate.md)
- [ADR 0034](0034-hybrid-executor-selection.md)
- [ADR 0037](0037-typed-conditional-collection-callbacks.md)
- [Release guide](../release-size.md)
- [v0.52.0 release](https://github.com/nutria-lang/nutriac/releases/tag/v0.52.0)
