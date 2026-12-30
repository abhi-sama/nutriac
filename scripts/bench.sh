#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
umask 077
tmp="$(mktemp -d "${TMPDIR:-/tmp}/nutria-bench.XXXXXX")"
trap 'rm -rf -- "$tmp"' EXIT
export GOMAXPROCS=1 CGO_ENABLED=0
export NUTRIA_BENCH_BIN="$tmp/nutria"
profile="${NUTRIA_BENCH_PROFILE:-regular}"
case "$profile" in
  regular) tags="" ;;
  accelerated) tags="$(cat scripts/accelerated-build-tags.txt)" ;;
  *) printf 'Unknown benchmark build profile: %s\n' "$profile" >&2; exit 2 ;;
esac
# Set the same tags on both the CLI and test binary. Runtime VM activation
# remains an explicit opt-in, not a consequence of linking the tags.
printf '# build profile: %s (tags: %s)\n' "$profile" "${tags:-none}"

printf '# interpreter checkout: %s\n' "$(git rev-parse HEAD)"
printf '# toolchain: %s\n' "$(go version)"
printf '# system: %s\n' "$(uname -sm)"
if [[ "$(uname -s)" == Darwin ]]; then
  printf '# macOS: %s\n' "$(sw_vers -productVersion)"
fi
printf '# GOMAXPROCS=1 CGO_ENABLED=0; CLI build excluded\n'
go build -tags "$tags" -o "$NUTRIA_BENCH_BIN" ./cmd/nutria
go test -tags "$tags" ./compiler -run '^$' -bench '^(BenchmarkNutria|BenchmarkStaticSite|BenchmarkStaticSiteByteLen)$' -benchtime=250ms -count=7 -cpu=1 "$@"
