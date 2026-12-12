# Native chat widgets

The page owns a single event loop. A component builds an element tree from its model. Return the full document, including the html and body elements and the div with id `root`. Use the same classes and whitespace as the corresponding React component.

```go
func modelChip(name string, toggle func()) *ui.Node {
    chip := ui.El("button", "status-button strong", ui.Text(name))
    chip.Key = "model"
    chip.Attr = map[string]string{"aria-label": "Model"}
    chip.Handler = func(e *ui.Event) {
        if e.Type == "click" {
            toggle()
        }
    }
    return ui.El("div", "popover-anchor", chip)
}
```

Use `Node.Inline` for CSS declarations and custom properties. Key reordered siblings by stable model IDs. The scene reconciles fresh trees, so refer to `e.Current` for the retained node. `Node.Capture` runs from root to target and `Node.Handler` runs back up. Set `Stopped` to stop propagation and `PreventDefault` to suppress default behavior. Events include mousedown, mouseup, mousemove, click, wheel, scroll, keypress, keyrepeat, keyrelease, paste, focus and blur. `e.Input` carries the terminal event when present. Geometry and mouse coordinates use device pixels.

An editor implements `layout.Editor.Handle(*layout.Event)`. Assign it to `Node.Editor`. Set `Node.Content` to a `paint.Content` implementation to draw the control on the current canvas. A replaced element supplies `Replaced`, intrinsic CSS dimensions `IW` and `IH`, and optional `Aspect`. For icons, use `paint.SVG` and `paint.Shape`. A shape with `UseStyle` reads presentation values from the corresponding element in the SVG subtree.

## Integration

Import `internal/page/native` in the native launcher and assign `native.NewView` before opening a page. The factory receives page options and a bridge. The view implements `Post(string, json.RawMessage)` and `Tree() *ui.Node`. Use `Bridge.Send` for ordered messages to the main process and `Bridge.Invoke` for async requests. Submit worker updates through `Bridge.Schedule`. The factory must arrange for the appropriate ready message. The launcher and state adapter are separate work.

For offscreen rendering load `style.Load` from `dist/ui/assets`, set `Scene.Env` and `Scene.Zoom` (display scale times page zoom), then call `Update`, `Handle` and `Frame` on the page goroutine. Close the scene when finished. `Frame` returns straight BGRA, damage rectangles, a request for another animation frame and an error. Skip presentation for empty damage. The terminal surface compares the last frame actually shown and composes vertical scroll moves. The default backend is `paint.Metal`. Supply a `paint.Backend` to replace the surface.

## Build and parity on Apple Silicon

From the repository root on Apple Silicon with Xcode and Go 1.24, run

```sh
pnpm install --frozen-lockfile
nice pnpm build
go/internal/skia/build-skia.sh
cd go
export GOMAXPROCS=3
nice go build -tags skia,native ./internal/ui/... ./internal/page/native ./cmd/ui-spike
nice go test -tags skia,native ./internal/ui/... ./internal/page/native
nice go test -tags skia,native ./internal/ui/parity -v -bench Frame -benchtime=96x
```

The script links `.tmp/skia158` to the pinned revision under `~/.cache/claudesaurus-skia/`. On a cold cache it also builds Skia 232c4710 and Dawn 9d8c9875. See [the spike notes](spike/DESIGN.md#9-graphite-experiment-on-apple-silicon) for prerequisites and Chromium settings. Remove any old m144 `CGO_CXXFLAGS` and `CGO_LDFLAGS` overrides. The separate CEF commands in `go build ./...` still require the [CEF shim](../page/cef/README.md).

`paint.Metal` uses Graphite through Dawn by default. For Ganesh, link `.tmp/skia` at the repository root to `$HOME/.cache/claudesaurus-skia/m144` and add the `ganesh` tag to the Go commands. The Chromium pixel test only runs on Graphite. In either build, set `Scene.Backend = paint.CPU` before the first frame to use Skia raster surfaces.

Run `nice go generate ./internal/ui/style` from `go/` after changing the CSS or theme. Commit the generated file after changing the CSS or theme. The untagged style test checks it against the sources. The compiler resolves PostCSS through the installed Vite dependency.

`parity/testdata` contains the two full Chromium 160.0.8195.19 captures and DOM dumps from the screen spike at 800 × 600 CSS pixels and 2× display scale. They differ from the older images in `spec/golden`. Use the capture command and both `spike/oracle/dump.mjs` commands in the spike design to regenerate them together. Keep the pinned browser version. The fixture builds its own DOM. The suite compares the body subtree in order, treating SVGs as replaced boxes. SVG internals and the textarea placeholder are checked through pixels. A second tiled pass without glyphs identifies ink and its one-pixel neighborhood inside measured text boxes. Removing text also affects batching, so the core uses exact boxes instead of the spike’s two-pixel expansion. This classifies three key corners as non-text. Every pixel counts toward the budget. The two states differ at 7 and 11 pixels respectively, with maximum channel errors of 6 and 2. Keep counts and maximum channel deltas in `budget.json` at or below their previous values. The test checks the working file against its available Git history and local main.

## Limits

Only the two fixture states have exact layout and pixel budgets. Complex inline wrapping, bidirectional selection across nodes, text fallback, synthetic italics, grid, clipping and stacking need further Chromium fixtures. CSS compilation checks property names, selector grammar, functions, units and selected value grammars. Some declarations are preserved in `Computed` for widgets, including masks and range controls. Full table layout, KaTeX, embedded browsers, video, native editing and feature-specific animation are separate work.

## Incremental frames

The engine indexes rules by subject but still cascades and lays out the tree on changed frames. Painting uses one serialized Skia context. At 1600 × 1200 it reuses a 1600 × 320 scratch surface at origins 0, 318, 636 and 954. Each tile compares its ordered canvas operations with the previous frame. The previous immutable frame holds the cached pixels. Unchanged frames skip readback and allocation of a new pixel buffer. Changed frames copy clean strips and read dirty strips directly into straight BGRA. Paths, transforms and clip changes can invalidate extra strips. Custom content should paint deterministically and may run once per tile. Accessing pixels during a draw bypasses caching for that tile.

On an M2 Pro with three Go processors, a 96-frame run at 1600 × 1200 measured the following means. CPU is process user plus system time from getrusage. The frame benchmark includes event dispatch, style, layout, paint, readback and damage. It uses the fixture’s single-line composer painter with a key handler and an 80-row transcript scrolled 120 device pixels per wheel event. It excludes application tree construction and terminal presentation.

| Workload    | Frame wall | Frame CPU | Surface EncodeTime |
| ----------- | ---------: | --------: | -----------------: |
| Typing      |    2.85 ms |   2.39 ms |           0.039 ms |
| Fast scroll |    9.48 ms |   6.31 ms |            2.60 ms |

The last column comes from a separate 16-frame PTY test with kittysim and shared memory. The terminal composed 15 of 16 scroll frames. EncodeTime measures elapsed transport work. [CEF’s ~0.1 ms](../page/cef/README.md#measured-in-a-rex-pane) uses the same counter at 640 × 384 in Rex with mixed input. The sizes, workloads and endpoints differ, so these numbers cannot establish a renderer speedup.
