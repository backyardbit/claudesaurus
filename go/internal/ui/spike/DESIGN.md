# A native Go UI for Claudesaurus, pixel-identical to Chromium

This is the design for replacing the React page (`src/ui`, `src/pr`) that CEF renders today with a
UI drawn natively in Go, matching Chromium 160's rendering of that page pixel for pixel. It rests
on two spikes:

- **This one** (`go/internal/ui/spike`, `go/cmd/ui-spike`): two golden states, `welcome-light` and
  `chip-model`, built as retained trees, laid out by a Go layout engine and painted with Skia m144.
- **The text spike** (`go/internal/ui/text`, `go/internal/skia`, `go/cmd/text-spike/README.md`):
  Go text identical to Chromium's, 0 differing pixels in 36 cases.

Read [Results](#1-results) for what is proven and [Verdict](#10-verdict) for the risk. The rest is
the plan.

---

## 1. Results

Goldens: `node spec/golden/capture.mjs --only welcome-light,chip-model --out .tmp/spike/golden
--no-build`, with Playwright's full Chromium 160.0.8195.19, `--force-device-scale-factor=2`,
800×600 CSS px, so 1600×1200 device px (1,920,000 pixels).

| State           | Layout (boxes / text fragments)       | Differing pixels  | Text | Non-text | Non-text by max channel Δ: 1 / 2 / 3–4 / 5–16 / >16 |
| --------------- | ------------------------------------- | ----------------- | ---- | -------- | --------------------------------------------------- |
| `welcome-light` | 42/42 and 21/21 exact to 1/64 px      | 2,954 (0.154 %)   | 4    | 2,950    | 1,453 / 273 / 431 / 518 / 275                       |
| `chip-model`    | 66/66 and 32/32 exact to 1/64 px      | 35,232 (1.835 %)  | 699  | 34,533   | 33,017 / 303 / 401 / 441 / 371                      |

All 703 text pixels are off by exactly 1 (8-bit channel). Text runs: 21 of 22 pixel-identical in
`welcome-light`, 30 of 33 in `chip-model`. Every differing text pixel sits where the background is
already off by one: the popover's shadow (`chip-model`) or a translucent colour (the effort label).
The glyphs themselves match.

**Identical, every pixel:** the page and scroller backgrounds; every solid fill (composer well,
popover well, chip hover, send button, kbd wells), because the OKLab colour mixes round to the same
bytes; every straight edge of every box, border and background (Blink's pixel snapping
reproduced); the composer's straight border runs; all glyphs drawn over an exact background; the
layout of every box and text fragment, to the LayoutUnit (1/64 device px).

**Not identical**, by owner (`chip-model` adds the popover):

| Element                              | Pixels        | Cause                                                                                                         |
| ------------------------------------ | ------------- | ------------------------------------------------------------------------------------------------------------- |
| popover box shadow                   | 32,016 (none Δ>16; `chip-model` has 33,017 Δ1 pixels in all) | Blurred rrect: Ganesh's analytic blur vs Graphite's. Same sigma and geometry; the blur profile rounds differently. |
| kbd borders (7 kbds)                 | 1,424 / 987   | Inner edge of the border DRRect is 1 light (Ganesh's analytic coverage at 0.5 px from the edge) plus corner AA. |
| standing dinosaur                    | 904           | Path, oval and stroke antialiasing (178 pixels Δ>16 on thin features: the arm stroke, the eye). Blush interior Δ1: blend rounding, below. |
| context ring, lucide icons, logo     | 190+110+112   | Stroke/path antialiasing; the Claude logo's many small subpaths.                                               |
| composer pill ends, send circle      | 135+71        | Curved rrect/oval edge coverage.                                                                               |

**Causes, generalised.** Each one comes from rasterizing with Ganesh m144 instead of Chromium's
Graphite (Dawn on Metal), Skia m160:

1. **Box-shadow blur.** Chromium paints `box-shadow` as a blurred rrect (sigma = blur/2, clipped
   out of the border box). This is reproduced exactly (`paint.shadow`), and only the blur
   implementation differs: most shadow pixels match and the rest are off by about 1. CPU raster
   (a triple box-blur approximation) is much worse: 53,754 pixels off against Ganesh's 32,016.
2. **Antialiasing of curves, strokes and paths.** Graphite renders rrects and ovals with its
   analytic render steps and small paths through a CPU-rasterized coverage atlas. Ganesh uses
   different analytic ops and tessellation. Straight, pixel-snapped edges agree; curved coverage
   differs by 1–30 levels on edge pixels.
3. **Translucent colour blending.** Ganesh hands a paint colour to the GPU as an **8-bit
   premultiplied vertex colour**; Graphite keeps it float. Example: the blush at opacity 0.5 over
   the skin gives 123.5, which Chromium rounds to 124 and Ganesh to 123. Passing colours as a
   colour shader fixes the rounding but switches off Ganesh's analytic blur and oval ops, and
   costs more than it gains (`gfx.SetFloatColors`, off by default).
4. **OKLab maths: no pixel cost.** Blink converts through skcms' D50 sRGB gamut and gets OKLab
   values about 4e-5 off the CSS reference matrices (`css/color_test.go` documents it). Every
   mixed colour in both states still rounds to the same byte, verified against the golden. Keep
   the D50 path in mind if a colour ever lands on x.5.

**Verdict on these numbers:** layout and text are solved. Every remaining non-text difference
traces to Ganesh m144 versus Graphite m160. The next step is to rasterize with Graphite (§9).

Reproduce:

```sh
pnpm install --frozen-lockfile && pnpm build
ln -sfn ~/.cache/claudesaurus-skia/m144 .tmp/skia           # the cgo flags look here
node spec/golden/capture.mjs --only welcome-light,chip-model --out .tmp/spike/golden --no-build
node go/internal/ui/spike/oracle/dump.mjs welcome-light .tmp/spike/welcome-light.json
node go/internal/ui/spike/oracle/dump.mjs chip-model .tmp/spike/chip-model.json
cd go && go run -tags skia ./cmd/ui-spike   # -backend cpu|metal, -bleed, -skia-text, -crop x,y,w,h, -row, -col
```

It writes `<state>.png`, `<state>.notext.png` and `<state>.diff.png` (grey = same, red = non-text,
blue = text) to `.tmp/spike/out`. It prints the layout check against the oracle, then the pixel
counts split into text and non-text, then the non-text pixels by owning box.

---

## 2. Architecture

```
 terminal (Rex pane, Kitty graphics)                     CEF (only for live html blocks, §5.5)
          ▲  damage rects → internal/term                           │ offscreen BGRA frames
          │                                                         ▼
 ┌──────────────── compositor: tiles + layers, Skia Graphite/Metal (§9) ─────────────────┐
 │  paint: display list per layer (boxes, text, SVG, images, external surfaces)          │
 ├───────────────────────────────────────────────────────────────────────────────────────┤
 │  layout: block / inline / flex / grid / table / positioned, LayoutUnits (§3)           │
 ├───────────────────────────────────────────────────────────────────────────────────────┤
 │  style: a restricted CSS cascade compiled from styles.css at build time (§4)           │
 ├───────────────────────────────────────────────────────────────────────────────────────┤
 │  widget tree (retained, DOM-shaped: tag + classes + attributes + text)                 │
 ├───────────────────────────────────────────────────────────────────────────────────────┤
 │  components (Go ports of the React components) ← store (port of store.ts)              │
 └───────────────────────────────────────────────────────────────────────────────────────┘
          ▲ input: keys, mouse, IME, paste (internal/term decodes)
```

### 2.1 Widget tree

This is a retained tree of `Node`s with the DOM's shape: a tag, class list, attributes, inline
style (React's `style={{"--effort-color": …}}` becomes per-node custom properties), and text
children. Keeping it **DOM-shaped** matters: the stylesheet's selectors (`:is(…)`, nesting,
`:has(…)`, `:hover`, `.a .b`) then match unchanged, and every golden can be checked box by box
against Chromium's DOM (§8). Components are Go functions that build or update subtrees from store
state. Port them one for one from the `.tsx` files, keeping the element structure, classes and
text exactly, including whitespace-only text nodes: `{" "}` changes inline layout. Reconcile by
keyed diff (React semantics) so focus, selection, scroll and animation state live on stable
nodes.

The spike's `layout.Node` is the seed: `Tag`, `Cls`, `S Style`, `Kids`, `IsText/Text`, and
`Replaced/Content` for SVG, textareas and images. Its `Style` is today's hand-cascaded computed
style; §4 replaces that.

### 2.2 Style

Compile `src/ui/styles.css`, `surfaces.css`, `swarms.css` (and `src/pr/styles.css` for the PR
viewer) at build time into Go rule tables: selector matchers plus declarations. Resolve per node at
runtime into a computed `Style` (the spike's struct, extended per §4). Requirements:

- the selector subset in §4.3, matched right to left, with an invalidation set per node class so
  a hover or state flip restyles only what can change;
- the cascade: specificity, source order, `!important` (unused today: assert that), inheritance
  of the inherited properties, and the `initial` values. `Style.Inherit()` in the spike is the
  inheritance table, to be completed;
- custom properties with `var()` fallback, substituted at computed-value time;
- computed-value maths exactly as Blink: `rem`/`em` against the root's 15 px, zoom (×2) before
  snapping, `calc()` and `min()`/`max()` in float then to LayoutUnit by truncation;
  `color-mix(in oklab, …)` premultiplied (`css.Mix`); `oklch()` (`css.OKLCH`).

### 2.3 Layout

The spike's engine (`layout/`) already matches Chromium exactly on its subset. Rules it learned
that **must** be kept:

- Lay out in **device pixels** (Blink zooms for DSF) with **LayoutUnits of 1/64 px**. Convert
  lengths by truncation (`LU`), text widths by ceiling (`LUCeil`), line heights as
  `LU(LURound(fontPx) × multiplier)`. That is how 13.2 px × 1.55 at 2× becomes 40.921875, not
  40.90625.
- Font metrics: the ascent and descent each rounded to whole device px; half-leading
  `floor((lineHeight − (A+D)) / 2)`; the line box from the root's strut plus each inline box's
  strut plus atomic inlines' margin boxes; a text fragment's top at `baseline − A`.
- Device font size floored to hundredths (Blink's font cache precision; from the text spike).
- Flexbox: base size from basis, then width/height, then max-content; the automatic minimum size
  (min-content unless overflow is set); grow and shrink with LU truncation per item; auto margins
  absorb free space before justify-content, and the remainder of an uneven split goes to the
  first one; baseline alignment.
- Block flow: sibling margin collapsing; auto horizontal margins centre a fixed-width block.
- Absolute positioning against the nearest positioned ancestor's padding box, with
  `bottom: calc(100% + x)`; shrink-to-fit width clamped by min and max width.
- Whitespace: collapse within and across text nodes; trailing spaces hang and are excluded from
  `text-align` offsets.

Still to build: grid (two templates, §4.1), tables (Markdown), `position: fixed` and `sticky`
(none today: assert), floats (none), multi-line flex wrap, `overflow` scroll containers,
`@container` queries, `-webkit-line-clamp`, `overflow-wrap: anywhere`, `white-space: pre/pre-wrap`,
`tab-size`, bidi (not used by the UI chrome; Markdown content may contain RTL text, which needs
ICU bidi), and lists with markers.

### 2.4 Paint

Display lists per layer, recorded from the laid-out tree and replayed into Skia. Blink's painters,
as reproduced in `paint/`:

- Box decorations on **pixel-snapped** rects (`ToPixelSnappedRect`: round x and y, width =
  round(x+w) − round(x)); radii in device px, constrained by Blink's scale-down rule; percent
  radii elliptical.
- Background bleed avoidance: under an opaque border, the background is inset by half the border
  width (measured: slightly fewer differing pixels).
- Border as one DRRect when all four sides share colour and style (the app only uses solid);
  `dashed` (the queued-draft border) needs Blink's dash pattern painter.
- `box-shadow`: the shadow rrect (offset, spread) blurred with sigma = blur·zoom/2, under an
  antialiased clip-out of the border box, painted before the background.
- Inline SVG: the viewport is the pixel-snapped border box, then the viewBox transform. Under a
  CSS transform (the context ring's `rotate(-90deg)`) the fractional offset stays in the transform
  and nothing is snapped.
- `opacity`: a layer, except that one draw folds its alpha into the paint (cc's optimisation).
- Paint order: CSS stacking contexts. The spike defers `z-index > 0` positioned boxes;
  implement Appendix E (backgrounds, floats, inlines, positioned by z) in full.
- **Text: the text spike's method.** Build each glyph's grayscale coverage on the CPU (CoreText
  via Skia, no hinting, subpixel positions, linear metrics, no embedded bitmaps, zero contrast,
  gamma 1) and blend it **per glyph** into the 8-bit destination, rounding once:
  `dst = round((c·a + dst·(255−a)) / 255)`. Do it after the layer's boxes and before the next
  layer, so popovers still cover the text beneath. Lines paint at the **snapped line top** plus
  the baseline offset. The spike does exactly this (`gfx.BlendText`, `painter.flush`).
- Damage: record display items with bounds; on change, diff old and new lists per layer, union the
  changed bounds, re-raster only those tiles, and send the changed tiles to `internal/term` (Kitty
  graphics placement per tile). Scrolling translates tile layers: scroll by moving tiles, raster
  only the exposed strip.

### 2.5 Input, focus, text editing

- Events come from `internal/term`'s decoder. Hit-test by walking paint layers in reverse z order
  against snapped border boxes and clips. Dispatch with DOM semantics: capture, target, bubble;
  `:hover`/`:active`/`:focus-visible` state flips restyle through the invalidation sets.
- Focus: tab order (DOM order, `tabindex`), the focus-visible heuristics (keyboard yes, mouse no),
  and a focus ring painted as Chromium's `outline: auto` would be.
- **Text editing**: one editor engine for the composer textarea and the question form's input,
  §5.8.
- Selection and copy in the timeline: a DOM-like Range over text nodes, painted with `::selection`
  (`color-mix(in oklab, var(--blue) 28%, transparent)`), and copy serialising text the way
  Chromium's `innerText` does for the copied ranges.

### 2.6 Scrolling and animation

- Scroll containers (`overflow: auto`): content offset, momentum-free wheel deltas as the terminal
  delivers them, `scrollIntoView`, the chat's stick-to-bottom logic (port `store.ts`/`App.tsx`
  behaviour, not Chromium's anchoring), and scrollbars styled per `::-webkit-scrollbar`
  (10 px, thumb `var(--line)`, radius 5, 2 px transparent border with `background-clip`).
- Animation: one clock, frame-driven (the term's frame pacing). CSS `transition` (16 uses:
  colour, opacity, transform, `stroke-dasharray`, width) needs Chromium's cubic-bezier easing and
  per-property interpolation: colours in premultiplied OKLab if declared, else sRGB.
  `@keyframes` (one: `steps(4)`), `@starting-style` (two). The dinosaur and the celebration are
  JS-driven (`Dinosaur.tsx` `pose(u)`), so port them as Go functions of time, unchanged.

---

## 3. What the spike's code is, file by file

| Path                         | What                                                                                       |
| ---------------------------- | ------------------------------------------------------------------------------------------ |
| `gfx/shim.{h,cpp}`, `metal.m`, `gfx.go` | Skia C API: CPU or Ganesh-Metal offscreen surface, rrect/DRRect/blur/path/oval/SVG, HarfBuzz shaping (SkShaper), per-glyph text blend. |
| `css/color.go`               | sRGB↔OKLab, `color-mix(in oklab)` premultiplied, `oklch()`.                                |
| `layout/`                    | Style model, block flow, flex, inline formatting with baselines, absolute positioning.     |
| `paint/`                     | Box decorations, shadows, inline/background SVG, placeholder, text layers.                 |
| `screens/`                   | The two states as trees; each style rule is commented with the selector it transcribes.   |
| `oracle/dump.mjs`            | Replays a golden state in the capture Chromium and dumps every box, computed style and text line rect. |
| `cmd/ui-spike`               | Layout check against the oracle, pixel diff, text/non-text split, crops.                   |

---

## 4. The CSS the app uses (the engine's contract)

From `src/ui/{styles,surfaces,swarms}.css` and `src/pr/styles.css`: 173 properties (about 60 of
them custom properties). Anything not listed should be **rejected at build time** by the style
compiler, so the engine never meets CSS it does not implement.

### 4.1 Properties and the values used

- **Box model:** `box-sizing` (border-box everywhere via `*`, content-box once), `width`,
  `height`, `min-/max-width`, `min-/max-height`, `margin(-top/right/bottom/left)` (including
  `auto`), `padding(-*)`, `padding-block`, `border`, `border-top/right/bottom/left`,
  `border-bottom-width`, `border-color`, `border-bottom-color` (solid; one dashed),
  `border-radius` (px, rem, 50 %, 999px), `outline`, `outline-offset`, `inset`.
- **Display:** `block`, `inline-block`, `flex`, `inline-flex`, `grid`, `inline-grid`, `none`,
  `-webkit-box` (with `-webkit-box-orient: vertical` and `-webkit-line-clamp: 2|3`, i.e.
  line clamping).
- **Flex:** `flex` (shorthands `1`, `1 1 0`, `none`, …), `flex-basis`, `flex-shrink`,
  `flex-direction: column`, `flex-wrap: wrap`, `gap`/`row-gap`/`column-gap`,
  `align-items: baseline|center|flex-end|flex-start`, `align-self: center|flex-start`,
  `justify-content: center|flex-end|space-between`, `place-items: center`.
- **Grid:** `grid-template-columns: 0.8rem minmax(0,1fr) auto auto` and
  `1.15rem minmax(0,1fr) auto`, `grid-column`. Implement fixed + `minmax(0,1fr)` + `auto` tracks,
  auto-placement by row. Nothing else.
- **Positioning:** `position: static|relative|absolute|fixed`, `top/right/bottom/left` with
  `calc()`, `z-index`.
- **Overflow:** `overflow`, `-x`, `-y`: `auto|hidden|visible`; `text-overflow: ellipsis`;
  `scrollbar-width: none|thin`; `::-webkit-scrollbar(-thumb)`; `container-type: size` and
  `@container (max-width: …)` (two queries), `100cqh`.
- **Text:** `font` (shorthand `inherit`), `font-family` (Inter Variable, JetBrains Mono Variable,
  KaTeX families for math), `font-size`, `font-weight` (400–700, including 650),
  `font-style: italic`, `font-variant-numeric: tabular-nums`, `line-height` (number and length),
  `letter-spacing`, `text-align: left|center|right`, `white-space: normal|nowrap|pre|pre-wrap`,
  `overflow-wrap: anywhere|normal`, `word-break: normal`, `tab-size: 4`,
  `text-decoration: underline|underline dotted|line-through|none`, `text-underline-offset`,
  `vertical-align: middle`, `-webkit-font-smoothing: antialiased`, `list-style` (disc, circle,
  square, decimal, lower-alpha, none).
- **Paint:** `color`, `background` (colour, one `linear-gradient`, `url(svg) center / contain
  no-repeat`), `background-clip`, `box-shadow` (16: outer, with spread, multiple), `opacity`,
  `transform` (`rotate`, `translate`, `skew`) with `transform-origin`, `mask` (the agent logo with
  `data-mask`), `visibility`, `color-scheme`, `appearance: none` and the
  `::-webkit-slider-*` pseudo-elements (the effort slider: a custom-drawn range input).
- **SVG presentation:** `fill`, `stroke`, `stroke-width`, `stroke-linecap`, `stroke-linejoin`,
  `stroke-dasharray`, plus `pathLength`.
- **Tables (Markdown):** `border-collapse: collapse`.
- **Interaction:** `cursor`, `pointer-events`, `user-select: none`, `resize: none`.
- **Motion:** `transition` (with `transition-delay`), one `@keyframes` with
  `animation-timing-function: steps(4)`, `@starting-style`.

### 4.2 Values and functions

`var()` (432 uses), `color-mix(in oklab, …)` (79), `calc()` (12), `min()`/`max()`, `minmax()`,
`rotate()/translate()/skew()`, `linear-gradient()`, `steps()`, `oklch()` (inline styles), `url()`
for SVG data URIs. Units: `px`, `rem`, `em`, `%`, `vw`, `vh`, `cqh`, `deg`, `s`.

### 4.3 Selectors and at-rules

Type, class, attribute (`[data-scheme="dark"]`, `[data-status=…]`, `[data-mask]`,
`[data-has-top-corner]`), descendant, child (`>`), `:is()` (88), `:not()`, `:has()` (7, used as a
parent condition: compile it to an invalidation on the subject's children), `:hover`, `:focus`,
`:focus-visible`, `:focus-within`, `:disabled`, `:first-child`, `:last-child`, `::placeholder`,
`::selection`, `::before`/`::after` (with `content`), and CSS nesting (`&`). At-rules: `@import`,
`@media` (width only), `@container`, `@keyframes`, `@starting-style`. The PR viewer's Tailwind
`@theme`/`@utility`/`@apply`/`@custom-variant`/`@layer`: expand them with Tailwind at build time
and feed the generated CSS to the style compiler.

### 4.4 UA defaults the app relies on

The `button` reset (inline-block, centred text, then `font: inherit`), `textarea` (inline-block,
placeholder in a shadow box with the textarea's padding and line-height), `kbd`, `h1–h6`, `p`,
`ul/ol/li` margins and markers, `table` and cell padding, `a`, `code/pre`, `blockquote`, `hr`,
`input[type=range]`. Transcribe exactly those rules from Chromium's `html.css`; nothing else.

---

## 5. The hard parts

### 5.1 Markdown (GFM with sanitized raw HTML)

Port the pipeline, not the output: the app uses `react-markdown` + `remark-gfm` +
`rehype-raw` + `rehype-sanitize` (+ math). Parse with **goldmark** (GFM extensions: tables,
strikethrough, autolinks, task lists), and keep raw HTML through an HTML5 tokenizer
(`golang.org/x/net/html`) followed by a sanitizer configured to match `rehype-sanitize`'s default
schema exactly (allowed tags and attributes, `clobber` prefixes on `id`/`name`, URL protocols).
Emit the **same element tree** react-markdown emits (`<p>`, `<ul><li>`, `<table><thead>`,
`<pre><code class="language-x">`, `<input type=checkbox disabled>`), so styles.css's `.markdown`
rules apply unchanged.

Parity test: a corpus (the `markdown.json` fixture and remark-gfm's spec tests) rendered by both
the JS pipeline (run in Node, serialised to HTML) and the Go one; compare the trees, not the
pixels. Differences between commonmark implementations are the main risk (lazy continuation,
HTML block types 1–7, emphasis edge cases): goldmark passes the CommonMark spec, so focus the
corpus on GFM and raw HTML.

### 5.2 Syntax highlighting identical to highlight.js

Do not translate grammars by hand. **Run highlight.js itself** in an embedded JS engine
(`goja` or QuickJS through cgo) on each code block, take its HTML (`<span class="hljs-…">`), and
parse it into nodes. It is pure JS with no DOM, about 1 MB with the languages the app registers,
and highlighting is off the UI thread and cached by (language, code). Identical output by
construction. Measure goja's speed on large blocks; QuickJS is roughly 5–10× faster if goja falls
short.

### 5.3 KaTeX

Same approach: **run KaTeX's `renderToString`** in the embedded JS engine (KaTeX needs no DOM
for string output), then lay out its HTML+CSS natively. KaTeX's output is absolutely engineered
inline-block boxes with `vertical-align` in `em`, `.vlist` tables of `display: inline-table`,
struts, and the `KaTeX_*` fonts. The layout engine must add: `display: inline-table` and
`table-cell` in the narrow way KaTeX uses them, `vertical-align` with lengths, negative margins,
`position: relative` offsets, `border-bottom` rules for fraction bars, and its SVG for
stretchy delimiters and `\sqrt`. Budget it as its own sub-project. The golden
`markdown-table-math` is the acceptance test; add a math-only golden page with KaTeX's test set.

### 5.4 The PR diff viewer (`@pierre/diffs` + Shiki)

Two parts.

- **Tokens:** run Shiki in the embedded JS engine. Shiki's TextMate grammars need the Oniguruma
  regex engine: Shiki ships a JS regex engine (`createJavaScriptRegexEngine`), so use that and
  skip the WASM. Cache tokens per file and version, off-thread, as the worker does today.
- **Rendering:** `@pierre/diffs` builds a DOM of rows, gutters, hunks, split and unified views
  with its own CSS in a shadow root. Port its row model to Go (it is data: hunks → rows) and
  render rows as native widgets styled by its stylesheet, which goes through the style compiler
  like the rest. Virtualise rows (only the visible window is laid out). The goldens `pr-code`,
  `pr-code-diff` and `pr-code-split` are the acceptance tests. This is the largest single piece of
  UI.

### 5.5 Live ```` ```html ```` blocks: CEF as a separate surface

Keep CEF for exactly these (and for anything that ever needs a web page): one offscreen CEF
browser per visible html block, sized to the block's content box at the same DSF and fed the same
document the iframe gets today (sandboxed, `srcdoc` semantics, scripts allowed, the height
reporting the app already does). Composite its `OnPaint` BGRA buffer into the native layer tree
as an **external surface layer** at the block's snapped rect, clipped by the scroller. Route
input in the block's rect to CEF (`SendMouseEvent`/`SendKeyEvent` with translated coordinates)
and focus with it. Pixel parity holds by construction: it *is* Chromium, at the same scale.
Throttle offscreen blocks (`WasHidden`) to save CPU, and keep one CEF process for all of them.

### 5.6 Video

Decode with AVFoundation through a small Objective-C shim (`AVPlayer` + `AVPlayerItemVideoOutput`,
pulling `CVPixelBuffer`s per frame), upload each frame as a Skia image, and draw it with
`object-fit` as the `<video>` element did. Native controls must match Chromium's media controls
pixel for pixel: they are plain HTML/CSS in Chromium (`media_controls`), so reimplement them as
widgets from that CSS, or keep video in CEF as in §5.5 if the controls prove expensive. Recommend
the CEF route first: video is rare, and the golden for it then matches for free.

### 5.7 The celebration

It is already procedural: `Celebration.tsx` and `Dinosaur.tsx` compute SVG transforms from time
(`pose(u)`, seeded random, `requestAnimationFrame`). Port those functions to Go verbatim (same
`n()` rounding to two decimals; same seeded PRNG as `bridge.js`'s and the app's) and draw the SVG
shapes with the spike's SVG painter. The goldens `celebration-enter` and `celebration-roar` pin
two instants on the fake clock; add more instants to the suite.

### 5.8 The composer's textarea

The hardest interactive piece. Build one native editor:

- Model: a UTF-8 string plus selection anchor and focus (UTF-16 offsets internally for parity
  with the JS store's logic).
- Layout: the textarea's `pre-wrap` wrapping, the auto-height logic (`Composer.tsx` sets height to
  `scrollHeight`, max 40vh, then scrolls), the caret (Chromium's: 1 device px wide at 1×, so 2 px
  here, in `caret-color` = `currentColor`, blinking 500 ms on and off, reset on input), the
  selection highlight (`::selection`), and placeholder painting (done in the spike).
- Editing: insertion, deletion by grapheme (ICU break iterator), word moves (ICU word breaks, the
  macOS rules for ⌥←/→), line moves with a goal x, Home/End, select all, undo/redo coalescing like
  Chromium's (typing runs merge; a caret move ends the run), paste of text and images (the app's
  attachment flow).
- IME: the terminal delivers composed text, not marked text, so pre-edit has nothing to show.
  If Rex later forwards marked text, draw it underlined as Chromium does.
- Keys the app handles itself (enter to send, shift+enter for a newline, ↑ for history, `/` menus,
  esc) stay in the ported component logic, ahead of the editor.

---

## 6. Estimate against `spec/FEATURES.md`

FEATURES.md marks each feature HTML, Logic or Term. Logic and Term features are already in Go
or are separate work. Native UI work is the **HTML** features: 93 of 222 (features whose Engine tag
includes HTML), plus the shared engine. Sizes are in engineer-weeks for an agent team with
the golden suite running; "Lines" are rough Go lines.

| Area                                                        | HTML features                                   | Work                                                                                                        | Weeks | Lines   |
| ----------------------------------------------------------- | ----------------------------------------------- | ----------------------------------------------------------------------------------------------------------- | ----- | ------- |
| Engine: style compiler, cascade, invalidation               | all                                             | §2.2, §4                                                                                                    | 3     | 6k      |
| Engine: layout (block, inline, flex, grid, table, positioned, scroll, line-clamp, bidi) | all                       | Extend `layout/`; oracle-checked                                                                            | 5     | 9k      |
| Engine: paint, layers, damage, compositor, Graphite         | all                                             | §2.4, §9                                                                                                    | 3     | 5k      |
| Engine: input, focus, selection, scrolling, animation       | all                                             | §2.5, §2.6                                                                                                  | 3     | 5k      |
| Text (itemization, fallback, line breaking, bidi, caching)  | all                                             | Productionise the text spike                                                                                | 2     | 3k      |
| §4 Chat timeline                                            | 33 (C1, C3–C7, C9–C23, C25, C26, C28, C29, C31–C38) | Bubbles, tool cards, folds, thoughts, notices, subagent cards, jump-to-latest, toasts                        | 5     | 10k     |
| — Markdown (part of C)                                      |                                                 | §5.1                                                                                                        | 2     | 3k      |
| — highlight.js + KaTeX (C9, C10)                            |                                                 | §5.2, §5.3: embedded JS + KaTeX layout                                                                       | 4     | 4k      |
| — html blocks + video in CEF (C12, C16)                     |                                                 | §5.5, §5.6                                                                                                  | 2     | 2k      |
| §5 Composer, menus, chips                                   | 16 (K1, K10, K11, K13–K16, K18–K25)             | The editor (§5.8), slash and agent menus, popovers, chips, effort slider, context ring                       | 4     | 6k      |
| §7 Sign-in, connecting (G7, G9, G15)                        | 3                                               | Screens                                                                                                     | 0.5   | 0.8k    |
| §8 Subagent cards and rows (M7–M9, M13, M19, M21)           | 6                                               | Cards, update rows, activity                                                                                | 1     | 1.5k    |
| §10 PR viewer                                               | 17 (V3–V6, V9–V16, V21, V22, V24, V26)          | Summary, timeline, actions menu, the diff viewer (§5.4) with Shiki                                           | 6     | 10k     |
| §11 Side panel                                              | 7 (D1, D3–D7, D11)                              | Panel, activity, PR summary, narrow modes                                                                    | 1.5   | 2.5k    |
| §12 Dinosaur and celebration (X1–X3, X5)                    | 4                                               | §5.7                                                                                                        | 1     | 1.5k    |
| §13 (3 HTML, incl. O5, O6), §1 (1), §3 (3)                  | 7                                               | Theme following, dark scheme, font bundling                                                                 | 0.5   | 0.8k    |
| Golden suite growth and parity fixes                        | —                                               | §8: more states, then chasing the last pixels                                                                | 4     | 2k      |
| **Total**                                                   | **93**                                          |                                                                                                             | **~47** | **~73k** |

Roughly 70–75k lines of Go plus about 3k of C++/Objective-C shim. A large team of agents can run
the area rows in parallel once the engine rows (about 16 weeks, partly parallel) exist. The
critical path is style → layout → the timeline and composer.

---

## 7. Order of work

1. **Graphite.** Build Skia with Graphite Metal (§9) and rerun this spike. Expect the shadow and
   AA differences to vanish. If they do not, that is the verdict's risk made concrete, and
   everything else waits on it.
2. Style compiler over the real stylesheets; delete `screens/`' hand cascade; the two spike states
   must stay exact.
3. Layout coverage driven by the goldens in this order: `welcome-*`, `chip-*`, `slash-menu*`,
   `model-menu`, `agent-menu*`, `conversation*`, `tools-*`, `markdown-*`, `permission*`,
   `question-*`, `notices*`, `subagents-*`, `side-panel-*`, `pr-*`, `celebration-*`.
4. Interaction (editor, focus, scrolling, hover) with interaction goldens (§8).
5. Swap the CEF page for the native UI behind a flag; keep CEF for html blocks and video.

---

## 8. Keeping pixel parity: the goldens as the test suite

The suite has two levels, both run on every change.

1. **Layout oracle (exact).** For each state in `spec/golden/states.json`, `oracle/dump.mjs`
   records every element's border box, computed style and every text node's line rects from the
   capture Chromium. Check these in as `spec/golden/layout/<state>.json`, regenerated with the
   PNGs. The native renderer replays the same state (fixture, clock, steps: `capture.mjs
   --target` already hands a renderer the state and the steps with resolved click coordinates)
   and compares **box by box in LayoutUnits, tolerance 0**, as `cmd/ui-spike` does. This
   localises a failure to an element and a property before any pixel is compared, and it is
   independent of the raster backend.
2. **Pixels.** `capture.mjs --target 'go run ./cmd/ui -golden-state'` renders every state
   natively, then `--compare` diffs it. Each state gets a budget file
   (`spec/golden/budget/<state>.json`): allowed differing pixels split text/non-text and max Δ,
   starting at the measured numbers and **only allowed to go down** (CI fails if a count rises;
   lowering it is part of the change that improves it). The target is 0/0. Diff images are CI
   artifacts. Classify text by the renderer's own glyph ink, as `cmd/ui-spike` does, so box
   pixels near text are not hidden.

Rules:

- Goldens are regenerated only with the pinned Chromium and `--force-device-scale-factor=2`, and
  a Chromium bump is its own change that also re-baselines the oracle.
- Every new UI feature lands with a golden state (fixture + steps) before its native
  implementation, which is how the React side stays the reference until it is deleted.
- Add interaction states: hover, focus-visible, a selection, the caret at fixed positions, a
  textarea with wrapped text, scrolled positions. The fake clock makes animation frames
  deterministic; add frames for transitions at fixed times.
- Unit tests for the pure parts against Blink's numbers: colour (`css/color_test.go`), line-height
  rounding, flex distribution, metrics.

---

## 9. The raster backend: why Graphite, and how

Chromium 160 rasterizes this page with **Skia Graphite on Dawn/Metal**
(`chrome://gpu`: Skia Backend `GraphiteDawnMetal`, ANGLE Metal). The prebuilt m144 at
`~/.cache/claudesaurus-skia/m144` has Ganesh (GL/Metal) and CPU only. Measured here:
Ganesh-Metal leaves 2,950 / 34,533 non-text pixels (`welcome-light` / `chip-model`) and CPU
leaves 3,635 / 57,083. Both differ from
Graphite in the same places: blur profiles, curved and path coverage, and translucent colour
precision.

Build Skia at **Chromium 160's Skia revision** (`Skia/160 bfb86041879c5552e8a138f7d703bde059e2f3a3`
from `chrome://gpu`) with `skia_enable_graphite=true skia_use_metal=true` (native Graphite
Metal), and also try `skia_use_dawn=true` (Graphite on Dawn → Metal, exactly Chromium's stack, at
the cost of building Dawn). Use the same GN flags Chromium uses where they affect raster
(`SK_GANESH` off, Chromium's `SkUserConfig` defines). Then rerun `cmd/ui-spike -backend graphite`
(add it to the shim: `skgpu::graphite::ContextFactory::MakeMetal`, a Recorder, `snap()`/
`insertRecording()`/`submit()`, `asyncRescaleAndReadPixels` or a readback). Text keeps the CPU
per-glyph blend (§2.4), which already matches. Pinning Skia to Chromium's revision is also the
policy afterwards: bump both together, re-baseline the goldens and run the suite.

---

## 10. Verdict

- **Layout: solved.** On the two states every box and every text fragment matches Chromium to the
  1/64 px LayoutUnit, using a small engine (about 1,200 lines) that does what Blink does at each
  rounding step. That generalises: the rules are few and the oracle finds each one in minutes.
- **Text: solved** by the text spike, confirmed here: every glyph over an exact background is
  identical, including weight 650 with letter-spacing, mono, tabular numbers and the popover's
  menu.
- **Colours: solved.** OKLab mixes round identically.
- **Raster: not solved with Ganesh m144, very likely solved with Graphite at Chromium's revision.**
  Every remaining difference is a rasterizer implementation detail, not a modelling error: 93 % of
  `chip-model`'s non-text pixels are the popover's shadow, off by about 1. The spike cannot prove Graphite closes
  the gap, because the prebuilt has no Graphite. That is the one experiment to run before
  committing to the full build.
- **Cost:** about 47 engineer-weeks and 75k lines (§6) for full parity, of which KaTeX, the PR
  diff viewer and the text editor are the riskiest pieces. html blocks and video stay in CEF by
  design. Pixel-identical native rendering is achievable for the app's UI chrome and Markdown, at
  the price of pinning Skia to Chromium's revision and carrying a CSS engine scoped to the app's
  own stylesheet.
