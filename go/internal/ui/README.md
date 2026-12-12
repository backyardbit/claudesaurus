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

From the repository root, after installing dependencies and building the UI with pnpm, run

```sh
mkdir -p .tmp
ln -sfn "$HOME/.cache/claudesaurus-skia/m144" .tmp/skia
cd go
export GOMAXPROCS=3
export CGO_CXXFLAGS="-I$HOME/.cache/claudesaurus-skia/m144"
export CGO_LDFLAGS="-L$HOME/.cache/claudesaurus-skia/m144/out/Release-macos-arm64"
nice go generate ./internal/ui/style
nice go test -tags skia,native ./internal/ui/... ./internal/page/native
```

Commit the generated file after changing the CSS or theme. The untagged style test checks it against the sources. The compiler resolves PostCSS through the installed Vite dependency.

`parity/testdata` contains the two full Chromium 160.0.8195.19 captures and DOM dumps from the screen spike at 800 × 600 CSS pixels and 2× display scale. They differ from the older images in `spec/golden`. Use the capture command and both `spike/oracle/dump.mjs` commands in the spike design to regenerate them together. Keep the pinned browser version. The fixture builds its own DOM. The suite compares the body subtree in order, treating SVGs as replaced boxes. SVG internals and the textarea placeholder are checked through pixels. A second pass without glyphs isolates ink and its one-pixel neighborhood. Keep counts and maximum channel deltas in `budget.json` at or below their previous values. The test checks the working file against its available Git history and local main.

## Limits

Only the two fixture states have exact layout and pixel budgets. Complex inline wrapping, bidirectional selection across nodes, text fallback, synthetic italics, grid, clipping and stacking need further Chromium fixtures. CSS compilation checks property names, selector grammar, functions, units and selected value grammars. Some declarations are preserved in `Computed` for widgets, including masks and range controls. Full table layout, KaTeX, embedded browsers, video, native editing and feature-specific animation are separate work.

The engine indexes rules by subject but still cascades and lays out the tree on changed frames. Painting uses the shared Skia context with a serialized scale and full surface readback. Damage limits terminal traffic. A retained tile raster cache and incremental invalidation remain performance work.
