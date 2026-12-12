#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
root="$HOME/.cache/claudesaurus-skia/m144"
export CGO_CXXFLAGS="-I$root"
export CGO_LDFLAGS="-L$root/out/Release-macos-arm64"
export GOMAXPROCS=2
go run -tags skia ./cmd/text-spike "$@"
