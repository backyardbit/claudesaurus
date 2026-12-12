# The CEF page renderer

`internal/page/cef` draws Claudesaurus's pages (the chat, PR viewer and Projects viewer) with CEF 158 off screen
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
- **Frames.** Each nonempty paint copies the whole locked IOSurface to a free buffer.
  The terminal surface diffs that frame against its shadow and sends only changed pixels.
  CEF popup widgets (`PET_POPUP`) are blended over the frame; `<select>` draws its picker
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

`node spec/golden/capture.mjs --target go/cmd/page-demo/golden-target.sh` renders each state in a
fresh process: dist served over HTTP as capture.mjs does, the fixture bridge, **Playwright's own
fake clock** (extracted from playwright-core) with the same install/pauseAt/runFor log, the same
steps — clicks and keys through the host's terminal input path, elements found as Playwright's
locators do (CSS, `hasText`, `text=` piercing shadow roots, `DOM.scrollIntoViewIfNeeded`) — then
Playwright's screenshot preparation (animations finished, caret hidden), and the PNG is the last
frame Go received.

Run against the pages of app 0.12.1 (`a778fc1`, what the goldens were made from; this branch's
`dist/` is 0.14.0, whose UI has changed: `-dist` points the target at another build):

- 67 of 67 states render; **none is 0 pixels**. Different pixels per state: 0.35 % (connecting)
  to 4.4 % (slash-menu), mean 60 k of 1.92 M. Layout, colours and content match; what differs is
  edges.
- **Why.** CEF's own `Page.captureScreenshot` of the same state equals the frame Go received (7
  pixels, max delta 6), so the frame path adds nothing. Chromium 158's headless shell (Playwright
  1.65) renders these states identically to the 160 goldens (0 pixels on all 5 tried), so the
  version doesn't matter either. What differs is how headless Chromium draws: it rasterizes on
  the CPU (GPU raster made shadows and blurs differ: switching CEF to CPU raster, still with IOSurface
  frames, cut the menus from 7–10 % to 2–4 %), and it reaches device scale 2 by _emulation_ on a
  1x screen, where CEF OSR has a real 2x screen: glyph baselines land 1 device pixel lower in a
  real-2x render, so every text edge differs. Emulating headless's setup in CEF puts the text on
  the golden's pixels in CEF's screenshot, but the off-screen frames can't be produced that way.
  Electron's off-screen rendering also uses a real device scale, so CEF should be closer to the
  running app than the goldens are; that comparison was not made.
- **Flaky:** `side-panel-activity` / `-dark` are 2.8 % on some runs and 35 % on others: the chat
  column's scroll offset after the side panel opens depends on timing.

## Measured in a Rex pane

640×384 px pane, 8×16 cells, scale 2: input event handed to CEF → next frame painted, p50 17 ms,
p95 81 ms (11 events: clicks, typing, wheel); presenting costs ~0.1 ms of CPU per frame (surface
`EncodeTime`), 0 surface errors, every transmission acknowledged.
