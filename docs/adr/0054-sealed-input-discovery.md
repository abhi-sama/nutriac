# 0054: Deterministic input discovery from sealed workspace names

**Status:** Experimental prototype, issue #162. Extends ADR 0053.

## Decision

Separate runner acquisition from guest discovery. The CLI runner selects exact
script-relative directories and bounded, case-sensitive basename patterns.
It may explicitly authorize reading selected regular files, independently of
listing permission. It enumerates before execution via directory descriptors
without following links, charges all scanned names against a global bound,
checks directory identity and timestamps, and refuses incomplete selections.
No guest live-host listing or wildcard file-open capability is introduced.

The sealed Go snapshot stores sorted detached name lists independently of
bytes. Directory presence grants listing even when empty, never arbitrary
reading; an unlisted directory fails closed. A fresh returned mutable List
cannot change the sealed state. Every result name is charged by count and
length before allocation; operation limits remain effective on repeated calls.
Listing digests and scope are incorporated into the snapshot identity. Optional
expected file and listing digests provide complete trusted revision checks.
No-list snapshots retain their existing digest format.

## Bounds and consequences

- Non-recursive, at most 64 explicitly selected directories; 4,096 examined
  names globally, including nonmatches; 512 retained names, 1,024 bytes each.
- Matching special entries, symlinks, hard links or directories are fatal.
  No per-entry path-based ambient stat; only no-follow descriptor-relative
  stat on matches. Continue respecting runner trust and pinned-input rules.
- Listing-only records may refer to files without data grants; explicit
  reads and discovery read permission remain independent. The guest never
  sees live modifications after sealing. Acquisition itself is not atomic,
  so use trusted expected digest manifests or immutable input sources where
  revision coherence matters.
- Source build tag remains `nutria_experimental_workspace`; regular CLI, Go
  legacy embedding, Playground and release ceilings stay unchanged.

## Acceptance

See [experimental workspace](../language/experimental-workspace.md#sealed-file-discovery-experimental-162)
and [discovery benchmark](../performance/sealed-input-discovery.md).
The additive frozen synthetic generator variant derives post paths from sealed
names. Its 7- and 200-post generated manifests match the explicit-manifest
baseline, including exact output paths and hashes; the original fixture is
unchanged. No recursive/live enumeration or regular-runtime activation is
part of this decision.
