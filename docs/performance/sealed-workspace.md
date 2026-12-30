# Sealed virtual workspace prototype (#164)

Baseline: merged #169 `aff7384169c7def9cd991bcdfd1c55465b340976`. Apple M1, Go 1.27.4, same machine, experimental tag only. Frozen #166 sources, manifests and content hashes verified first; use the accepted #168 ByteLen variant as the existing tar reference. The additive workspace branch of the same generator preserves every individual file byte and puts all files beneath `site/pages/`, including two explicit nested directories. Relative page links are unchanged. No original Reed files or content are part of this fixture.

## Correctness and security

Full static-site parity at 7/25/50/100/200 posts, including exact pinned tar SHA-256 from sealed execution. Every frozen file content and its hash match the native tar oracle. Native publication checked at 7 and 200 posts and in every timed invocation. Adversarial tests cover concurrent host file modification and mutation of caller maps after sealing, digest mismatch, missing/unsafe inputs, case-fold aliases, explicit mutations, quotas and exact step boundary, independent simultaneous runs, forbidden live capabilities, cancelled/failed runs, independent approval and policy, tampered bytes, symlink destination, stage-name substitution, injected partial write, competing publishers, cleanup and no replacement.

## Initial prototype timing (before read metering / path ownership fixes)

Five samples per phase/profile, grouped by benchmark (not paired alternating), CPU phases 150 ms, publication phases one full run per sample. Output verification outside timed region. Median milliseconds; disk sync timings are variable, so treat differences as an observed workload comparison, not a general performance claim. Direct create is the existing #169 API with its 128-attempt limit unchanged; 200 posts produce 217 files and cannot run in that lane. The direct baseline outputs individual flat files and makes them visible during execution; nested virtual publication exposes a whole tree only after approval.

### Regular build

| Posts | Host tar | Sealed tar | Seal inputs | Render & freeze nested | Publish frozen | Full seal/render/publish | Direct creation |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 25 | 18.818 | 16.234 | 0.061 | 14.459 | 180.271 | 201.694 | 222.378 |
| 100 | 62.156 | 61.819 | 0.180 | 57.543 | 481.046 | 544.221 | 648.936 |
| 200 | 116.280 | 123.280 | 0.360 | 115.150 | 907.450 | 1145.612 | — |

### Accelerated build

| Posts | Host tar | Sealed tar | Seal inputs | Render & freeze nested | Publish frozen | Full seal/render/publish | Direct creation |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 25 | 18.813 | 15.934 | 0.062 | 14.374 | 173.596 | 198.172 | 228.321 |
| 100 | 61.665 | 61.131 | 0.179 | 59.228 | 503.666 | 553.443 | 679.568 |
| 200 | 118.492 | 117.850 | 0.343 | 109.292 | 923.992 | 1048.234 | — |

Host tar versus sealed tar isolates the same rendering/archive work with exact host reads versus the sealed input adapter (the additive program has extra unreachable branches). Render-and-freeze replaces tar serialization with verified individual output file generation and hashing. Full publication adds descriptor operations, individual synced writes, manifest revalidation, approval, and atomic directory rename. Both direct-create and the publisher sync their files; syncing dominates the measured wall time. Optimizing or weakening durability is not part of this experiment.

## Initial prototype metered execution, output and allocations

| Posts | Files | Output bytes | Host ByteLen tar steps | Sealed tar steps | Nested workspace steps | Operations | Seal bytes allocated | Seal allocations | Nested render bytes allocated | Nested render allocations |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 25 | 42 | 93,732 | 541,249 | 541,278 | 464,461 | 44 | 101,275 | 257 | 19,055,765 | 172,829 |
| 100 | 117 | 264,410 | 1,925,624 | 1,925,728 | 1,710,143 | 119 | 303,432 | 716 | 72,024,290 | 636,372 |
| 200 | 217 | 491,982 | 3,773,092 | 3,773,296 | 3,372,697 | 219 | 592,010 | 1,326 | 142,229,904 | 1,254,527 |

Go B/op is **cumulative allocated bytes**, not peak memory or retained content. Snapshot sealing copies source and inputs and hashes every file. The initial sealed tar prototype added only one open step per input (corrected in the follow-up below); workspace saves tar padding/serialization work but performs its own mutation and manifest work. Same execution steps on regular/accelerated reference profiles; this is not a VM activation claim.

## Initial prototype peak process memory

Fresh Go test-harness process per sample, `/usr/bin/time -l` on macOS, five alternating mode samples at each size. Input materialization and independent output verification are included, but no prior rendering in the measured process. Expected file digests generated separately from the validated tar oracle. Values are median process peak RSS in MiB, not Go heap estimates.

| Posts | Host tar | Direct create | Full virtual workspace + publication |
|---:|---:|---:|---:|
| 25 | 21.09 | 21.36 | 21.55 |
| 100 | 22.28 | 22.17 | 22.58 |
| 200 | 23.69 | — | 23.22 |

Peak differences are small at these fixture sizes. This is not a claim about large media projects; copy-based overhead grows with retained inputs/output, and Go allocator or GC timing varies. These experimental hard byte/operation ceilings do not imply a whole-process OS sandbox.

Raw [benchmark samples](sealed-workspace-samples.csv) and [RSS samples](sealed-workspace-rss.csv). Reproduce from the repository root with a built experimental test binary, e.g. `go test -tags nutria_experimental_workspace ./compiler -run '^TestWorkspace'`; benchmark with `-run '^$' -bench '^BenchmarkSealedWorkspace$' -benchmem`. Use `-benchtime=1x` for expensive disk publication. The `TestWorkspaceResourceSample` opt-in worker accepts `NUTRIA_WORKSPACE_SAMPLE=oracle|host_tar|workspace|direct`, `NUTRIA_WORKSPACE_POSTS=25|100|200`, and the external `NUTRIA_WORKSPACE_ORACLE` expected hash file; create the oracle in a separate process first, then measure an isolated worker with system `time`.

## Status

Opt-in Go harness for local experimentation, not standard CLI behavior. No normal/accelerated size ceiling change. CLI acquisition and approval UX were subsequently implemented in the [opt-in CLI follow-up](workspace-cli.md). Explicit durable artifact format, Windows publisher, live capability replay, and possible disk-backed staging remain follow-ups.

Local validation: regular and tagged full Go suites and vet, Go 1.21.13/1.26.2 tagged targeted tests, accelerated tagged static-site/security tests, race checks, and actual JavaScript/WASM and WASI memory-only tests passed. Linux publisher was cross-compiled; the opt-in Linux conformance lane executes the publication tests. On the local development build with the tag **disabled**, all eight ordinary release gates passed; tightest regular macOS ARM64 3,461,770 of 3,461,896 bytes, accelerated 3,502,888 of 3,503,567 bytes. Recheck from the clean signed head before publication. The frozen size baseline and 8.0% / 9.3% ceilings remain unchanged.

## Follow-up: byte metering and detached path ownership

The initial prototype charged the same 39 steps for five 1-byte or five 1 MiB text reads. The fixed implementation reserves the known full file bytes before each open, using ceil(bytes/16) in addition to the normal open charge. Five reads now cost **44 vs 327,719 steps**; an exact-budget run succeeds and one step less fails closed. Tests also cover TryLoad, JSON and both line stream variants (including early exit).

Go can replace an existing string map-key header on assignment. A regression witness writes six 2-byte files whose names are short slices of six distinct 1 MiB strings; the original TryWrite retains the backing allocation. The fix reuses tree-owned canonical keys, verifies the key and alias pointers do not retain the caller backing, and owns snapshot package paths as well. This is a deterministic ownership check rather than a noisy heap estimate.

Five fresh CPU samples in each profile, same 150 ms window and M1/Go 1.27.4. The raw prior samples and full disk/RSS observations above remain historical, not measurements of the corrected revision. All fixture output hashes still match. Current steps are identical between profiles.

| Profile | Posts | Host tar ms | Seal ms | Sealed tar ms (before → after) | Render/freeze ms (before → after) | Sealed tar steps | Nested steps |
|---|---:|---:|---:|---:|---:|---:|---:|
| regular | 25 | 17.075 | 0.056 | 16.234 → 14.745 | 14.459 → 13.325 | 542,722 | 465,905 |
| regular | 100 | 56.221 | 0.172 | 61.819 → 61.162 | 57.543 → 53.611 | 1,931,415 | 1,715,830 |
| regular | 200 | 105.059 | 0.335 | 123.280 → 109.640 | 115.150 → 101.561 | 3,784,639 | 3,384,040 |
| accelerated | 25 | 17.280 | 0.056 | 15.934 → 14.321 | 14.374 → 13.443 | 542,722 | 465,905 |
| accelerated | 100 | 61.681 | 0.167 | 61.131 → 57.856 | 59.228 → 53.597 | 1,931,415 | 1,715,830 |
| accelerated | 200 | 105.323 | 0.338 | 117.850 → 111.140 | 109.292 → 102.255 | 3,784,639 | 3,384,040 |

See [corrected CPU benchmark samples](sealed-workspace-fixed-cpu.csv). Timing variation is not evidence of a speedup from metering; the new steps account for previously uncharged input bytes. Native publication code is unchanged. The runner must prevent parent/ancestor renames through the atomic descriptor-relative commit.

## Rename path ownership follow-up

A subtree rename validates all replacement paths before mutation, then inserts each path through the tree-owned cloning boundary. Keep the validated intermediate path without a redundant clone. The final insertion still detaches roots that are slices of larger guest strings. A regression test checks the root and descendant keys and aliases directly.

Apple M1, Go 1.27.4, 100 files plus parent directory, five samples, 100 ms, identical rename steps and content. Before → after medians: **39.849 → 39.569 µs, 19,086 → 16,678 B/op, 612 → 511 allocations, 403 → 403 steps**. Exactly one fewer allocation for each of the 101 moved nodes. Timing is effectively unchanged.

| Sample | Before ns/op | After ns/op | Before B/op | After B/op | Before allocs | After allocs |
|---:|---:|---:|---:|---:|---:|---:|
| 1 | 40057 | 45699 | 19086 | 16679 | 612 | 511 |
| 2 | 40253 | 39569 | 19087 | 16678 | 612 | 511 |
| 3 | 39214 | 38964 | 19086 | 16678 | 612 | 511 |
| 4 | 39548 | 39356 | 19086 | 16678 | 612 | 511 |
| 5 | 39849 | 40151 | 19086 | 16678 | 612 | 511 |

Reproduce from the repository root: `go test -tags nutria_experimental_workspace ./compiler -run "^TestWorkspaceRenameDetachesPath$" -bench "^BenchmarkWorkspaceRenameTree$" -benchmem -benchtime=100ms -count=5`.
