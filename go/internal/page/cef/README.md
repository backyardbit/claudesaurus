# The CEF page renderer

`internal/page/cef` draws Claudesaurus's pages (the chat, the PR viewer) with CEF 158 off screen
and shows them in the terminal through `internal/term`, in place of Electron and PixelGUI's page
side. It is `page.Renderer`: importing the package makes `page.Open` draw with it.

| file                       | what it is                                                                                                                                                     |
| -------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `native/shim.mm`, `shim.h` | the browser process's C API over CEF: windowless browsers, IOSurface paints, input, DevTools protocol, the browser end of the bridge, pasteboard, screen scale |
| `native/helper.mm`         | the helper app (renderer/GPU/utility): the page end of the bridge, init scripts                                                                                |
| `bridge.js`                | the preload: `window.claudesaurus`, `claudesaurusPr`, `claudesaurusProjects`, `pixel`, as `src/preload/preload.ts` and PixelGUI's API preload give them        |
| `cef.go`                   | `Main` (CEF owns the main thread; `Lazy` starts it with the first page), cgo callbacks                                                                         |
| `browser.go`               | one windowless browser: sizing, input, IPC, DevTools protocol client                                                                                           |
| `frames.go`                | IOSurface damage → rotating Go buffers → the terminal surface; overlays (CEF popups, the context menu); Rex's rounded corners                                  |
| `host.go`                  | a page in a pane: PixelGUI's `createRoot` + `WebView` + `PageHost`, and `page.ts`                                                                              |
| `menu.go`                  | PixelGUI's page context menu                                                                                                                                   |
| `renderer.go`              | `page.Page` / `page.Renderer` over the host                                                                                                                    |
| `../pixel`                 | PixelGUI's page-side logic as plain Go, with tests: sizing and zoom, the Electron key/mouse/wheel mapping, theme, cursors, menu layout                         |

Build with `build.sh [NAME PACKAGE]` (nice'd, 4 jobs; reuses the CEF distribution through the
`third_party` symlink). Shipping: `PACKAGING.md`.

## What it does, against PixelGUI

- **Size and zoom.** The page box is the pane snapped to whole CSS pixels at the display scale
  (`PIXEL_DISPLAY_SCALE`, else the backing scale of the screen under the pointer); the view is
  that in CSS pixels; on load the page is zoomed by basePx / scale / 13 with basePx = cell height
  / 1.32 (read from PixelGUI's engine in Rex: 16 px cells → 12.1212). Resizes are applied at most
  every 100 ms with the last one always landing; a font-size change re-zooms by the same ratio
  (`CellZoomFollower`); ctrl+= / ctrl+- / ctrl+0 step through PixelGUI's presets; ctrl+q quits.
- **Bridge.** Same objects and methods; messages cross as JSON (`protocol.Marshal` on the way in,
  `protocol.DecodeUiMessage` on the way out), only the main frame may talk, invokes reject with
  Electron's `Error invoking remote method '…': Error: …` text. `window.pixel.theme()` has the
  initial theme at once (Electron's preload gets it a round trip later).
- **Frames.** `OnAcceleratedPaint` IOSurface, locked read-only; only damaged rows are copied, into
  a buffer the surface isn't reading (each buffer catches up on what changed since it was last
  used), then `term.Surface.Present` with the damage — one copy out of the IOSurface plus the
  surface's one swizzling copy into shared memory. Empty-damage paints are skipped as PixelGUI
  does. CEF popup widgets (`PET_POPUP`) are blended over the frame; `<select>` draws its picker
  in the page (`appearance: base-select`, PixelGUI's select preload). In Rex the corners are
  rounded (10 px × scale) over transparency, as PixelGUI's page box.
- **Input.** Keys go through the DevTools protocol exactly as PixelGUI builds them (raw key down +
  char for printable text, Enter as its CDP pair, macOS editing shortcuts as editing commands,
  `insertText` for key-less text/IME commits, releases only for keys sent); cmd+c/x also copy the
  selection to the terminal (OSC 52). Mouse with buttons, held-button flags, modifiers and click
  counts (500 ms / 4 px / max 3); wheel notches of 40 px, precise deltas in CSS pixels with
  remainders carried, ctrl+precise as pinch, PixelGUI's edge-leak guard; focus in/out (focus
  emulation, key release on blur); bracketed paste through the pasteboard and the Paste command;
  terminal colours → `prefers-color-scheme`, `pixel:theme`, `page.Handler.Theme`; cursor shape →
  OSC 22; the context menu (back/forward/reload/copy/paste/open link/copy link).

## Golden results

`node spec/golden/capture.mjs --target go/cmd/page-demo/golden-target.sh --out DIR`, then
`--compare DIR`. The goldens are drawn by Playwright 1.65's full Chromium 158 on a real 2x screen
(see `spec/golden/INDEX.md`); the target replays the same fixture bridge, Playwright's own clock,
the same steps through the host's terminal input path, and writes the last frame Go received.
`page-demo corpus` renders `bench/corpus` through the host: 0 pixels off headless Chrome's
references on all four static pages.

Of 68 states, 44 are identical. 19 differ by 1–29 pixels, almost all by a few levels on
anti-aliased edges of icons, shadows and glyphs (CEF's Chromium is 158.0.8127.108, the goldens'
158.0.8127.18), plus a caret blink phase. The five that show the conversation's HTML preview
(`conversation`, `-dark`, `-copied-toast`, `-jump-latest`, `-jump-latest-dark`, 3–8 k pixels)
differ only in where the preview's timer-driven canvas square is: that varies from run to run on
either side. The per-state list is in the commit that regenerated the goldens.

## Measured in a Rex pane

640×384 px pane, 8×16 cells, scale 2: input event handed to CEF → next frame painted, p50 17 ms,
p95 81 ms (11 events: clicks, typing, wheel); presenting costs ~0.1 ms of CPU per frame (surface
`EncodeTime`), 0 surface errors, every transmission acknowledged.
