# Full native golden sweep

**Production** — 13 exact frames, 57 near and 0 far. 40 states match every checked box and fragment.

**CEF** — 53 exact frames, 17 near and 0 far.

Near means 1–1,000 different RGB pixels, far means more than 1,000. This reporting threshold is a choice for this survey. Only zero is pixel parity. Full-frame comparisons use the same Chromium and native viewport at 2×. The two narrow captures use their own manifest widths.

## Integration history

| Native build                           | States | Exact | 1–1,000 px | Over 1,000 px |
| -------------------------------------- | -----: | ----: | ---------: | ------------: |
| 7cbd354 against old references         |     68 |     8 |         18 |            42 |
| f4dbcf1 against new references         |     68 |     9 |         21 |            38 |
| 53e9736                                |     68 |     9 |         26 |            33 |
| 71ce5bb                                |     68 |     9 |         28 |            31 |
| e5dfebe                                |     68 |    11 |         28 |            29 |
| 6194a71                                |     68 |    11 |         29 |            28 |
| 251bbfb                                |     68 |    11 |         30 |            27 |
| 4c9946c, original states               |     68 |    11 |         35 |            22 |
| 4c9946c, including Projects and Swarms |     70 |    11 |         35 |            24 |
| a451942                                |     70 |    11 |         39 |            20 |
| da1d8cc                                |     70 |    13 |         49 |             8 |
| 338d627                                |     70 |    13 |         57 |             0 |

Compared with 80581bb, all seven standalone PR states and both embedded PR states improved. The other 61 were unchanged. The largest residual is 977 pixels on side-panel-activity-dark. The reference images and CEF comparison are unchanged.

In the preceding round, 44 states improved, 26 were unchanged and none had more differing pixels. All eight far states showed a PR, either standalone or embedded. Skia and Dawn now match Chromium 158. Single-fill opacity and the geometry and compositing of scrollbar thumbs changed in this round.

The latest sweep has 56 states with zero differing text pixels, including every conversation, streaming and Markdown state. The Projects dashboard matches all 47 nonempty boxes and seven text runs in the wrapper-independent check.

## Preview clock and Latest at 80581bb

Five updated references freeze the sandboxed preview at 1,000 ms in the test harness only. The native sweep used all 70 committed PNGs with the existing outer DOM snapshots. A second native render of all five changed states produced byte-identical PNGs. CEF was rerendered for those five and compared across all 70 using the previous outputs for the other 65. Four refreshed CEF frames were exact and the copied toast differed by 11 pixels.

Neither Latest state regressed against the preceding full sweep. Light fell from 871 to 111 and dark from 1,059 to 301. In each frame just 14 differences lie inside the visible iframe (x=47–1532, y=971–1098). Outside it the counts are 97 light and 287 dark, matching the composer's isolated measurements in [EDGES.md](../../ui/parity/EDGES.md). Compared with the earlier isolated dark count of 244, the 43-pixel increase persists outside the iframe. There are 82 pixels at x=1595 on the dark thumb with a one-level blue rounding difference, replacing 42 endpoint errors. Light has no right-gutter differences.

## Formula comparisons

Both layout checks compare the outer rectangle of each formula and stop there. Inline math uses `span.katex`. Display math uses `span.katex-display`. The strict checker still requires the correct tag, class and exact rectangle in tree order. Chromium exposes a nested KaTeX DOM where native Go measures and paints a single formula. The full-frame pixel comparison includes the entire formula.

The separate KaTeX oracle matched 338/338 boxes and images with zero differing pixels. In the integrated Markdown states two inline formula boxes still measure 23.2734375 CSS px high in Go and 21.5 in Chromium. Their positions and widths agree. These remain strict mismatches at `go/internal/ui/widgets/math/math.go:76`. All Markdown text fragments match.

## Scrollbars in production and in the reference

The same overflowing static chat was rendered offscreen using the normal CEF host (page-demo shot) and the installed Pixel Electron runtime with Pixel’s macOS shared-texture settings. Both showed the vertical thumb at rest and while scrolling. In Electron the scroll position changed from 250 to 78 CSS px, and offsetWidth/clientWidth stayed 800/790. The styling at src/ui/styles.css:69–79 requests a 10 px track and a rounded thumb inset by 2 px. The side-panel tab strip opts out at styles.css:1715. The normal CEF defaults and Pixel bootstrap have no hide switch. Playwright 1.65 adds --hide-scrollbars to headless Chromium’s default arguments. The capture excludes that argument at spec/golden/capture.mjs:77 and the CEF target uses the normal host setting at go/cmd/page-demo/golden.go:112. No overlay feature flag or forced CSS gutter is needed. On the new Chromium capture, conversation has an 800/790 scroller with computed scrollbar-gutter auto and welcome-light has 800/800.

Production reserves a vertical gutter on overflow at go/internal/ui/layout/layout.go:20 and paints the thumb at go/internal/ui/paint/paint.go:356.

## Reading the tables

The first four measurement columns use production settings. Boxes and runs are exact/expected. A + suffix counts extra native children at compared nodes. Each box or run cell shows the strict comparison first. After the middle dot comes a separate count that tolerates changes in wrappers. For boxes this follows ui-viewers, counting nonempty tag and rectangle matches once each. For text it matches the entire text node, fragment index and rectangle. Only the strict comparison contributes to the summary. CEF px counts all differing RGB pixels on the same reference. The prior column shows the total native difference at 80581bb against the same goldens. The checker in go/cmd/ui-chat/compare.go walks the body in order, checks tag, class and exact rectangles, and counts identical text fragments at identical positions. A differing wrapper or child order can invalidate its whole subtree, especially in the PR viewer. SVG and embedded frame interiors are checked through pixels. A second tiled Graphite draw without glyphs identifies text differences inside native text boxes within one pixel of ink. Displaced reference glyphs outside that mask count as other pixels.

The right column identifies the leading visible discrepancy or the first component to inspect. Locations are relative to go/internal/ui/widgets. Attribution is diagnostic, not a claim that all differences originate on that line. A zero-pixel row can still have different invisible markup.

## Shell and startup

| State         |         Boxes |          Runs | Text px | Other px | CEF px | Prior px | Main difference and owner                              |
| ------------- | ------------: | ------------: | ------: | -------: | -----: | -------: | ------------------------------------------------------ |
| welcome-light | 44/44 · 43/43 | 21/21 · 21/21 |       0 |        0 |      7 |        0 | Exact pixels (shell/shell.go:105)                      |
| welcome-dark  | 44/44 · 43/43 | 21/21 · 21/21 |       0 |        0 |      6 |        0 | Exact pixels (shell/shell.go:105)                      |
| connecting    | 34/34 · 32/32 | 16/16 · 16/16 |       0 |        0 |      0 |        0 | Exact pixels (shell/shell.go:105)                      |
| auth          | 49/49 · 47/47 | 24/24 · 24/24 |       0 |      102 |      0 |      102 | Sign-in icons and button outlines (shell/shell.go:123) |
| failed        | 42/42 · 41/41 | 22/22 · 22/22 |       0 |        0 |      0 |        0 | Exact pixels (shell/shell.go:218)                      |
| update-toast  | 51/51 · 50/50 | 25/25 · 25/25 |       0 |        0 |      7 |        0 | Exact pixels (tools/notices.go:54)                     |

## Timeline and Markdown

| State                         |             Boxes |              Runs | Text px | Other px | CEF px | Prior px | Main difference and owner                                                                     |
| ----------------------------- | ----------------: | ----------------: | ------: | -------: | -----: | -------: | --------------------------------------------------------------------------------------------- |
| conversation                  |     95/96 · 94/95 |     62/62 · 62/62 |       0 |       78 |      0 |       78 | Transcript controls and composited preview edges (htmlblock/preview.go:188)                   |
| conversation-dark             |     95/96 · 94/95 |     62/62 · 62/62 |       0 |       84 |      0 |       84 | Transcript controls and composited preview edges (htmlblock/preview.go:188)                   |
| conversation-copied-toast     |     96/97 · 95/96 |     63/63 · 63/63 |       0 |      254 |     11 |      254 | Transcript controls and composited preview edges (htmlblock/preview.go:188)                   |
| conversation-unfolded         | 128/129 · 126/127 |     80/80 · 80/80 |       0 |       81 |      0 |       81 | Expanded turn controls and row widths (timeline/timeline.go:65)                               |
| conversation-jump-latest      | 128/129 · 126/127 |     80/80 · 80/80 |       0 |      111 |      0 |      111 | Control edges around Latest (shell/shell.go:243)                                              |
| conversation-jump-latest-dark | 128/129 · 126/127 |     80/80 · 80/80 |       0 |      301 |      0 |      301 | Dark thumb rounding and control edges (../paint/paint.go:356)                                 |
| streaming                     | 104/105 · 102/103 |     51/51 · 51/51 |       0 |       44 |      4 |       44 | Working animation and scrollbar paint (shell/shell.go:295)                                    |
| markdown-top                  | 141/143 · 140/142 |     93/93 · 93/93 |       0 |      175 |     10 |      175 | List marker and checkbox edges at the top of the transcript (markdown/view.go:40)             |
| markdown-table-math           | 141/143 · 140/142 |     93/93 · 93/93 |       0 |       41 |      0 |       41 | Inline formula heights differ. Residual pixels are outside the formula text (math/math.go:46) |
| markdown-blocks               | 139/141 · 138/140 |     92/92 · 92/92 |       0 |      109 |      0 |      109 | Composited SVG and HTML preview edges (htmlblock/preview.go:188)                              |
| markdown-html-source          | 158/160 · 157/159 | 121/121 · 121/121 |       0 |      232 |      0 |      232 | Source scrollport and foreground layer edges (code/block.go:89)                               |
| streaming-html                |     51/51 · 50/50 |     20/20 · 20/20 |       0 |      410 |      0 |      410 | Pending preview pencil, frame edges and scrollbar (code/block.go:89)                          |

## Composer and menus

| State               |         Boxes |          Runs | Text px | Other px | CEF px | Prior px | Main difference and owner                                                 |
| ------------------- | ------------: | ------------: | ------: | -------: | -----: | -------: | ------------------------------------------------------------------------- |
| slash-menu          | 75/75 · 74/74 | 41/41 · 41/41 |       0 |       35 |     20 |       35 | Menu shadow and rounded edges (composer/menu.go:18)                       |
| slash-menu-filtered | 54/54 · 53/53 | 27/27 · 27/27 |       0 |       30 |     20 |       30 | Menu shadow and rounded edges (composer/menu.go:18)                       |
| resume-menu         | 55/55 · 54/54 | 28/28 · 28/28 |       0 |        2 |      0 |        2 | Menu shadow and rounded edges (composer/menu.go:18)                       |
| model-menu          | 59/59 · 58/58 | 31/31 · 31/31 |       0 |       46 |     20 |       46 | Menu shadow and rounded edges (composer/menu.go:18)                       |
| agent-menu-loading  | 53/53 · 51/51 | 24/24 · 24/24 |       0 |       46 |      0 |       46 | Menu shadow and rounded edges (composer/menu.go:18)                       |
| agent-menu          | 91/91 · 89/89 | 36/36 · 36/36 |       0 |       58 |      0 |       58 | Agent menu highlights, shadow and rounded corners (composer/images.go:77) |
| agent-menu-filtered | 75/75 · 73/73 | 32/32 · 32/32 |       0 |      179 |      0 |      179 | Agent menu highlights, shadow and rounded corners (composer/images.go:77) |
| chip-model          | 69/69 · 65/65 | 32/32 · 32/32 |       0 |       11 |     29 |       11 | Popover edge and shadow rounding (composer/chips.go:83)                   |
| chip-mode           | 69/69 · 65/65 | 32/32 · 32/32 |       0 |       11 |     29 |       11 | Popover edge and shadow rounding (composer/chips.go:83)                   |
| chip-settings       | 52/52 · 51/51 | 26/26 · 26/26 |       0 |        0 |     22 |        0 | Exact pixels (composer/chips.go:83)                                       |
| chip-context        | 56/56 · 55/55 | 31/31 · 31/31 |       0 |        1 |      0 |        1 | Context ring and panel edges (composer/chips.go:108)                      |
| chip-effort         | 60/60 · 59/59 | 25/25 · 25/25 |       0 |        0 |     20 |        0 | Exact pixels (composer/chips.go:144)                                      |
| other-agent         | 40/40 · 39/39 | 20/20 · 20/20 |       0 |        0 |     15 |        0 | Exact pixels (composer/images.go:77)                                      |
| attachment          | 49/49 · 48/48 | 21/21 · 21/21 |       0 |       15 |     15 |       15 | Thumbnail and remove control edges (composer/images.go:155)               |
| queue               | 61/61 · 59/59 | 17/17 · 17/17 |       0 |       80 |      1 |       80 | Dashed queued-item borders and scrollbar paint (composer/widget.go:176)   |
| suggestion          | 38/38 · 37/37 | 12/12 · 12/12 |       0 |        0 |      0 |        0 | Exact pixels (composer/editor.go:428)                                     |

## Tools and notices

| State                 |             Boxes |          Runs | Text px | Other px | CEF px | Prior px | Main difference and owner                                                                |
| --------------------- | ----------------: | ------------: | ------: | -------: | -----: | -------: | ---------------------------------------------------------------------------------------- |
| tools-folded          |     57/57 · 56/56 | 28/28 · 28/28 |       0 |        0 |      0 |        0 | Exact pixels (timeline/timeline.go:126)                                                  |
| tools-unfolded-top    | 203/203 · 193/193 | 73/73 · 73/73 |       1 |       61 |      0 |       62 | Expanded tool spacing, scroll extent and earlier-call control (timeline/timeline.go:125) |
| tools-unfolded-bottom | 201/201 · 191/191 | 72/72 · 72/72 |       0 |      152 |      0 |      152 | Expanded tool spacing, scroll extent and earlier-call control (timeline/timeline.go:125) |
| tool-bash             | 223/223 · 213/213 | 90/90 · 90/90 |       1 |       85 |      0 |       86 | Tool controls, outlined icons and scrollbar rounding (tools/cards.go:101)                |
| tool-agent            | 218/218 · 207/207 | 77/77 · 77/77 |       0 |       84 |      0 |       84 | Tool controls, outlined icons and scrollbar rounding (tools/cards.go:101)                |
| tool-mcp              | 205/205 · 195/195 | 80/80 · 80/80 |       0 |       89 |      0 |       89 | Tool controls, outlined icons and scrollbar rounding (tools/cards.go:101)                |
| tool-diff             | 109/109 · 108/108 | 58/58 · 58/58 |       0 |       41 |      0 |       41 | Diff card allocation and line backgrounds (tools/cards.go:67)                            |
| tool-write-preview    |     59/59 · 58/58 | 28/28 · 28/28 |       0 |       18 |      0 |       18 | Preview surface and surrounding tool header (htmlblock/preview.go:235)                   |
| notices               |     78/78 · 77/77 | 28/28 · 28/28 |       0 |       74 |      0 |       74 | Notice icons and disclosure edges (tools/notices.go:10)                                  |
| notices-top           |     87/87 · 86/86 | 33/33 · 33/33 |       0 |       57 |      0 |       57 | Notice icons and disclosure edges (tools/notices.go:10)                                  |

## Prompts and animation

| State             |         Boxes |          Runs | Text px | Other px | CEF px | Prior px | Main difference and owner                                                    |
| ----------------- | ------------: | ------------: | ------: | -------: | -----: | -------: | ---------------------------------------------------------------------------- |
| permission        | 90/90 · 87/87 | 39/39 · 39/39 |       0 |       90 |      0 |       90 | Permission card edges and animated working indicator (shell/shell.go:295)    |
| permission-dark   | 90/90 · 87/87 | 39/39 · 39/39 |       0 |       45 |      0 |       45 | Permission card edges and animated working indicator (shell/shell.go:295)    |
| plan-popover      | 85/85 · 83/83 | 35/35 · 35/35 |     202 |      215 |      0 |      417 | Plan overlay edges and animation phase (prompts/prompts.go:268)              |
| plan-approval     | 65/65 · 63/63 | 23/23 · 23/23 |       0 |        0 |      0 |        0 | Exact pixels (prompts/prompts.go:113)                                        |
| question-form     | 60/60 · 59/59 | 15/15 · 15/15 |       0 |        0 |      0 |        0 | Exact pixels (prompts/prompts.go:214)                                        |
| question-link     | 43/43 · 42/42 | 10/10 · 10/10 |       0 |        0 |      0 |        0 | Exact pixels (prompts/prompts.go:214)                                        |
| question-preview  | 70/70 · 69/69 | 20/20 · 20/20 |       0 |       51 |      0 |       51 | Choice and preview wrappers, selected control paint (prompts/prompts.go:214) |
| celebration-enter | 38/39 · 37/38 |     8/8 · 8/8 |       0 |      287 |      0 |      287 | Dinosaur pose, antialiasing and simulation timing (celebration/view.go:58)   |
| celebration-roar  | 37/39 · 36/38 |     6/8 · 6/8 |       1 |      778 |      0 |      779 | Dinosaur pose, antialiasing and simulation timing (celebration/view.go:58)   |

## Activity and subagents

| State                      |               Boxes |            Runs | Text px | Other px | CEF px | Prior px | Main difference and owner                                                                 |
| -------------------------- | ------------------: | --------------: | ------: | -------: | -----: | -------: | ----------------------------------------------------------------------------------------- |
| subagents-timeline         | 143/148+1 · 142/142 |   63/64 · 63/64 |       1 |      175 |      0 |      176 | Agent status icons, event labels and row wrappers (subagents/rows.go:144)                 |
| subagents-updates          | 141/146+1 · 140/140 |   62/63 · 62/63 |       0 |      146 |      0 |      146 | Agent status icons, event labels and row wrappers (subagents/rows.go:144)                 |
| side-panel-toggle          | 143/148+1 · 142/142 |   63/64 · 63/64 |       1 |      175 |      0 |      176 | Agent status icons, event labels and row wrappers (subagents/rows.go:144)                 |
| side-panel-activity        |   244/244 · 242/242 | 93/102 · 93/102 |       9 |      690 |      0 |      699 | Activity card widths, elapsed labels and narrow scrim compositing (panel/panel.go:232)    |
| side-panel-activity-dark   |   244/244 · 242/242 | 93/102 · 93/102 |       0 |      977 |      0 |      977 | Activity card widths, elapsed labels and narrow scrim compositing (panel/panel.go:232)    |
| side-panel-activity-narrow |   244/244 · 242/242 | 93/100 · 93/100 |      15 |      202 |      0 |      217 | Activity card widths, elapsed labels and narrow scrim compositing (panel/panel.go:232)    |
| side-panel-pr              | 159/161+1 · 157/159 | 98/101 · 98/101 |       0 |      899 |      8 |    2,348 | Embedded PR stage, header controls and iframe edges (panel/panel.go:189)                  |
| side-panel-pr-narrow       | 159/161+1 · 156/158 |   96/96 · 96/96 |       1 |      422 |      0 |    1,845 | Embedded PR stage, header controls and iframe edges (panel/panel.go:189)                  |
| side-panel-swarms          |   333/337 · 246/250 | 83/100 · 83/100 |       1 |      759 |      0 |      760 | Swarm rows, icons, membership labels and transcript behind the panel (panel/swarms.go:11) |

## Pull request viewer

| State           |               Boxes |              Runs | Text px | Other px | CEF px | Prior px | Main difference and owner                                           |
| --------------- | ------------------: | ----------------: | ------: | -------: | -----: | -------: | ------------------------------------------------------------------- |
| pr-summary      | 211/212+2 · 207/208 |     74/82 · 76/82 |       0 |      397 |      0 |    1,235 | Badge and summary control edges (pr/page.go:635)                    |
| pr-summary-dark | 211/212+2 · 207/208 |     74/82 · 76/82 |       0 |      535 |      0 |    1,583 | Badge and summary control edges (pr/page.go:635)                    |
| pr-timeline     | 272/273+2 · 268/269 | 110/118 · 112/118 |     340 |      246 |      0 |    1,075 | Timeline event groups, avatar and text positions (pr/page.go:925)   |
| pr-actions-menu | 257/261+2 · 251/255 |     84/95 · 86/95 |       0 |      634 |      0 |    1,331 | Action menu hover, shadow and header control edges (pr/page.go:501) |
| pr-code         | 285/288+5 · 255/256 |   93/101 · 95/101 |      87 |      107 |      0 |      407 | Toolbar, file header and collapsed file geometry (pr/diff.go:41)    |
| pr-code-diff    | 285/288+5 · 255/256 |   93/101 · 95/101 |     208 |      354 |      0 |    1,571 | Diff cells, gutters and thread controls (pr/diff.go:41)             |
| pr-code-split   | 285/288+5 · 255/256 |   93/101 · 95/101 |     334 |      348 |      0 |    1,517 | Diff cells, gutters and thread controls (pr/diff.go:41)             |

## Projects

| State              |           Boxes |      Runs | Text px | Other px | CEF px | Prior px | Main difference and owner                                                                             |
| ------------------ | --------------: | --------: | ------: | -------: | -----: | -------: | ----------------------------------------------------------------------------------------------------- |
| projects-dashboard | 49/49+2 · 47/47 | 7/7 · 7/7 |       0 |       15 |      0 |       15 | Dashboard edges. All expected boxes and runs match with two extra children (projects/projects.go:194) |

## Reproduce

Build the reference assets and Skia first as described in STATUS.md. Run from the repository root on Apple Silicon.

    export GOMAXPROCS=3 UI_GEOMETRY=1 GO_TAGS=skia,native,cef
    nice go/internal/page/cef/build.sh ui-chat ./cmd/ui-chat
    cd go
    runner=internal/page/cef/out/ui-chat.app/Contents/MacOS/ui-chat
    nice "$runner" -integrated -capture -oracle ../.tmp/integration-oracle
    cd ..
    GO_TAGS=cef nice go/internal/page/cef/build.sh
    nice node spec/golden/capture.mjs --target go/cmd/page-demo/golden-target.sh --out .tmp/cef-actual
    nice node spec/golden/capture.mjs --compare .tmp/cef-actual

The capture reuses the pinned spec/golden/capture.mjs and the core DOM dump. Omit -capture to reuse PNG/JSON pairs. Set UI_OUTPUT to an existing directory to save native frames. The runner replays expanded fixtures, recorded mock messages (bridge.json), manifest actions and scroll positions. Some actions use model intents or node handlers directly. In the runner output column seven counts differing pixels with an RGB channel delta above three. The comparison includes shadows, floating buttons and canvas pixels.
