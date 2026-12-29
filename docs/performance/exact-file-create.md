# Exact file creation (#88) prototype

Compared against main `ba55d8eaae0f1b0be6160368cdbb6541b0bdfaf0` (the merged ByteLen change). No ordinary benchmarks or release limits are changed.

## Contract and publication

- Exact Linux/macOS script-relative grants only, via `--allow-create=PATH` or `fs.create` in a strict v1 capability policy. Default deny; no read, append, overwrite, directory creation, or test-fixture grant. Existing Go-host `CreateFS` remains separate.
- Valid UTF-8 text, maximum 1 MiB per attempt; maximum 128 per run. Same metering as Go embedding, before I/O. The caller owns the script directory and its ancestors.
- Walk parent directories by descriptor (`O_DIRECTORY|O_NOFOLLOW`). Reject symlinks. Stage the complete, synced, closed file in a private same-parent directory and atomically publish using `linkat`, which cannot overwrite. Clean staged entries on ordinary returns. No multi-file transaction or crash durability claim.
- Grant denial is fatal N3036 with the grant hint only for missing valid grants; recoverable results include `already_exists`, `not_found`, and `io_error`.

```mermaid
flowchart TD
  A[TryCreate path and text] --> B{Valid exact path and grant?}
  B -- no --> C[Fatal denial; hint only for missing grant]
  B -- yes --> D[Validate size and UTF-8; charge attempt and steps]
  D --> E[Walk pinned directory descriptors; reject links]
  E --> F{Existing target?}
  F -- yes --> G[already_exists; leave intact]
  F -- absent --> H[Write and sync private staged file; close]
  H -- failure --> I[Clean staging; no partial target]
  H -- success --> J[Atomic linkat create-if-absent]
  J -- collision or failure --> I
  J -- success --> K[Clean staging; return Success true]
```

Regression tests cover Unicode and empty output, file/flag and policy parity, read/create separation, exact grant hints, path traversal and dangling/parent symlinks, check-only and fixture denial, write failure after partial staging, concurrent publication with exactly one winner, existing-file preservation, 1 MiB and exact budget boundaries, 128 attempts, generated documentation and effects. Native regular/accelerated suites and vet, Go 1.21.13 and 1.26.2 targeted tests, native race checks, actual JS/WASM and WASI descriptor tests passed.

## Ordinary workloads (Apple M1, Go 1.27.4)

Five alternating before/after pairs per profile, 150 ms samples. Same frozen benchmark inputs and checked outcomes. All allocation counts unchanged; step counts for policy workloads unchanged (102 / 496,011). These are control measurements, not a performance feature.

| Workload | Regular before | Regular prototype | Change | Accelerated before | Accelerated prototype | Change |
|---|---:|---:|---:|---:|---:|---:|
| Loop calls | 171.718 µs | 172.370 µs | +0.38% | 185.256 µs | 173.071 µs | -6.58% |
| Word count | 273.064 µs | 273.988 µs | +0.34% | 272.646 µs | 273.502 µs | +0.31% |
| Sales report | 179.099 µs | 178.126 µs | -0.54% | 182.897 µs | 182.319 µs | -0.32% |
| Warm policy step | 1.588 µs | 1.590 µs | +0.13% | 1.638 µs | 1.609 µs | -1.77% |
| 4096 policy transitions | 11.495 ms | 11.563 ms | +0.59% | 11.741 ms | 11.628 ms | -0.96% |

No general performance improvement claimed. Small changes in B/op are timing/allocator noise at this precision.

## Release size (pinned Go 1.27.4 and exact release flags)

Development build, measured before commit. The existing limits are 7.8% regular and 9% accelerated versus the frozen release baseline. Six of eight gates pass. The ARM64 macOS targets exceed their caps; no cap changes are included in this prototype.

| Target | Regular gzip bytes / limit | Accelerated gzip bytes / limit |
|---|---:|---:|
| darwin-amd64 | 3,752,974 / 3,760,603 | 3,797,195 / 3,802,465 |
| darwin-arm64 | **3,461,229 / 3,455,485** | **3,502,680 / 3,493,951** |
| linux-amd64 | 3,698,132 / 3,711,253 | 3,741,834 / 3,752,565 |
| linux-arm64 | 3,344,477 / 3,349,694 | 3,386,356 / 3,386,982 |

The exact signed prototype confirmed macOS ARM64 3,461,231 bytes regular (7.98%) and 3,502,680 bytes accelerated (9.27%). The maintainer approved the smallest rounded gates of 8.0% regular and 9.3% accelerated. The baseline remains unchanged, and the exact signed PR head must pass all eight gates before merging. Scoped directory creation remains separate (#164).
