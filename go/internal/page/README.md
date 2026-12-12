# The page: what a renderer owes the main process

`cmd/claudesaurus` is the whole main process of Claudesaurus. The one thing it does not have is
what draws its pages: a renderer loads a page's HTML, shows it in the terminal pane, and carries
messages between the page and the main process. This package is the seam between the two, and
this file is the contract for whoever writes the renderer.

The renderer is CEF, in `internal/page/cef`. It is written against three packages and has to
change none of them: this one, `internal/term` (the terminal: Kitty graphics out, keys, mouse,
focus, size and colours in) and `internal/protocol` (the messages).

## How a renderer is plugged in

A renderer is a function that opens a page:

    page.Renderer = func(options page.Options) (page.Page, error)

`internal/page/cef` sets `page.Renderer` in an `init` function. `cmd/claudesaurus/renderer_cef.go`
runs the launcher under `cef.Main` with lazy initialization. CEF owns the macOS main thread
and starts when the first page opens. Build the tagged bundle from the repository root with

    pnpm build
    go/internal/page/cef/build.sh claudesaurus ./cmd/claudesaurus

Run `go/cmd/claudesaurus/dev-run.sh` in Rex. The bundle finds the checkout’s `dist` folder automatically.
A build without the tag (every check on Linux, `go vet ./...`) does not need the package to
exist. Nothing else has to know: `internal/app` opens every page with `page.Open`, which calls
`page.Renderer` unless `CLAUDESAURUS_PAGE=jsonl` asks for the debug transport.

## What it is given: `page.Options`

| Field      | What the renderer does with it                                                                                                                                                                                                                                                             |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Name`     | The pane's first title: `Claudesaurus`, `Claude Projects`, or a pull request as `owner/repo#N`.                                                                                                                                                                                            |
| `HTML`     | The page to load, relative to `PagesDir`: `ui/index.html` (the chat), `pr/index.html` (the pull request viewer) or `projects/index.html` (the Projects viewer).                                                                                                                            |
| `PagesDir` | The folder the built pages are in, always set: what `pnpm build` leaves in `dist/`. It is `$CLAUDESAURUS_PAGES`, or else `dist` under the checkout or installation (`page.Pages`). The pages load their scripts and styles by relative address (`base: "./"`), so a `file:` address works. |
| `Terminal` | The terminal to draw in, when the launcher already opened it to learn whether it draws images (`*term.Terminal`, raw mode, alternate screen, probed). Nil means: open it with `term.Open(term.Options{KeyEventTypes: true})`. Either way the page owns it and closes it in `Stop`.         |
| `Cells`    | The terminal answered no graphics probe. PixelGUI then drew the page in character cells; the Go terminal engine has no such mode (`internal/term/NOTES.md`). A renderer may refuse with an error that says the terminal must draw images.                                                  |
| `Render`   | `$CLAUDESAURUS_RENDER`: extra drawing options as JSON, for experiments. It may be ignored.                                                                                                                                                                                                 |
| `DebugDir` | Where a debug capture is being recorded, if set. The main process writes `messages.jsonl` and `notes.jsonl` there; a renderer may add `page.png` (PixelGUI saved one every two seconds) and hand surface statistics to `Handler.Note`.                                                     |
| `Rex`      | The pane's Rex client, for `page.NewThemes`. Pass it through.                                                                                                                                                                                                                              |

An error from the renderer is printed after `claudesaurus: ` (or `claudesaurus pr: `,
`claudesaurus projects: `) and the program exits with 1. When it
returns an error and `Terminal` was not nil, it closes the terminal first.

## What it implements: `page.Page`

Every method but `Run` may be called from any goroutine, before `Run` and during it.

- **`Post(channel, value)`** sends a value to the page: `webContents.send(channel, value)`. It
  must not wait for the page and must keep the order of the calls. Encode `value` with
  `protocol.Marshal`, which writes JSON as `JSON.stringify` does. The channels are below.
- **`SetTitle(title)`** names the pane: `terminal.SetTitle`.
- **`SetClipboard(text)`** puts text on the user's clipboard: `terminal.SetClipboard` (OSC 52).
- **`SetDrawing(drawing)`** picks how frames reach the terminal. `page.Strategy(drawing)` gives
  the `term.Strategy`; a surface's strategy is fixed when it is made, so a change means a new
  surface. It is called once before `Run` and again when the user changes the setting.
- **`Theme()`** is the terminal's theme as last seen, or nil: `themes.Current()`, see below.
- **`Run(ctx, handler)`** serves the page until `Stop` is called or `ctx` ends, then returns nil.
  It is called once. Nothing is handed to the main process before it is called.
- **`Stop()`** closes the page and the terminal, which ends `Run`. It may be called more than
  once, and from inside a handler.

## What it hands over: `page.Handler`

Any function of the handler may be nil.

- **`Receive(channel, args)`**: the page called `ipcRenderer.send(channel, ...args)`. Each
  argument as JSON. Calls must come one at a time and in the order the page sent them: the chat
  relies on the order of its messages.
- **`Invoke(ctx, channel, args)`**: the page called `ipcRenderer.invoke(channel, ...args)` and
  waits for the answer. Resolve its promise with the result (encode it with
  `protocol.Marshal`), or reject it with an `Error` whose message is the error's text. Calls may
  run at once and take seconds (they ask GitHub or Claude's servers), so do not make them on
  the goroutine that delivers `Receive`.
- **`Quit()`**: the user pressed Ctrl+Q. The key is the renderer's, not the page's: handle it
  before the page sees it.
- **`Focus(focused)`**: `term.FocusEvent`.
- **`Resize(size)`**: `term.ResizeEvent`; `page.SizeOf` converts it.
- **`Theme(theme)`**: the terminal reported new colours, see below.
- **`Reloaded()`**: the page's main frame navigated to a new document. The main process then
  sends nothing until the page says `ready` again.
- **`Note(label, value)`**: something for the debug capture's notes. PixelGUI noted `info` (the
  pane's size and scale) once the page had loaded.

**Only the page's own top frame may reach the main process.** The chat draws HTML from an agent
in sandboxed frames inside the page. The TypeScript app exposes its bridge only where
`window === window.top` and drops IPC whose sender is not the main frame; a renderer must do
the same for both `Receive` and `Invoke`.

## The channels

They are Electron's IPC channels by name, so the page's code does not change.

| Channel                       | Direction   | Carries                                                                                            |
| ----------------------------- | ----------- | -------------------------------------------------------------------------------------------------- |
| `claudesaurus:main`           | to the page | A `MainMessage` (`page.Send`).                                                                     |
| `claudesaurus:ui`             | from it     | One argument, a `UiMessage` (`page.UiMessage` decodes it).                                         |
| `claudesaurus:pr`             | from it     | An operation and its arguments: `invoke` of `target`, `call`, `handoff`; `send` of `copy`, `quit`. |
| `claudesaurus:projects`       | from it     | The same way: `invoke` of `start`, `call`; `send` of `watch`, `report`, `open`, `copy`, `quit`.    |
| `claudesaurus:projects:event` | to the page | A `ProjectEvent` of the project the page watches.                                                  |
| `claudesaurus:projects:focus` | to the page | `true` or `false`: whether the Projects pane has the focus.                                        |

## The bridge the pages expect

The TypeScript app injects `src/preload/preload.ts` into each page. The pages are built to call
these four objects on `window`, in the top frame only, and a renderer has to provide them with
the same shapes:

    window.claudesaurus = {
      send(message),                         // send on claudesaurus:ui
      subscribe(listener) -> unsubscribe,    // each value posted on claudesaurus:main
    }
    window.claudesaurusPr = {
      target(),                              // invoke claudesaurus:pr "target"
      call(method, input),                   // invoke claudesaurus:pr "call", method, input
      handoff(input),                        // invoke claudesaurus:pr "handoff", input
      copy(text), quit(),                    // send claudesaurus:pr "copy", text / "quit"
    }
    window.claudesaurusProjects = {
      start(),                               // invoke claudesaurus:projects "start"
      call(method, input),                   // invoke claudesaurus:projects "call", method, input
      watch(projectId),                      // send claudesaurus:projects "watch", projectId
      subscribe(listener) -> unsubscribe,    // each value on claudesaurus:projects:event
      onFocus(listener) -> unsubscribe,      // each value on claudesaurus:projects:focus
      report(status), open(url), copy(text), quit(),   // send claudesaurus:projects …
    }
    window.pixel = {
      theme(),                               // the theme now, or null
      onTheme(subscriber) -> unsubscribe,    // each new theme
      quit(),                                // as Ctrl+Q
    }

A theme is `{background: [r, g, b], foreground: [r, g, b], ansi: ([r, g, b] | null)[]}`, which is
what `agent.TerminalTheme` encodes to. The first three objects carry what `Receive`, `Invoke` and
`Post` carry; `window.pixel` is the renderer's own, fed from `page.Themes`.

Electron rejects a failed `invoke` with the text `Error invoking remote method '<channel>': Error:
<message>`. The pages strip that prefix when it is there, so either that form or the bare message
is fine.

## The theme

`page.Themes` is the part of `src/main/page.ts` that does not depend on what draws the page. A
renderer uses it like this:

    themes := page.NewThemes(options, page.EngineColors(terminal.Colors()), dark)

`dark` is whether the system is in dark mode (Electron's `nativeTheme.shouldUseDarkColors`); it
only matters when the terminal did not say its colours. `NewThemes` finds the first theme (the
terminal's colours, else what a parent pane passed down, else Rex's setting, else the last theme
seen), remembers a theme the terminal reported, and recolours the Rex pane when the theme came
from anywhere else.

- `themes.Current()` is `Page.Theme()`, and `window.pixel.theme()`.
- Load the page with the first theme in its address: `…/index.html?theme=<JSON of the theme>`,
  when there is one. The page paints with it before any script of the bridge runs. Give the
  browser the same background (`agent.HexColor(theme.Background)`) so that nothing flashes.
- On `term.ColorsEvent`: `theme := themes.Changed(page.EngineColors(event.Colors))`. When it is
  not nil, call the `window.pixel.onTheme` subscribers and `handler.Theme(*theme)`.

## The pane

What the renderer needs of the pane comes from the terminal it was handed:

- `terminal.Size()` and each `term.ResizeEvent`: cells, pixels, and the pixels of a cell. The
  page is as large as the pane in pixels.
- On load, CEF uses PixelGUI's zoom: `pixel.PageZoom(pixel.BasePx(cellHeight), displayScale)`.
  The base size is the cell height in pixels divided by 1.32, and the page uses 13 px text.
  The scale is the screen backing scale unless `PIXEL_DISPLAY_SCALE` overrides it.
- Ctrl+`=` or `+`, Ctrl+`-` and Ctrl+`0` zoom the page in, out and back. Like Ctrl+Q they are
  handled before the page sees the key.
- Frames go to the terminal through `terminal.NewSurface` and `Surface.Present`, which takes
  BGRA pixels and the rectangles that changed; `term.Frame.Premultiplied` is true for what
  Chromium paints. Keys, mouse, wheel and paste come from `terminal.Events()`.
- In Rex (`options.Rex.Block != ""`) PixelGUI cleared to transparent and rounded the page's
  corners by 10 pixels times the display scale, so that the pane's own background shows around
  it.
- New windows are refused (`onOpenWindow: () => "deny"`): a link the user follows is sent to the
  main process as a message, never opened by the browser.

## Driving the main process without a renderer

`CLAUDESAURUS_PAGE=jsonl` opens the debug transport instead (`jsonl.go`): nothing is drawn, and
what would travel on the channels travels as JSON lines on a socket, on descriptors or on
standard input and output. It implements this same contract, so it is also the smallest example
of a `Page`, and `cmd/claudesaurus/main_test.go` uses it to run the whole main process: a chat,
the pull request viewer, the Projects viewer and subagents.
