# Release binary size budget

CI rejects a regular executable whose compressed size is more than **8.4% above the reviewed baseline** for its target. It checks macOS and Linux, each on AMD64 and ARM64, independently. The baseline is fixed rather than rolling with the preceding commit, so a series of small increases cannot bypass the budget.

The metric is the executable alone, compressed with Go's `compress/gzip` at level 9, without a timestamp or filename. It does not count examples, documentation, tar headers, or differences between system gzip versions. CI and release preparation use the same patch-pinned Go toolchain and stripped linker flags, so the comparison measures a reproducible release payload rather than fluctuating GitHub Runner features or host tools.

## Why 8.4%?

Rebuilding v0.24.0 through v0.27.0 with the same Go 1.27.4 toolchain and stripped build settings changed the compressed size by less than 0.7% on every target. The initial 5% budget was later raised to 6% following the binary-size audit through v0.45.0 and static return contracts. The tolerance was then raised to 7% to accommodate regular typed parallel collection transforms, based on a measured candidate build. The tolerance rose to 7.5% for graduated typed conditional callbacks (ADR 0037), then to 7.7% for the measured membership operators (ADR 0047), and to 7.8% for compact match arms (ADR 0048). The maintainer approved 8.0% regular and 9.3% accelerated for exact CLI file creation (#88), following measured macOS ARM64 growth of 7.98% and 9.27%. For native LSP documentation and parameter hints (#189), the maintainer approved 8.4% regular and 9.7% accelerated after measured macOS ARM64 growth of 8.33% and 9.64%. With the unchanged reviewed baselines, the regular budget allows approximately 255–286 KiB per target. The baseline remains fixed; none of these increases is a rebaseline. The original unstripped v0.27.0 Intel Mac executable measured 94.85% above the stripped baseline and failed the gate.

## Build and check the files you will package

Install the version in `scripts/release-go-version.txt`. From a clean checkout at the signed release commit:

```sh
out=$(mktemp -d)
for target in darwin-amd64 darwin-arm64 linux-amd64 linux-arm64; do
    scripts/build-release-binary.sh "${target%-*}" "${target#*-}" "$out/nutria-$target"
done
scripts/check-release-size.sh "$out"
```

Put those same executables in their platform archives; do not rebuild them with a separate command. Verify and smoke-test the downloadable archives as usual. Both scripts fail if the installed Go version differs from the release pin. The builder sets `CGO_ENABLED=0`, uses `-trimpath -ldflags='-s -w'`, and keeps the build's Git revision metadata. A clean checkout at an exact `vMAJOR.MINOR.PATCH` tag also embeds that version via the linker; verify `nutria --version` against the release tag before publishing.

If the gate fails, check the build flags and toolchain first. Change `scripts/release-size-baseline.json` only in a reviewed change for explainable, accepted growth (or a deliberate toolchain update). To print new measurements, with the same pinned Go version in use:

```sh
go run ./internal/cmd/checkbinaries -print-baseline "$out"
```

This prints values for review and does not change the budget file. Do not replace or retag already published artifacts.

## Separate experimental accelerated edition

The accelerated native edition uses the three tags listed in
`scripts/accelerated-build-tags.txt`. It includes the fused VM, typed numeric
loops, explicit parallel collection transforms, and typed conditional callbacks (also available in regular builds).
It excludes LLVM, self-tail-call optimization, JSONPath, and WASI packaging.
It is separately installable and has its own fixed **9.7%** gate against exactly
the same baseline; the regular build has its own 8.4% gate.

```sh
out=$(mktemp -d)
for target in darwin-amd64 darwin-arm64 linux-amd64 linux-arm64; do
    scripts/build-release-binary.sh --accelerated "${target%-*}" "${target#*-}" "$out/nutria-accelerated-$target"
done
scripts/check-release-size.sh --accelerated "$out"
```

Package those exact binaries as `nutria-accelerated` in separate
`nutria-accelerated-vX.Y.Z-$target.tar.gz` archives with LICENSE, NOTICE and
licenses. Publish a separate `SHA256SUMS-accelerated` manifest and update
`Formula/nutria-accelerated.rb` in the Homebrew tap. Do not change the stock
assets or formula. The separate CI job uses the same script and exact tags.

```sh
brew install nutria-lang/brew/nutria-accelerated
nutria-accelerated --experimental-vm main.nutria
```

The hybrid executor requires explicit opt-in on native script runs; conditional
collection specialization is compiled in. All other CLI operations keep
their usual interfaces. See [ADR 0043](adr/0043-separate-accelerated-edition.md).

## Datetime and bundled time-zone data

The datetime change bundles pinned IANA 2026c zone rules so native and
WASM runs need no host zone database. Under Go 1.27.4, the stripped
executables grew by the amounts below relative to v0.41.0. The fixed
baselines advance by only that measured change, not to the current
binary sizes. This preserves pressure from prior growth and leaves
the then-current 5% threshold and the measurement procedure unchanged. The later 6%, 7%, 7.5%, 7.7%, 7.8%, 8.0%, and 8.4% tolerances apply to these same reviewed baselines.

| Target | v0.41.0 gzip bytes | Datetime gzip bytes | Accepted delta | Updated baseline |
| --- | ---: | ---: | ---: | ---: |
| darwin-amd64 | 3,552,815 | 3,623,430 | +70,615 | 3,488,500 |
| darwin-arm64 | 3,264,808 | 3,329,255 | +64,447 | 3,205,460 |
| linux-amd64 | 3,505,239 | 3,575,069 | +69,830 | 3,442,721 |
| linux-arm64 | 3,155,006 | 3,225,484 | +70,478 | 3,107,323 |
