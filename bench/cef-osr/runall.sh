#!/bin/bash
# Runs all five corpus pages through ./run, one at a time, after one warm-up
# run (the first launch after a build pays ~2 s of macOS code-signature checks).
# Usage: runall.sh <out dir> [extra run args, e.g. --mode cpu]
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
corpus="$(cd "$here/../corpus" && pwd)"
out="$1"; shift
mkdir -p "$out"
"$here/run" --page "$corpus/d3-chart.html" --out "$(mktemp -d)" --seconds 1 "$@" >/dev/null 2>&1
for page in katex d3-chart canvas-anim tailwind-mock scroll-long; do
  if pgrep -f cefbench >/dev/null; then echo "leftover cefbench process" >&2; exit 1; fi
  "$here/run" --page "$corpus/$page.html" --width 800 --height 600 --scale 2 --out "$out" "$@" 2>>"$out/stderr.log" >/dev/null
  sleep 2
done
if pgrep -f cefbench >/dev/null; then echo "leftover cefbench process" >&2; exit 1; fi
