# Packaging a Go release

How a Go build of Claudesaurus is released, installed and updated, and what changes from the
TypeScript app's packaging (`scripts/package.mjs`, `packaging/claudesaurus.rb`).

## One program per platform

A release is one archive per platform, attached to the GitHub release:

    claudesaurus-<version>-<os>-<arch>.tar.gz

with Go's names for both: `darwin` or `linux`, `arm64` or `amd64` (`updater.GoAssetName`). Each
archive holds one top folder, as the TypeScript app's does, so `tar --strip-components=1` still
unpacks it:

    claudesaurus-<version>-<os>-<arch>/
      bin/claudesaurus        the program
      dist/ui, dist/pr, dist/projects
                              the built pages (`pnpm build`), which the renderer loads
      rex/claudesaurus.lua    optional: lets an older launcher install this version's plugin
      README.md, LICENSE

The program is built with the version and the release mark set:

    CGO_ENABLED=<0 or 1> GOOS=<os> GOARCH=<arch> go build -trimpath [-tags cef] \
      -ldflags "-s -w \
        -X github.com/backyardbit/claudesaurus/go/internal/launcher.Version=<version> \
        -X github.com/backyardbit/claudesaurus/go/internal/launcher.Release=1" \
      -o bin/claudesaurus ./cmd/claudesaurus

**macOS archives are built on a Mac with `CGO_ENABLED=1` and `-tags cef`.** The page's renderer
is CEF (`internal/page/cef`), which is linked in by that tag and reached through cgo, and the terminal engine's shared memory
frames go through cgo there too (`internal/term/shm_darwin.go`). A `darwin` build without cgo
still compiles, which is what lets `GOOS=darwin go vet` and `go build` run as a check on another
machine, but it is not a release: it has no renderer, and it sends frames through temp files
(`internal/term/NOTES.md`). So a `darwin` archive cannot be cross-compiled from Linux.

The `linux` archives need no cgo for anything in the tree today (shared memory there is a file in
`/dev/shm`) and can be built with `CGO_ENABLED=0`, until the renderer is built for Linux as well.

What CEF itself adds to an archive (its framework and helper programs, and how they are signed)
is the renderer's to settle and is not written down here yet.

`Release=1` is what makes a build "packaged": it hands over to a newer installed version at
start, and it keeps itself up to date. A plain `go build` or `go run` counts as running from
source and does neither, as a TypeScript checkout with `node_modules` does.
`CLAUDESAURUS_PACKAGED=1` still forces it.

GitHub records each asset's SHA-256 as its `digest`, which the updater checks. The tag stays
`v<version>`.

## The Homebrew formula

`packaging/claudesaurus.rb` changes in three ways:

- `depends_on "node"` goes. Nothing in the launcher, the updater or the viewer runs on Node.
- The wrapper script goes. Today `bin/claudesaurus` is a shell script that sets
  `CLAUDESAURUS_LAUNCHER` and runs `node libexec/bin/claudesaurus.mjs`. A Go formula installs the
  program itself: `bin.install "bin/claudesaurus"`. The Rex palette actions then start
  `#{opt_bin}/claudesaurus` only if the formula still exports `CLAUDESAURUS_LAUNCHER`; without it
  they start the program's resolved path, which is inside the Cellar and changes with every
  upgrade. So either keep a two-line wrapper that sets `CLAUDESAURUS_LAUNCHER="#{opt_bin}/claudesaurus"`
  and `exec`s the program, or install the program as `libexec/bin/claudesaurus` with
  `(bin/"claudesaurus").write_env_script libexec/"bin/claudesaurus", CLAUDESAURUS_LAUNCHER: opt_bin/"claudesaurus"`.
  The second is the smaller change and keeps the palette actions stable across upgrades.
- `url` and `sha256` become per platform (`on_macos`/`on_linux` with `on_arm`/`on_intel`), one
  pair for each archive.

The comment about signed programs goes with Electron as far as the Go program is concerned: built
with cgo and without CEF it links only the system's own library, so it has no library paths for
Homebrew to rewrite, and on Apple silicon the linker signs it ad hoc. CEF's framework brings the
question back, and that the program starts after `brew install` is still to be checked on a Mac. The caveats lose the "first run downloads the
app's runtime" paragraph; `claudesaurus --setup` remains, for the Rex actions and for whatever the
`Prepare` seam fetches (see `internal/install/RUNTIME.md`).

## What is no longer needed

| TypeScript packaging                                                             | Go                                                    |
| -------------------------------------------------------------------------------- | ----------------------------------------------------- |
| `scripts/build.mjs` (esbuild, Vite) for the main process                         | `go build`                                            |
| `pnpm install` in the runtime home on first run                                  | Nothing: the program is complete                      |
| PixelGUI's Electron, and the check that its symlinks survived (`electronIntact`) | Gone with Electron                                    |
| The updater's `npx pnpm install` in each downloaded version                      | Nothing to install: `GoLayout` has no dependency step |
| `depends_on "node"`                                                              | Gone                                                  |

Still fetched at run time, as before: agent binaries from the ACP registry
(`install.InstallBinary`), and npm or PyPI agents through `npx` or `uvx`, which need Node or uv
only if the user picks such an agent. How Claude's own adapter is started is the agent package's
to settle (see `internal/install/RUNTIME.md`).

## How an update is installed

The updater works as in `src/main/updater.ts`; only what a release is made of differs, which is
the `Layout`:

| Step                       | `NodeLayout` (TypeScript app)                                   | `GoLayout` (Go build)                                                                                                                                                                |
| -------------------------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Asset                      | `claudesaurus-<v>.tar.gz`                                       | `claudesaurus-<v>-<os>-<arch>.tar.gz`                                                                                                                                                |
| Check the unpacked archive | `package.json`'s version is `<v>`, and `dist/main.cjs` is there | `bin/claudesaurus` is executable, and `bin/claudesaurus --version` prints `<v>` (run with `CLAUDESAURUS_DELEGATED=1`, 10 s limit), which also shows the program runs on this machine |
| Install dependencies       | `npx pnpm install`                                              | none                                                                                                                                                                                 |
| Ready when                 | `package.json`, `dist/main.cjs` and an intact Electron          | `bin/claudesaurus` is executable                                                                                                                                                     |

Everything around that is unchanged: the check of
`https://api.github.com/repos/backyardbit/claudesaurus/releases/latest` every ten minutes with
the shared cache `~/.cache/claudesaurus/update-check.json` and its ETag; the lock
`<home>/<v>.lock`; download to `<home>/<v>.setup-<pid>.tar.gz`; the SHA-256 check; the rename into
`<home>/<v>/`; pruning to the running version and the newest two; the `updateReady` message to
the page; and `/restart`, which names the new version's folder in the restart file so the
launcher starts `<home>/<v>/bin/claudesaurus` next.

The runtime home keeps its layout, `~/.local/share/claudesaurus/<version>/`, so Node versions
installed before the move and Go versions after it sit side by side. A Go launcher only hands
over to, and restarts into, folders that hold a Go program; pruning removes old Node folders as
it removes any old version.

## The first Go release

A TypeScript install updates by looking for `claudesaurus-<v>.tar.gz`, which a Go-only release
does not have, so it finds no update and stays where it is. To move those installs, either attach
that asset one last time (a Node build whose only job is to tell the user to `brew upgrade`), or
rely on `brew upgrade`. This is a release decision, not something the updater can settle.
