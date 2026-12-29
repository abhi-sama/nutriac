# ADR-0015: Fixed per-target compressed release-size baseline

**Status:** Accepted (8.0% regular and 9.3% accelerated approved for #88)

## Context

Feature additions consume binary-size headroom gradually; raw executable
length alone can hide changes in compressed code and metadata. Resetting a
baseline on every release eliminates a meaningful long-term bound.

## Decision

Measure the executable itself with Go's deterministic level-9 gzip, without
archive headers, docs or timestamps. Use the patch-pinned Go toolchain and
identical stripped build settings; retain actual Git provenance for the release.
Check each of Darwin/Linux AMD64/ARM64 against a fixed reviewed baseline plus
7.7%, then explicitly approved 7.8% for compact match arms and 8.0% for exact CLI file creation (#88). Only explicitly accepted growth (e.g. the pinned timezone data) advances
baselines. The increases from 5 to 6, 7, 7.5, 7.7, 7.8, and 8.0 percent leave the existing baselines untouched. Use integer basis points to enforce the fractional limit exactly, rounding down to whole bytes. The separate accelerated limit was 9%; the maintainer approved 9.3% for #88 after measuring the exact signed prototype on all four targets. Neither baseline nor compression changed.

## Alternatives considered

Raw file size, rolling baselines, alternate compression or disabling inlining
across the compiler. A broad no-inline diagnostic trial recovered bytes but
slowed hot loops; it was not adopted. Targeted cold-helper experiments are
separate measurements rather than release build flags.

## Consequences and evidence

17 matched Go 1.27.4 non-VCS snapshots measured Darwin ARM64 growth
169,613 compressed bytes from v0.34.3 to the return-check merge; datetime
+64,532, REPL v0.38→0.40 +29,955, effect inspection/refinement +19,734,
return contracts +3,386. The last added 5,936 text and 2,411 PC-table bytes
without changing raw file length. Non-VCS attribution is not a substitute for
the exact signed release build. PR #50 CI passed all targets with 28,761 bytes
of Darwin ARM64 headroom.

## References

[Release-size guide](../release-size.md), [PR #50](https://github.com/nutria-lang/nutriac/pull/50),
[fixed baseline](../../scripts/release-size-baseline.json), [gate](../../scripts/check-release-size.sh), [checker](../../internal/cmd/checkbinaries/main.go).
