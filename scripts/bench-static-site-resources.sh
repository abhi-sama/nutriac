#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
case "$(uname -s)" in
  Darwin|Linux) ;;
  *) echo "Static-site resource sampling supports macOS/Linux" >&2; exit 2 ;;
esac
umask 077
tmp="$(mktemp -d "${TMPDIR:-/tmp}/nutria-static-site.XXXXXX")"
trap 'rm -rf -- "$tmp"' EXIT
export GOMAXPROCS=1 CGO_ENABLED=0
export NUTRIA_BENCH_BIN="$tmp/nutria"
export NUTRIA_STATIC_SITE_CLI_RESOURCES=1
case "${NUTRIA_BENCH_PROFILE:-regular}" in
    regular) tags="" ;;
    accelerated) tags="$(cat scripts/accelerated-build-tags.txt)" ;;
    *) echo "Unknown benchmark build profile" >&2; exit 2 ;;
esac
printf '# interpreter checkout: %s\n' "$(git rev-parse HEAD)"
printf '# toolchain: %s\n' "$(go version)"
printf '# system: %s\n' "$(uname -sm)"
printf '# profile tags: %s; GOMAXPROCS=1 CGO_ENABLED=0\n' "${tags:-none}"
go build -tags "$tags" -o "$NUTRIA_BENCH_BIN" ./cmd/nutria
go test -tags "$tags" ./compiler -run '^TestStaticSiteCLIResources$' -count=1 -v
