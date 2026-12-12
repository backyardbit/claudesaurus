# The runtime download, and what a Go build still needs of it

The TypeScript app is installed in two steps. Homebrew installs only the built app (`bin/`,
`dist/`, `rex/`, `package.json`, the lockfile). On its first run, or with `claudesaurus --setup`,
the launcher copies those files to `~/.local/share/claudesaurus/<version>/` and runs
`npx --yes pnpm@9.15.4 install --prod --frozen-lockfile --config.side-effects-cache=false` there
(`prepareRuntime` in `bin/runtime.mjs`). That is the "runtime download": about a minute, and what
the README's install section describes.

## What that download fetches, and whether a Go build needs it

| Fetched by the Node runtime's `pnpm install`                             | Used for                           | A Go build                                                                                                                                                                                                                |
| ------------------------------------------------------------------------ | ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `@zenbu-labs/pixel` and its Electron (about 250 MB)                      | Drawing the page into the terminal | Not needed. The renderer is part of the program (`internal/term` and the HTML engine still to be chosen). If the chosen engine is itself a download, it comes in through the launcher's `Prepare` seam, not through pnpm. |
| `react` and the bundled pages' other runtime dependencies                | The chat and viewer pages          | Not needed as a download: the pages are assets of the build.                                                                                                                                                              |
| `@agentclientprotocol/claude-agent-acp` (which brings Claude Code's SDK) | Starting Claude                    | Still needed in some form. It is a Node program, so the agent package has to decide how a Go build gets and runs it: an `npx` start as other npm agents get, or a fetched release. Nothing in this package fetches it.    |
| pnpm itself (through `npx`)                                              | Installing the above               | Not needed.                                                                                                                                                                                                               |
| Node                                                                     | Running all of it                  | Not needed by the launcher, the updater or the viewer. Only Node-based agents need it, which is why `CLAUDESAURUS_NODE` is passed on when the user sets it and never set by the Go launcher.                              |

So of `bin/runtime.mjs`:

- `runtimeHome`, `isSemver`, `compareVersions`, `isInsideDir`, `latestInstalledVersion` and
  `pruneOldVersions` are used as they were (`runtime.go`). The runtime home keeps its layout, one
  folder per version, so a Go version and an older Node version can sit side by side and pruning
  treats both alike.
- `electronIntact` and `isRuntimeReady` only describe a Node runtime folder. They are ported
  (`ElectronIntact`, `IsRuntimeReady`) so the Node layout of the updater behaves as it did, but a
  Go launcher asks `IsGoRuntimeReady` instead: a version folder is ready when it holds an
  executable `bin/claudesaurus`.
- `prepareRuntime` is ported (`PrepareRuntime`) and tested, but the Go launcher does not call it:
  a Go build has nothing to copy or install for itself and runs from where it is. It is there for
  a launcher that must still set up a Node runtime during the move to Go, and it shows what a
  `Prepare` seam has to do (stage, install, verify, rename into place, prune).
- The repair of a damaged Electron (`... has a damaged copy of Electron. Setting it up again`)
  goes with Electron.

## What is still downloaded

- **Agent binaries**: `InstallBinary` (`install.go`), unchanged from `src/main/install.ts`: into
  `~/.cache/claudesaurus/agents/<id>/<version>/`, checked against the registry's SHA-256,
  unpacked with the system's `unzip` or `tar`.
- **Newer releases of Claudesaurus**: `internal/updater`, one program per platform. See
  `internal/updater/PACKAGING.md`.

## Rex's palette actions

`rexactions.go` writes the same two files as `bin/rex-actions.mjs`, byte for byte. The plugin is
embedded in the program (`claudesaurus.lua`, a copy of `rex/claudesaurus.lua` that a test keeps in
step), since a Go install has no `rex/` folder beside it. `testdata/rexdiff.sh` compares the two
launchers' files in a temp home.
