#!/bin/bash
# Compares what the TypeScript launcher and the Go launcher leave in Rex's config folder.
#
# Run from the repository's root, with node and go on PATH and after `pnpm install`:
#
#   go/internal/install/testdata/rexdiff.sh
#
# Each scenario starts both launchers from the same seeded temp home (HOME, XDG_CONFIG_HOME,
# XDG_DATA_HOME and XDG_CACHE_HOME all inside it), with a stand-in `rex` first on PATH that only
# logs how it was called. It then compares init.lua, the installed plugin, the reload call,
# stderr, stdout and the exit status. Nothing outside the temp folder is read or written.
#
# CLAUDESAURUS_LAUNCHER is set to the same value for both, because the command the palette
# actions start is otherwise `node bin/claudesaurus.mjs` for one and the Go program for the
# other. The last scenario leaves it unset to show that this is the only difference.
set -u
REPO=$(pwd)
[ -f "$REPO/bin/claudesaurus.mjs" ] && [ -f "$REPO/go/go.mod" ] || { echo "run this from the repository's root" >&2; exit 2; }
WORK=$(mktemp -d "${TMPDIR:-/tmp}/claudesaurus-rexdiff.XXXXXX") || exit 2
trap 'rm -rf "$WORK"' EXIT

mkdir -p "$WORK/gobin/bin" "$WORK/fakebin"
(cd "$REPO/go" && go build -o "$WORK/gobin/bin/claudesaurus" ./cmd/claudesaurus) || exit 2
cat > "$WORK/fakebin/rex" <<'REX'
#!/bin/sh
echo "$* token=${OSC7577_TOKEN-unset}" >> "$REX_LOG"
REX
chmod +x "$WORK/fakebin/rex"
NODE_DIR=$(dirname "$(command -v node)")
T=$WORK/home
LAUNCHER=
REX_CONFIG_FILE=
different=0

run() { # run <ts|go> <args...>: one launcher, in the temp home
  local impl=$1; shift
  local prog=("$WORK/gobin/bin/claudesaurus")
  [ "$impl" = ts ] && prog=(node "$REPO/bin/claudesaurus.mjs")
  local extra=()
  [ -n "$LAUNCHER" ] && extra+=("CLAUDESAURUS_LAUNCHER=$LAUNCHER")
  [ -n "$REX_CONFIG_FILE" ] && extra+=("REX_CONFIG=$REX_CONFIG_FILE")
  env -i HOME="$T" XDG_CONFIG_HOME="$T/.config" XDG_DATA_HOME="$T/.local/share" XDG_CACHE_HOME="$T/.cache" \
    PATH="$WORK/fakebin:$NODE_DIR:/usr/bin:/bin" REX_LOG="$T/rex.log" OSC7577_TOKEN=secret \
    "${extra[@]}" "${prog[@]}" "$@" > "$T/stdout.txt" 2> "$T/stderr.txt"
  echo "exit=$?" >> "$T/stdout.txt"
  sleep 1 # the reload is not waited for
}

scenario() { # scenario <name> <seed function> <args...>
  local name=$1 seed=$2 impl; shift 2
  for impl in ts go; do
    rm -rf "$T"; mkdir -p "$T"
    $seed
    run "$impl" "$@"
    rm -rf "$WORK/out-$impl"; mkdir -p "$WORK/out-$impl"
    [ -d "$T/.config" ] && cp -a "$T/.config" "$WORK/out-$impl/config"
    [ -d "$T/custom" ] && cp -a "$T/custom" "$WORK/out-$impl/custom"
    cp "$T/stderr.txt" "$WORK/out-$impl/stderr.txt"
    [ -f "$T/rex.log" ] && cp "$T/rex.log" "$WORK/out-$impl/rex.log"
    # stdout names the app's root, which is a checkout for one and a build folder for the other
    sed -e "s|is ready in .*|is ready in ROOT|" "$T/stdout.txt" > "$WORK/out-$impl/stdout.txt"
  done
  if diff -r "$WORK/out-ts" "$WORK/out-go" > "$WORK/diff.txt"; then
    echo "SAME  $name  ($(cd "$WORK/out-go" && find . -type f | sort | tr '\n' ' '))"
  else
    echo "DIFF  $name"; sed -e "s|$WORK|WORK|g; s|$REPO|REPO|g" "$WORK/diff.txt" | cut -c1-260
    different=$((different + 1))
  fi
}

old_block() {
  printf -- '-- >>> claudesaurus >>>\n-- Added by Claudesaurus, which keeps it up to date; `claudesaurus --remove-rex-actions` removes it.\ndofile("/old/plugins/claudesaurus/init.lua").setup({ command = { "/old/node", "/old/claudesaurus.mjs" } })\n-- <<< claudesaurus <<<\n'
}
seed_none() { :; }
seed_empty() { mkdir -p "$T/.config/rex"; }
seed_emptyfile() { mkdir -p "$T/.config/rex"; : > "$T/.config/rex/init.lua"; }
seed_blankfile() { mkdir -p "$T/.config/rex"; printf ' \n\t\n\n' > "$T/.config/rex/init.lua"; }
seed_existing() { mkdir -p "$T/.config/rex"; printf 'rex.theme = "dark"\nrex.keys = {}\n\n\n' > "$T/.config/rex/init.lua"; }
seed_nonewline() { mkdir -p "$T/.config/rex"; printf 'rex.theme = "dark"' > "$T/.config/rex/init.lua"; }
seed_block() {
  mkdir -p "$T/.config/rex/plugins/claudesaurus"
  printf -- '-- old plugin\n' > "$T/.config/rex/plugins/claudesaurus/init.lua"
  { printf 'before()\n\n'; old_block; printf 'after()\n'; } > "$T/.config/rex/init.lua"
}
seed_blockatend() { mkdir -p "$T/.config/rex"; { printf 'before()\n'; old_block; } > "$T/.config/rex/init.lua"; }
seed_current() { seed_block; run ts --setup; rm -f "$T/rex.log"; }
seed_removed() {
  mkdir -p "$T/.config/rex"
  printf 'before()\n-- >>> claudesaurus >>>\n-- Removed by `claudesaurus --remove-rex-actions`. Delete these lines to have Claudesaurus add\n-- its command palette actions again.\n-- <<< claudesaurus <<<\n' > "$T/.config/rex/init.lua"
}
seed_custom() { mkdir -p "$T/custom"; printf 'custom()\n' > "$T/custom/my.lua"; }

LAUNCHER=/opt/homebrew/bin/claudesaurus
scenario "install: no Rex config folder"                seed_none       --setup
scenario "install: empty config folder"                 seed_empty      --setup
scenario "install: empty init.lua"                      seed_emptyfile  --setup
scenario "install: init.lua of blank lines"             seed_blankfile  --setup
scenario "install: existing config"                     seed_existing   --setup
scenario "install: existing config, no last newline"    seed_nonewline  --setup
scenario "install: config with an older block"          seed_block      --setup
scenario "install: config that ends with the block"     seed_blockatend --setup
scenario "install: config that has this very block"     seed_current    --setup
scenario "install: config with a removed block"         seed_removed    --setup
scenario "remove: no Rex config folder"                 seed_none       --remove-rex-actions
scenario "remove: empty config folder"                  seed_empty      --remove-rex-actions
scenario "remove: existing config"                      seed_existing   --remove-rex-actions
scenario "remove: config with the block"                seed_block      --remove-rex-actions
scenario "remove: config with a removed block"          seed_removed    --remove-rex-actions
REX_CONFIG_FILE=$T/custom/my.lua
scenario "install: a config named by REX_CONFIG"        seed_custom     --setup
scenario "remove: a config named by REX_CONFIG"         seed_custom     --remove-rex-actions
REX_CONFIG_FILE=
LAUNCHER='/Users/a b/"q"\bin/claudesaurus'
scenario "install: a launcher path with a space, a quote and a backslash" seed_block --setup
LAUNCHER='/opt/$& and $$/claudesaurus'
scenario "install: a launcher path with dollar signs, over a block" seed_block --setup
unexpected=$different

LAUNCHER=
echo
echo "Without CLAUDESAURUS_LAUNCHER the command differs, as it must (node and the script, or the program):"
scenario "install: empty config folder, each launcher's own command" seed_empty --setup

echo
if [ "$unexpected" -eq 0 ]; then
  echo "All scenarios with the same launcher command gave the same files."
else
  echo "$unexpected scenarios differ."
fi
exit "$unexpected"
