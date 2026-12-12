# Native viewer comparisons

Build the frontend with `pnpm install --frozen-lockfile` and `pnpm build`.
After a change to the viewer styles, regenerate the page stylesheets from
the built CSS and the installed Pierre package with
`(cd go/internal/ui/style && node compile.mjs --pages)`.

Use the Graphite setup from the UI core. From the Go module on macOS run

```sh
nice go run -tags skia,native ./cmd/ui-viewers -compare cmd/ui-viewers/testdata/oracle -out ../.tmp/viewers
nice go run -tags skia,native ./cmd/ui-viewers -state subagents-updates -boxes > ../.tmp/updates.png
```

The comparison reports the number of exact element boxes, changed RGB pixels
near native text, and all other changed RGB pixels. Exact boxes are multiset
matches on tag and all four CSS coordinates. Only nonempty boxes count. SVG
descendants are omitted. This metric allows wrapper differences and cannot
detect reordered nodes of identical dimensions. The text estimate uses the
core's bare tile pass, native text bounds and a one-pixel neighborhood.
Displaced Chromium text can count in the other column.

The PNGs were captured at 2x with Chromium 160.0.8195.19 using the React
golden capture script and the spike oracle's geometry dump. The JSON files
keep only the geometry needed for comparison. Rendering reads state from
the original golden fixtures independently of these measurements.

- For `side-panel-swarms`, replay the subagents fixture for 6000 ms, open
  the panel, click the second tab and advance 500 ms.
- For `projects-dashboard`, use the projects page with the parser project
  selected, no icon font and bridge responses from `testdata/projects.json`.
- Chat captures use shell.New with panel.Bind, composer.Widget and a
  fixture tool row. They reproduce the initial scroll of each fixture.
- The PR and Projects fixtures mount the standalone viewers with local
  bridge responses. No GitHub or project mutations are sent.

For terminal transport checks run the built viewer under term-trace in an
unfocused Rex split. The dump contains two little-endian dimensions followed
by BGRA. Replay compares Rex output to that native frame, independently of
Chromium comparisons.

```sh
term-trace -shm -o /tmp/pr.trace -- ui-viewers -state pr-code-diff -dump /tmp/pr.bgra
term-trace -replay /tmp/pr.trace -compare /tmp/pr.bgra
```
