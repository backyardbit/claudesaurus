#!/bin/sh
# Rex can start this wrapper again in any directory, including a new worktree.
set -eu
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
out="$here/../../internal/page/cef/out"
export CLAUDESAURUS_RENDERER="${CLAUDESAURUS_RENDERER:-native}"
export CLAUDESAURUS_LAUNCHER="$here/dev-run.sh"
export REX_CONFIG="$out/dev-rex/init.lua"
unset CLAUDESAURUS_ENTRY CLAUDESAURUS_PACKAGED CLAUDESAURUS_OWNER_PID
exec "$out/claudesaurus.app/Contents/MacOS/claudesaurus" "$@"
