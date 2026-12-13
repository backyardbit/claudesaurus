#!/bin/bash
# Compare elapsed time and peak RSS of identical native replay runs.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ $(uname -s) != Darwin ]]; then
  echo 'Run on the Mac, optionally naming a remote Rex host.' >&2
  exit 1
fi
/usr/bin/time -l node bin/claudesaurus.mjs "$@" --check
