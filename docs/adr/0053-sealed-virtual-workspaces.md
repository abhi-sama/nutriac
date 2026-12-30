# ADR-0053: Sealed virtual workspaces and runner-owned publication

**Status:** Experimental prototype (#164), including opt-in Linux/macOS CLI integration. No default-runtime or CLI graduation.

## Context

The exact native create grant (#88/#169) provides narrowly scoped writes, not isolation from other processes changing the runner's source/data files. A multi-file generator needs dynamic output names, and AI-generated programs benefit from reviewing output before host-side effects.

## Decision

Use a separate offline execution mode, behind `nutria_experimental_workspace`. The trusted runner supplies the complete source/import/data byte snapshot and optional expected hashes, and receives a sealed result only on successful execution. The guest never opens host files, including local imports. It reads data through the existing text/JSON APIs, and operates on a private mutable output namespace using `io/workspace`. There is no guest publication function and no output-to-input shadowing. The runner supplies arguments; live HTTP, environment, wall clock, system entropy, ungranted direct file creation, stdin and arbitrary host callbacks are unavailable. Explicit seeded randomness remains available. Captured stdout is returned only on success.

```mermaid
flowchart TD
  A[Trusted runner supplies exact source and data bytes] --> B[Validate expected digests, copy and seal]
  B --> C[Offline Nutria run with private mutable output tree]
  C --> D{Completed successfully?}
  D -- No --> E[Discard all output state]
  D -- Yes --> F[Freeze paths and contents; canonical manifest]
  F --> V{Independently validate artifact and destination}
  V -- Invalid --> E
  V -- Valid --> G{Runner approves exact manifest and destination?}
  G -- No --> E
  G -- Yes --> R{Revalidate artifact and parent identity}
  R -- Invalid --> E
  R -- Valid --> H[Write exclusively controlled private staging tree]
  H --> I{Atomic no-replacement directory rename}
  I -- Success --> J[Publish fresh directory]
  I -- Error --> K[Clean private staging; no partial target]
```

### Boundaries and API

- `nutria.SealWorkspace(WorkspaceSnapshotOptions)` accepts the root `.nutria` entry, exact source and data maps of UTF-8 strings, optional complete expected SHA-256 map, and lower snapshot limits. It copies and seals bytes, not open host handles. Source graph imports are resolved only from that snapshot. The prototype requires a root entry and supports nested supplied local packages. Snapshot acquisition is a trusted caller step: expected digests or a trusted source are needed to prove coherent input revision if external storage changes during acquisition. The snapshot is concurrently reusable after sealing; callers must not mutate maps concurrently with sealing.
- `nutria.RunWorkspace(ctx, snapshot, WorkspaceRunOptions)` creates fresh state, explicit arguments, and lower optional limits. Fatal errors and context cancellation return no `WorkspaceResult`. Files and directories live in a bounded, copy-based private tree (each explicit replacement copies its new String; no host persistence, not a version-control system).
- `io/workspace` exposes `TryCreate` (new only), `TryWrite` (existing regular file only), `TryMkdir` (one new directory, existing parent), `TryRead` (String), `TryList` (sorted immediate `(name, isDirectory)` tuples; empty String denotes virtual root for list only), `TryRename` (subtree or file, no replacement), and `TryRemove` (file or empty dir only). Ordinary conflicts (`not_found`, `already_exists`, `not_file`, `not_directory`, `not_empty`, `invalid_move`) return Result errors. Invalid paths/kinds, authority, and quota failures are fatal. A failed ordinary operation leaves the tree unchanged but consumes metered work.
- Output segments are portable ASCII letters, digits, `_`, `-`, `.`, maximum 255 bytes each. Reject dot segments, empty segments, trailing dot, device names, absolute paths, backslash, spaces, and case-folded aliases. Directories and file names occupy one namespace. Content stays UTF-8. Input names follow existing exact UTF-8 relative-path conventions independently.
- Snapshot limit 16 MiB combined source and input data, up to 512 files; existing source cap 8 MiB, package graph 64, up to 128 source files/package. Output 16 MiB retained, 1 MiB/file, 512 files, 128 directories, depth 16, path 1,024 bytes, 4,096 attempted operations, 64 MiB cumulative attempted writes; runner may lower limits. Charge before mutation/copy, including path/content units and tree scans; every sealed input open reserves ceil(file bytes / 16) in addition to the normal open step before allocating read buffers, including each repeat/early-exit line stream traversal. Virtual reads charge returned bytes. Writes reserve byte/step allowances before UTF-8 scanning; list traversal reserves node and path-byte steps for every inspected entry, including unrelated paths. Owned source/package and output path strings do not retain guest/caller backing allocations; normal execution step budget remains 1M default, 10M hard cap. The private heap is bounded by these logical budgets, not a whole-process OS memory limit.
- `WorkspaceResult.Manifest()` returns a detached copy of sorted canonical entries (including empty directories), byte sizes and SHA-256, totals, input/program and runtime identity, run options hash, effective limits and counters. `File()` returns an immutable string. No public mutation API. Runtime identity includes available VCS/build information and Go version; because approval is in-process, this is not durable remote attestation.
- `nutria.PublishWorkspace(ctx,result,absoluteCanonicalFreshDestination,WorkspaceApprover)` validates the artifact independently, opens the trusted parent with descriptor-relative no-follow operations, rejects existing destinations, and passes a detached request with exact manifest hash, destination and parent descriptor identity to the runner. `WorkspacePublicationPolicy.Approve` is the declarative implementation; exact destination, allowed 2–32 byte lowercase ASCII extensions (including the dot) and caps (positive file/byte limits; zero directory limit permits flat outputs only), optional expected input/program IDs. A custom callback can ask a human/reviewer. Nil or declined approval creates no staging. On Linux/macOS write a private same-parent tree through descriptors and exclusive file opens, sync and close files, confirm stage/parent identity and atomically publish with `renameat2(RENAME_NOREPLACE)` or `renameatx_np(RENAME_EXCL)`. Never fall back to overwriting rename. Cleanup stage on failures. After final identity checks, cancellation is checked immediately before the exclusive rename. Cancellation racing the atomic syscall cannot undo a successful commit; after atomic rename succeeds it is success. Output files/dirs are owner-only (possibly further restricted by umask).

### Threat model

Protect against malicious guest path traversal, output overwrites and symlinks; input bytes and source never change during execution even if live host filenames change. The runner must safely acquire the initial bytes and control the destination parent/ancestors when publishing and serialize parent/ancestor moves with publication through the final rename. Atomic commit targets the approved parent descriptor; absolute-path continuity depends on this runner obligation. The trusted runner **must provide exclusive publisher control of the staging entry and every descendant from creation through atomic rename or failure cleanup**, including preventing maintenance processes from modifying, moving, or replacing those entries. Use a runner-controlled namespace with permissions excluding untrusted writers, and coordinate any trusted maintenance. The exclusive rename constrains the destination, not the source inode; the final identity check and name-based rename are separate operations. Identity checks detect observed substitutions, but do not enforce this noninterference obligation. An attacker able to alter runner memory or same-privilege staging can break guarantees. No process sandbox, durable approval artifact, crash durability, Windows publisher, live capabilities, standard CLI, or new language syntax in this iteration.

## Alternatives

Direct directory grant would expose intermediate output and live input races; read/write grants on host paths are needed for #169's separate exact-file mode but are deliberately excluded here. Retaining immutable string references saves allocations but can pin large underlying backing strings; copy-based ownership makes the retained resource model easier to reason about. Disk-backed staging during execution is deferred until workloads demonstrate the need.

## Validation and follow-up

Use the unchanged #166 fixture and #168 ByteLen tar baseline; an additive variant generates the exact same output bytes in nested virtual files. Record source sealing, execution/freeze, publication, peak RSS and exact step counts separately. Direct creation comparisons only within #169's existing 128-attempt bound. Validate unsafe path/collision/limits, sealed input immutability, concurrent runs, explicit approval, manifest and staging substitution, partial stage failure, competing publisher and cancellation. See the [workspace performance report](../performance/sealed-workspace.md). The follow-up [experimental CLI](../language/experimental-workspace.md#experimental-cli-linux-and-macos) acquires exact runner-selected files (Linux pinned regular descriptors; Darwin explicit trusted acquisition namespace), seals them, and supports non-publishing preview, digest confirmation, and trusted policy publication. See [CLI measurements](../performance/workspace-cli.md). Directory discovery (#162), durable cross-process replay artifacts, and release graduation remain separate.
