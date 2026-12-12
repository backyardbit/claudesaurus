#!/bin/sh
# The CEF renderer as a spec/golden/capture.mjs target:
#
#   go/internal/page/cef/build.sh
#   node spec/golden/capture.mjs --target go/cmd/page-demo/golden-target.sh --out /tmp/actual
#   node spec/golden/capture.mjs --compare /tmp/actual
#
# Extra arguments go to "page-demo golden" (e.g. -gpu=false). It needs Playwright's clock
# source, which it takes from the playwright-core capture.mjs installs (1.65, in .tmp/golden-tools-165).
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
tools="$root/.tmp/golden-tools-165"
clock="${GOLDEN_CLOCK:-$root/.tmp/golden-clock-165.js}"
if [ ! -f "$clock" ]; then
  if [ ! -d "$tools/node_modules/playwright-core" ]; then
    mkdir -p "$tools"
    [ -f "$tools/package.json" ] || echo '{"private":true}' >"$tools/package.json"
    (cd "$tools" && npm install --no-audit --no-fund playwright-core@1.65.0 >&2)
  fi
  node -e '
    const fs = require("fs");
    const s = fs.readFileSync(process.argv[1], "utf8");
    const at = s.indexOf("source = ", s.indexOf("generated/clockSource.ts")) + 9;
    const literal = s.slice(at, s.indexOf("\n", at)).replace(/;$/, "");
    fs.writeFileSync(process.argv[2], new Function("return " + literal)());
  ' "$tools/node_modules/playwright-core/lib/coreBundle.js" "$clock"
fi
exec "$root/go/internal/page/cef/out/page-demo.app/Contents/MacOS/page-demo" golden -repo "$root" -clock "$clock" "$@"
