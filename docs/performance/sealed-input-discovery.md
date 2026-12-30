# Sealed workspace discovery (#162)

Five samples of five iterations, Apple M1; ordinary runtime with the
experimental workspace tag. Both modes materialize the same frozen synthetic
post templates from #166 and #168. The additive discovery variant derives
post paths from `workspace.ListInputs("content")`, replacing the explicit
JSON post manifest and skipping the draft input by pattern. The pinned
original renderer and golden oracles are unchanged. Acquisition includes
trusted host selection, complete digest checks and snapshot sealing. Run
includes acquisition + isolated rendering + frozen manifest parity check,
not actual publication or cold process startup.

| Posts | Explicit acquisition | Discovery acquisition | Explicit run | Discovery run | Explicit → discovered billed steps |
|---:|---:|---:|---:|---:|---:|
| 25 | 1.358 ms | 1.350 ms | 13.945 ms | 14.087 ms | 465,889 → 465,972 |
| 200 | 8.169 ms | 8.528 ms | 106.944 ms | 106.729 ms | 3,384,024 → 3,384,883 |

At 200 posts, acquisition allocations 3,013 → 4,086 and ~1.07 → 1.12 MB
cumulative bytes; full-run allocations 1,257,473 → 1,257,008 and ~143.15 →
143.28 MB. These figures are not peak RSS; no universal speedup is claimed.
The 200-post acquisition increase is ~0.36 ms, with end-to-end time inside
sample variation and only 859 additional billed steps (0.025%).
For 7 posts the independent 24-file golden oracle passed (52,769 bytes);
for 200 all 217 files and 491,982 output bytes matched the explicit baseline.
The snapshot identities differ intentionally: the new listing authority is
bound to the sealed result.

Reproduce from repo root:

```sh
go test -tags nutria_experimental_workspace ./cmd/nutria -run '^TestWorkspaceCLIDiscoveryStaticSiteParity$' -v
go test -tags nutria_experimental_workspace ./cmd/nutria -run '^$' \
  -bench '^BenchmarkWorkspaceCLIDiscovery$' -benchtime 5x -count=5 -benchmem
```

Raw: [sealed-input-discovery-m1.txt](sealed-input-discovery-m1.txt).

## Review follow-up

The runner and sealer use one canonical listing digest implementation; the
runner deliberately preflights expected listing identity before acquiring data,
while sealing independently verifies it. The shared source/data file ceiling
is now exported through the experimental Go API. Acquired source descriptor
identities are compared against data identities before reading, rejecting
case-insensitive aliasing without additional stat calls. Aggregate
cross-directory scan, listing and readable file ceilings and nested listing
authority have permanent tests.

The additional same-machine five-by-five cohort preserved all exact outputs
and billed steps. 200-post acquisition: explicit 8.613 ms, discovery
8.976 ms; acquisition allocation counts 3,013 and 4,084 respectively.
Full-run medians 117.128 and 112.727 ms were noisy (including a 153 ms
sample); no speedup is claimed or inferred. Raw:
[sealed-input-discovery-review-m1.txt](sealed-input-discovery-review-m1.txt).
