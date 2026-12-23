#!/bin/sh
# Build the exact binary format measured by the size budget.
set -eu
if [ "$#" -ne 3 ]; then
    echo "usage: $0 GOOS GOARCH OUTPUT" >&2
    exit 2
fi
case "$1/$2" in
    darwin/amd64|darwin/arm64|linux/amd64|linux/arm64) ;;
    *) echo "unsupported release target: $1/$2" >&2; exit 2 ;;
esac
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
target_os=$1
target_arch=$2
mkdir -p "$(dirname -- "$3")"
output=$(CDPATH= cd -- "$(dirname -- "$3")" && pwd)/$(basename -- "$3")
export GOENV=off GOTOOLCHAIN=local GOWORK=off GOFLAGS='' GOEXPERIMENT=''
export CGO_ENABLED=0 GOAMD64=v1 GOARM64=v8.0
expected="go$(cat "$root/scripts/release-go-version.txt")"
actual=$(go env GOVERSION)
if [ "$actual" != "$expected" ]; then
    echo "Nutria release builds require $expected, got $actual" >&2
    exit 1
fi
cd "$root"
# Only a clean checkout at an exact release tag claims a released version.
version=$(git describe --tags --exact-match --match 'v[0-9]*' HEAD 2>/dev/null || true)
ldflags='-s -w'
if [ -n "$version" ] && [ -z "$(git status --porcelain)" ] && printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$'; then
    ldflags="$ldflags -X main.releaseVersion=$version"
fi
GOOS=$target_os GOARCH=$target_arch go build -trimpath -buildvcs=true -ldflags="$ldflags" -o "$output" ./cmd/nutria
