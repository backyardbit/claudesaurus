#!/bin/bash
set -eu
cd "$(dirname "$0")/../.."
export GOMAXPROCS=3
# Reuse the standard helper bundle and its symlink to CEF.
roots=("$PWD"/internal/page/cef/third_party/cef_binary_*_macosarm64_minimal)
export CEF_ROOT="${CEF_ROOT:-${roots[0]}}"
test -d "$CEF_ROOT" || { echo "Missing local CEF distribution" >&2; exit 1; }
# The helper builder passes only -tags cef. Replace its entry point with
# the native build after the framework and helpers have been installed.
internal/page/cef/build.sh ui-media ./cmd/page-demo
nice go build -p 3 -tags skia,native,cef -o internal/page/cef/out/ui-media.app/Contents/MacOS/ui-media ./cmd/ui-media
