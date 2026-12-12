# Shipping the CEF page renderer

How a Go build of Claudesaurus that draws its page with CEF would ship on macOS, and what that
changes in `go/internal/updater/PACKAGING.md`. Numbers are from CEF 158.0.7 (Chromium
158.0.8127.108), macOS arm64, the "minimal" distribution, as `build.sh` builds it.

## What CEF needs at run time

CEF on macOS is the browser process (our Go program, which owns the main thread through
`cef.Main`) plus helper processes for the renderer, GPU and utilities, all loading one framework.
Chromium finds the helpers by name next to the framework, so the layout is fixed:

    Claudesaurus.app/
      Contents/
        Info.plist                         LSUIElement + LSBackgroundOnly: never a Dock icon
        MacOS/claudesaurus                 the Go program (cmd/claudesaurus under cef.Main), 13 MB
        Frameworks/
          Chromium Embedded Framework.framework/        340 MB (see below)
          claudesaurus Helper.app/Contents/MacOS/claudesaurus Helper              1.2 MB
          claudesaurus Helper (GPU).app/…              the same helper binary,
          claudesaurus Helper (Renderer).app/…         under five names, each in
          claudesaurus Helper (Plugin).app/…           its own bundle with its own
          claudesaurus Helper (Alerts).app/…           Info.plist
        Resources/pages/                   dist/ui, dist/pr, dist/projects (the built pages)

`build.sh NAME PACKAGE` lays exactly this out (with the framework symlinked rather than copied,
to keep one copy on disk while developing). The helper is `native/helper.mm`: C++ only, it carries
the renderer end of the page bridge. The pages are found by `cef.PagesDir`: `$CLAUDESAURUS_PAGES`,
then `Contents/Resources/pages`, then a `dist/` above the executable (a checkout).

The program must be started as the binary inside the bundle (`…/Contents/MacOS/claudesaurus`):
`CefScopedLibraryLoader` finds the framework relative to the executable, and Chromium launches the
helpers from the bundle. So the Homebrew formula's `bin/claudesaurus` stays a wrapper that `exec`s
the bundled binary (`write_env_script`, which the updater notes already propose for
`CLAUDESAURUS_LAUNCHER`), not a copy of it. Nothing is drawn on screen: the activation policy is
"prohibited" and every bundle is `LSUIElement`/`LSBackgroundOnly`.

`cmd/claudesaurus` needs two changes to use it (it is not this package's to edit):

```go
import _ "github.com/backyardbit/claudesaurus/go/internal/page/cef" // sets page.Renderer

func main() {
	cef.Main(cef.Config{Lazy: true, LogFile: logPath}, func() int { return launcher.Main(app.Apps()) })
}
```

`Lazy` starts CEF only when a page opens, so `--version`, `--setup`, the MCP server entry and the
other entries of the one program never load the framework. `internal/page/cef/cmd/claudesaurus-cef`
is that program.

## Size

| part                                                | unpacked                                                    |
| --------------------------------------------------- | ----------------------------------------------------------- |
| framework binary (`Chromium Embedded Framework`)    | 246 MB                                                      |
| framework `Resources/`                              | 89 MB, of which 51 MB are the 200-odd `*.lproj` locale paks |
| framework `Libraries/` (SwiftShader, Vulkan loader) | 17 MB                                                       |
| Go program                                          | 13 MB                                                       |
| helpers                                             | 1.2 MB × 5                                                  |
| pages                                               | ~4 MB                                                       |

About 360 MB unpacked; the whole bundle compresses to **127 MB** with `zstd -19` (tar). Keeping
only `en.lproj` (the page is English and `Config.Locale` is `en-US`) takes 50 MB off unpacked and
about 10 MB off the archive. The `minimal` distribution is already stripped of debug symbols.
For comparison the Electron app ships Electron's own framework of the same order.

### Ship the framework once, not with every release

The framework changes only when the CEF version does, while the program changes every release.
Today's updater replaces one binary (`bin/claudesaurus`); downloading 127 MB for each release
would be a step back. Two ways to keep releases small:

1. **A versioned runtime next to the app.** Install the framework once into
   `~/.claudesaurus/runtime/cef-158.0.7/` (or the Cellar), and point the browser at it with
   `CefSettings.framework_dir_path`, `browser_subprocess_path` and `main_bundle_path`, loading
   it with `cef_load_library(path)` instead of `CefScopedLibraryLoader`. The release archive is
   then the Go program, the helpers and the pages, about 18 MB unpacked (~7 MB compressed). A
   release that needs a new CEF says so, and the updater fetches the runtime first. This is
   `install.RuntimeHome`'s idea, applied to CEF.
2. **A full bundle per release**, replaced whole (rename the old one aside, move the new one in).
   Simplest, but every update is 127 MB.

(1) is the recommendation. It needs the shim to take the framework path (a small change to
`cefp_init`), and a signed runtime (below).

## Signing and notarization

Today every piece is ad-hoc signed (the framework comes linker-signed, the helpers and the Go
binary are signed by the linker), which is enough to run what you built yourself. A release must
be signed with a Developer ID and notarized, inside out:

1. the framework's `Libraries/*.dylib`, then the framework;
2. each helper bundle, with the hardened runtime and the entitlements Chromium's helpers need:
   `com.apple.security.cs.allow-jit` (V8) for the renderer, and
   `com.apple.security.cs.allow-unsigned-executable-memory` /
   `com.apple.security.cs.disable-library-validation` only if a third-party plugin were loaded
   (none is);
3. the Go program, then the app bundle, with the hardened runtime;
4. `notarytool submit` the zip and `stapler staple` the bundle.

With the runtime split, the runtime is signed and notarized once per CEF version, and the
release bundle on its own. Library validation then requires the runtime and the program to be
signed by the same team.

Chromium's own clone of a signed bundle (`MacAppCodeSignClone`, which leaves a
`code-sign-clone-cleanup` process behind) is turned off in `DefaultSwitches`.

## The sandbox

The renderer runs unsandboxed (`no_sandbox = true`), as the CEF benchmark did. The pages are our
own, loaded from `file://`, and the bridge only lets the main frame talk to Go, so the exposure is
small; but a release should turn the sandbox on: link `libcef_sandbox.dylib`'s
`cef_sandbox_initialize` into the helper (CEF's `CefScopedSandboxContext`), and drop
`no_sandbox`. It needs the helpers signed as above.

## cgo and other platforms

The renderer is cgo (Objective-C++ shim, IOSurface, Cocoa), so the darwin release is built with
`CGO_ENABLED=1` on a Mac — which the terminal engine's shared memory already wants
(`go/internal/updater/PACKAGING.md`). Everything else in the module still builds without cgo; the
`cef` package is darwin-only (`//go:build darwin`), and a build without it has no renderer
(`page.ErrNoRenderer`).

On Linux, CEF ships the same distribution as a `.so`; the shim would drop IOSurface for
`OnPaint` (or `OnAcceleratedPaint` with a dmabuf), drop `NSApplication`, and use
`multi_threaded_message_loop`, so the main-thread hand-over goes away. The bridge (helper) and
everything in Go carry over.

## Licences

CEF is BSD-3-Clause (`LICENSE.txt` in the distribution); the framework bundles Chromium and its
third-party code under their own licences, listed in the distribution's `CREDITS.html`, which a
release must ship (e.g. in `Contents/Resources/`).
