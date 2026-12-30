# Sealed workspace CLI follow-up (#164)

The CLI uses the same in-memory engine and trusted publisher as PR #170. It
adds descriptor-relative input acquisition, strict runner-owned manifests,
and either preview, digest confirmation or declarative publication. It does
not expose the guest to a live filesystem.

## Measured scope

Apple M1, five samples of five iterations each, opt-in workspace tag, frozen
synthetic #166 content and #168 ByteLen archive. A copied Main selects only
the nested-output branch (so its steps differ from the older multi-mode
benchmark by 16). Seven-post publication matched all 24 independent
golden per-file hashes, 52,769 bytes, 166,058 steps. No private Reed content
was included. The Go and CLI preview benchmark run the same nested branch,
with the same input bytes and limits. CLI preview includes manifest
decoding, descriptor-relative file reads, sealing and JSON reporting;
Go run starts from an already sealed snapshot and validates its manifest.
These are in-process CLI measurements, not cold process startup or physical
publication measurements.

| Posts | Acquire + seal | Sealed Go run | CLI preview | Same billed steps |
|---:|---:|---:|---:|---:|
| 25 | 1.566 ms | 12.562 ms | 14.655 ms | 465,889 |
| 200 | 8.400 ms | 113.485 ms | 119.989 ms | 3,384,024 |

Median allocations: 25 posts 747 (acquire/seal), 172,740 (Go run),
173,964 (CLI); 200 posts 4,280, 1,254,463 and 1,260,814 respectively.
Cumulative allocated bytes at 200 posts: 1.45 MB acquisition, 142.15 MB
sealed Go, 143.94 MB CLI. These are not peak resident memory. The 200-post
Go samples include a slow outlier (201 ms); treat the medians as local
observations, not a universal speed claim. Publication cost was measured
in the core workspace report and is not claimed to improve here.

Reproduce from the repository root:
```sh
go test -tags nutria_experimental_workspace ./cmd/nutria -run '^TestWorkspaceCLIStaticSitePublication$' -v
go test -tags nutria_experimental_workspace ./cmd/nutria -run '^$' \
  -bench '^BenchmarkWorkspaceCLI$' -benchtime 5x -count=5 -benchmem
```
Raw samples: [workspace-cli-m1.txt](raw/workspace-cli-m1.txt).

## Deferred review finding: prefix-scan metering

The bounded flat-tree implementation now charges length units for every path
inspected by rename and directory removal, as listing already did. The complete
scan cost is charged before inspecting prefixes or allocating replacement names,
including on early conflict; a one-less budget leaves the tree unchanged.
Same-session Apple M1 five-by-100-iteration rename benchmark: 100-file tree,
72.460 → 76.897 µs median (samples varied substantially), 511 allocations and
16,876 allocated bytes unchanged. The deterministic billed steps intentionally
increase from 403 to 604 (201 additional units for the 101 existing paths).
The nested static-site fixture does not use rename/removal and its steps and
exact hashes are unchanged. This correctness fix is not a speed optimization.

## Review hardening

Linux now pins the regular inode before data-open via kernel procfs; Darwin
requires explicit trusted acquisition and checks selected directory ownership
and group/world write bits. Control paths are rejected before normalization.
Approval input uses bounded cancellable descriptor polling without a lingering
reader or read-ahead. The same five-by-five M1 benchmark after these changes:

| Posts | Acquire + seal | Sealed Go run | CLI preview | Billed steps (both) |
|---:|---:|---:|---:|---:|
| 25 | 1.399 ms | 12.738 ms | 14.142 ms | 465,889 |
| 200 | 9.429 ms | 101.366 ms | 111.092 ms | 3,384,024 |

The cohorts have different host timing variance; no speedup is claimed.
Effective guest outputs, hashes and steps remain unchanged. Raw samples:
[workspace-cli-hardened-m1.txt](raw/workspace-cli-hardened-m1.txt).

## Policy preflight and exact-size input reads

Malformed policy extensions and destination syntax fail before acquiring or
executing the guest. Interactive approval binds the manifest, destination,
parent identity and a fresh nonce rather than the reusable preview digest.
Acquisition reuses descriptor metadata, including modification/change times,
and reserves the validated size plus one byte to detect growth. Exact-size
reads fail on shrink/growth. The same local five-by-five M1 acquisition cohort:

| Posts | Prior acquisition | Updated acquisition | Allocations before → after | Allocated bytes before → after |
|---:|---:|---:|---:|---:|
| 25 | 1.399 ms | 1.329 ms | 747 → 541 | 252,627 → 189,795 |
| 200 | 9.429 ms | 8.023 ms | 4,285 → 3,017 | 1,475,667 → 1,092,502 |

About 28–30% fewer acquisition allocations; guest billed steps unchanged.
Time medians are separate local cohorts, not universal speed claims.
Full CLI preview medians 14.231/109.294 ms for 25/200 posts. Raw samples:
[workspace-cli-preflight-m1.txt](raw/workspace-cli-preflight-m1.txt).
