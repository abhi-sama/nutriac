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
GOOS=$target_os GOARCH=$target_arch go build -trimpath -buildvcs=true -ldflags='-s -w' -o "$output" ./cmd/nutria
