# Full native golden sweep

**Production** — 8 exact frames, 18 near and 42 far. 14 states match every checked box and fragment.

**With headless scrollbar settings** — 8 exact frames, 22 near and 38 far. 14 states match every checked box and fragment.

Near means 1–1,000 different RGB pixels, far means more than 1,000. This reporting threshold is a choice for this survey. Only zero is pixel parity. Full-frame comparisons use the same Chromium and native viewport at 2×. The two narrow captures use their own manifest widths.

## Why production has a scrollbar

The same overflowing static chat was rendered offscreen using the normal CEF host (page-demo shot) and the installed Pixel Electron runtime with Pixel’s macOS shared-texture settings. Both showed the vertical thumb at rest and while scrolling. In Electron the scroll position changed from 250 to 78 CSS px, and offsetWidth/clientWidth stayed 800/790. The styling at src/ui/styles.css:69–79 requests a 10 px track and a rounded thumb inset by 2 px. The side-panel tab strip opts out at styles.css:1715. The normal CEF defaults and Pixel bootstrap have no hide switch. The CEF golden command explicitly sets hide-scrollbars at go/cmd/page-demo/golden.go:113 to match headless Chromium.

Production reserves a vertical gutter on overflow at go/internal/ui/layout/layout.go:20 and paints the thumb at go/internal/ui/paint/paint.go:314. The second run disables both. The difference between the runs includes reflow, compositing, animation phase and asynchronous media sizing. It cannot be interpreted as an exact count of scrollbar ink.

## Reading the tables

The first four measurement columns use production settings. Boxes and runs are exact/expected. A + suffix counts extra native children at compared nodes. Each box or run cell shows the strict comparison first. After the middle dot comes a separate count that tolerates changes in wrappers. For boxes this follows ui-viewers, counting nonempty tag and rectangle matches once each. For text it matches the entire text node, fragment index and rectangle. Only the strict comparison contributes to the summary. The last three columns before the diagnosis repeat the comparison with scrollbars suppressed. Both use the same full-screen oracle without replacing widgets with DOM-sized placeholders. The checker in go/cmd/ui-chat/compare.go walks the body in order, checks tag, class and exact rectangles, and counts identical text fragments at identical positions. A differing wrapper or child order can invalidate its whole subtree, especially in the PR viewer. SVG and embedded frame interiors are checked through pixels. A second tiled Graphite draw without glyphs identifies text differences inside native text boxes within one pixel of ink. Displaced reference glyphs outside that mask count as other pixels.

The right column identifies the leading visible discrepancy or the first component to inspect. Locations are relative to go/internal/ui/widgets. Attribution is diagnostic, not a claim that all differences originate on that line. Animation, CEF sizing and clock phase vary between runs. A zero-pixel row can still have different invisible markup.

## Shell and startup

| State         |         Boxes |          Runs | Text px | Other px |  Hidden boxes |   Hidden runs | Hidden text / other px | Main difference and owner                                              |
| ------------- | ------------: | ------------: | ------: | -------: | ------------: | ------------: | ---------------------: | ---------------------------------------------------------------------- |
| welcome-light | 44/44 · 43/43 | 21/21 · 21/21 |       0 |        0 | 44/44 · 43/43 | 21/21 · 21/21 |                  0 / 0 | Exact pixels (shell/shell.go:104)                                      |
| welcome-dark  | 44/44 · 43/43 | 21/21 · 21/21 |       0 |        6 | 44/44 · 43/43 | 21/21 · 21/21 |                  0 / 6 | Welcome art and keycap edge rounding (shell/shell.go:104)              |
| connecting    | 34/34 · 32/32 | 16/16 · 16/16 |       0 |        0 | 34/34 · 32/32 | 16/16 · 16/16 |                  0 / 0 | Exact pixels (shell/shell.go:104)                                      |
| auth          | 49/49 · 47/47 | 24/24 · 24/24 |       0 |      178 | 49/49 · 47/47 | 24/24 · 24/24 |                0 / 178 | Sign-in icons and button outlines (shell/shell.go:122)                 |
| failed        | 42/42 · 41/41 | 22/22 · 22/22 |       0 |        0 | 42/42 · 41/41 | 22/22 · 22/22 |                  0 / 0 | Exact pixels (shell/shell.go:218)                                      |
| update-toast  | 50/51 · 50/50 | 22/25 · 22/25 |       0 |        4 | 50/51 · 50/50 | 22/25 · 22/25 |                  0 / 4 | Toast wrapper, label segmentation and icon edges (tools/notices.go:54) |

## Timeline and Markdown

| State                         |           Boxes |            Runs | Text px | Other px |      Hidden boxes |     Hidden runs | Hidden text / other px | Main difference and owner                                                                                                          |
| ----------------------------- | --------------: | --------------: | ------: | -------: | ----------------: | --------------: | ---------------------: | ---------------------------------------------------------------------------------------------------------------------------------- |
| conversation                  | 66/278 · 66/236 | 52/118 · 52/118 |   1,830 |   27,208 |   93/278 · 92/236 | 55/118 · 55/118 |             85 / 1,407 | Much smaller with the gutter hidden. Live canvas phase and iframe height move the bottom-anchored reply (htmlblock/preview.go:170) |
| conversation-dark             | 45/278 · 45/236 | 35/118 · 35/118 |  13,020 |  230,771 |   54/278 · 53/236 | 35/118 · 35/118 |       13,020 / 215,909 | Live canvas phase and iframe height move the bottom-anchored reply (htmlblock/preview.go:170)                                      |
| conversation-copied-toast     | 46/279 · 46/237 | 36/119 · 36/119 |  11,923 |  232,328 |   55/279 · 54/237 | 36/119 · 36/119 |       11,923 / 218,432 | Live canvas phase and iframe height move the bottom-anchored reply (htmlblock/preview.go:170)                                      |
| conversation-unfolded         | 75/311 · 85/268 | 63/136 · 68/136 |  11,976 |   15,054 | 109/311 · 124/268 | 66/136 · 73/136 |          1,434 / 1,453 | Much smaller with the gutter hidden. Expanded turn controls and row widths (timeline/timeline.go:65)                               |
| conversation-jump-latest      | 75/311 · 85/268 | 63/136 · 68/136 |   4,286 |   21,702 |   81/311 · 97/268 | 37/136 · 44/136 |          1,799 / 4,463 | Much smaller with the gutter hidden. Scroll offset and unfolded row alignment under the Latest chip (shell/shell.go:291)           |
| conversation-jump-latest-dark | 75/311 · 85/268 | 63/136 · 68/136 |   4,295 |   21,194 |   81/311 · 97/268 | 37/136 · 44/136 |          1,824 / 3,994 | Much smaller with the gutter hidden. Scroll offset and unfolded row alignment under the Latest chip (shell/shell.go:291)           |
| streaming                     | 30/287 · 30/244 |   6/107 · 6/107 |  41,136 |  238,425 |   30/287 · 30/244 |   6/107 · 6/107 |       41,136 / 231,427 | Partial answer, live preview sizing and follow position (shell/shell.go:291)                                                       |
| markdown-top                  | 76/396 · 78/335 | 75/188 · 75/188 |  14,145 |   12,490 | 109/396 · 111/335 | 80/188 · 80/188 |            139 / 1,662 | Much smaller with the gutter hidden. List and checkbox edges near the top of the transcript (markdown/view.go:40)                  |
| markdown-table-math           | 76/396 · 78/335 | 75/188 · 75/188 |   1,745 |   24,306 | 109/396 · 111/335 | 80/188 · 80/188 |              0 / 2,106 | Much smaller with the gutter hidden. Table and equation placement relative to the scroll target (math/math.go:46)                  |
| markdown-blocks               | 30/394 · 30/333 |   6/187 · 6/187 |  18,606 |  492,838 |   30/394 · 30/333 |   6/187 · 6/187 |       22,337 / 629,607 | Missing path line in the failure card changes bottom alignment of SVG and HTML (video/video.go:73)                                 |
| markdown-html-source          | 30/413 · 30/352 |   6/216 · 6/216 |  43,427 |  324,430 |   30/413 · 30/352 |   6/216 · 6/216 |       43,689 / 303,784 | Missing path line in the failure card changes bottom alignment of SVG and HTML (video/video.go:73)                                 |
| streaming-html                |   30/51 · 30/50 |     6/20 · 6/20 |  13,047 |  104,862 |     30/51 · 30/50 |     6/20 · 6/20 |        13,015 / 89,409 | Pending preview shifted vertically in the reserved streaming column (code/block.go:89)                                             |

## Composer and menus

| State               |         Boxes |          Runs | Text px | Other px |  Hidden boxes |   Hidden runs | Hidden text / other px | Main difference and owner                                                                                 |
| ------------------- | ------------: | ------------: | ------: | -------: | ------------: | ------------: | ---------------------: | --------------------------------------------------------------------------------------------------------- |
| slash-menu          | 44/75 · 74/74 | 21/41 · 41/41 |       0 |       35 | 44/75 · 74/74 | 21/41 · 41/41 |                 0 / 35 | Menu wrappers, shadow and rounded edges (composer/menu.go:9)                                              |
| slash-menu-filtered | 44/54 · 53/53 | 21/27 · 27/27 |       0 |       30 | 44/54 · 53/53 | 21/27 · 27/27 |                 0 / 30 | Menu wrappers, shadow and rounded edges (composer/menu.go:9)                                              |
| resume-menu         | 48/55 · 54/54 | 23/28 · 28/28 |       0 |        2 | 48/55 · 54/54 | 23/28 · 28/28 |                  0 / 2 | Menu wrappers, shadow and rounded edges (composer/menu.go:9)                                              |
| model-menu          | 44/59 · 58/58 | 21/31 · 31/31 |       0 |       46 | 44/59 · 58/58 | 21/31 · 31/31 |                 0 / 46 | Menu wrappers, shadow and rounded edges (composer/menu.go:9)                                              |
| agent-menu-loading  | 53/53 · 51/51 | 24/24 · 24/24 |       0 |       30 | 53/53 · 51/51 | 24/24 · 24/24 |                 0 / 30 | Menu wrappers, shadow and rounded edges (composer/menu.go:9)                                              |
| agent-menu          | 59/91 · 89/89 | 28/36 · 36/36 |       0 |      298 | 59/91 · 89/89 | 28/36 · 36/36 |                0 / 298 | Agent SVG mask and filter rasterization (composer/images.go:70)                                           |
| agent-menu-filtered | 58/75 · 73/73 | 27/32 · 32/32 |       0 |      179 | 58/75 · 73/73 | 27/32 · 32/32 |                0 / 179 | Agent SVG mask and filter rasterization (composer/images.go:70)                                           |
| chip-model          | 69/69 · 65/65 | 32/32 · 32/32 |       0 |       11 | 69/69 · 65/65 | 32/32 · 32/32 |                 0 / 11 | Popover edge and shadow rounding (composer/chips.go:83)                                                   |
| chip-mode           | 69/69 · 65/65 | 32/32 · 32/32 |       0 |       11 | 69/69 · 65/65 | 32/32 · 32/32 |                 0 / 11 | Popover edge and shadow rounding (composer/chips.go:83)                                                   |
| chip-settings       | 52/52 · 51/51 | 26/26 · 26/26 |       0 |        0 | 52/52 · 51/51 | 26/26 · 26/26 |                  0 / 0 | Exact pixels (composer/chips.go:83)                                                                       |
| chip-context        | 56/56 · 55/55 | 31/31 · 31/31 |       0 |        1 | 56/56 · 55/55 | 31/31 · 31/31 |                  0 / 1 | Context ring and panel edges (composer/chips.go:108)                                                      |
| chip-effort         | 60/60 · 59/59 | 25/25 · 25/25 |       0 |      822 | 60/60 · 59/59 | 25/25 · 25/25 |                0 / 822 | Slider focus, thumb and color stops (composer/chips.go:144)                                               |
| other-agent         | 40/40 · 39/39 | 20/20 · 20/20 |       0 |        0 | 40/40 · 39/39 | 20/20 · 20/20 |                  0 / 0 | Exact pixels (composer/images.go:70)                                                                      |
| attachment          | 49/49 · 48/48 | 21/21 · 21/21 |       0 |       15 | 49/49 · 48/48 | 21/21 · 21/21 |                 0 / 15 | Thumbnail and remove control edges (composer/images.go:155)                                               |
| queue               | 45/61 · 45/59 | 10/17 · 10/17 |  11,784 |   44,763 | 45/61 · 45/59 | 10/17 · 10/17 |        11,681 / 34,254 | Reserved column shifts the user bubble and working row while the queue stays aligned (shell/shell.go:190) |
| suggestion          | 38/38 · 37/37 | 12/12 · 12/12 |       0 |        0 | 38/38 · 37/37 | 12/12 · 12/12 |                  0 / 0 | Exact pixels (composer/editor.go:428)                                                                     |

## Tools and notices

| State                 |            Boxes |          Runs | Text px | Other px |     Hidden boxes |   Hidden runs | Hidden text / other px | Main difference and owner                                                                                                     |
| --------------------- | ---------------: | ------------: | ------: | -------: | ---------------: | ------------: | ---------------------: | ----------------------------------------------------------------------------------------------------------------------------- |
| tools-folded          |    45/57 · 54/56 | 16/28 · 21/28 |      85 |        0 |    45/57 · 54/56 | 16/28 · 21/28 |                 85 / 0 | Fold duration and text segmentation (timeline/timeline.go:126)                                                                |
| tools-unfolded-top    | 47/203 · 118/193 | 22/73 · 51/73 |  13,216 |   17,119 | 81/203 · 190/193 | 25/73 · 66/73 |          1,796 / 1,297 | Much smaller with the gutter hidden. Expanded tool spacing, scroll extent and earlier-call control (timeline/timeline.go:125) |
| tools-unfolded-bottom | 45/201 · 116/191 | 21/72 · 50/72 |   3,779 |    9,987 | 79/201 · 188/191 | 24/72 · 65/72 |               85 / 150 | Much smaller with the gutter hidden. Expanded tool spacing, scroll extent and earlier-call control (timeline/timeline.go:125) |
| tool-bash             | 50/223 · 126/213 | 25/90 · 61/90 |   2,569 |   21,454 | 90/223 · 210/213 | 28/90 · 76/90 |              1 / 1,612 | Much smaller with the gutter hidden. Tool header, nested content and scroll target alignment (tools/cards.go:101)             |
| tool-agent            | 45/218 · 124/207 | 21/77 · 54/77 |   4,284 |    9,699 | 79/218 · 204/207 | 24/77 · 70/77 |                85 / 78 | Much smaller with the gutter hidden. Tool header, nested content and scroll target alignment (tools/cards.go:101)             |
| tool-mcp              | 45/205 · 116/195 | 21/80 · 51/80 |   5,500 |   15,229 | 79/205 · 192/195 | 24/80 · 66/80 |          3,250 / 1,302 | Much smaller with the gutter hidden. Tool header, nested content and scroll target alignment (tools/cards.go:101)             |
| tool-diff             |  38/109 · 75/108 | 16/58 · 43/58 |  10,379 |   26,656 | 49/109 · 106/108 | 17/58 · 51/58 |                85 / 60 | Much smaller with the gutter hidden. Diff card allocation and line backgrounds (tools/cards.go:67)                            |
| tool-write-preview    |    45/59 · 56/58 | 16/28 · 21/28 |      85 |      312 |    45/59 · 56/58 | 16/28 · 21/28 |               85 / 312 | Preview surface and surrounding tool header (htmlblock/preview.go:235)                                                        |
| notices               |  30/78+1 · 30/77 |   6/28 · 6/28 |  27,046 |   28,175 |  30/78+1 · 30/77 |   6/28 · 6/28 |        22,472 / 11,236 | Notice markup and height propagate through the thought and compaction rows (tools/notices.go:10)                              |
| notices-top           |  32/87+1 · 32/86 |   7/33 · 7/33 |  42,314 |  201,777 |  32/87+1 · 32/86 |   7/33 · 7/33 |       42,358 / 192,380 | Notice markup and height propagate through the thought and compaction rows (tools/notices.go:10)                              |

## Prompts and animation

| State             |         Boxes |          Runs | Text px | Other px |  Hidden boxes |   Hidden runs | Hidden text / other px | Main difference and owner                                                                                         |
| ----------------- | ------------: | ------------: | ------: | -------: | ------------: | ------------: | ---------------------: | ----------------------------------------------------------------------------------------------------------------- |
| permission        | 36/90 · 36/87 | 10/39 · 10/39 |  44,542 |  333,998 | 36/90 · 36/87 | 10/39 · 10/39 |       44,533 / 324,103 | Reserved streaming column and follow offset shift the whole turn (shell/shell.go:291)                             |
| permission-dark   | 36/90 · 36/87 | 10/39 · 10/39 |  44,487 |  333,916 | 36/90 · 36/87 | 10/39 · 10/39 |       44,478 / 324,021 | Reserved streaming column and follow offset shift the whole turn (shell/shell.go:291)                             |
| plan-popover      | 56/85 · 66/83 | 29/35 · 33/35 |  13,794 |   27,739 | 68/85 · 83/83 | 30/35 · 35/35 |         3,223 / 13,297 | Much smaller with the gutter hidden. Plan overlay and timing of the permission close (prompts/prompts.go:268)     |
| plan-approval     | 56/65 · 63/63 | 18/23 · 20/23 |       0 |      189 | 56/65 · 63/63 | 18/23 · 20/23 |                0 / 189 | Approval list markers, option icons and wrapper order (prompts/prompts.go:113)                                    |
| question-form     | 57/60 · 59/59 | 15/15 · 15/15 |       0 |        0 | 57/60 · 59/59 | 15/15 · 15/15 |                  0 / 0 | Exact pixels, differing structure (prompts/prompts.go:214)                                                        |
| question-link     | 42/43 · 42/42 | 10/10 · 10/10 |       0 |        0 | 42/43 · 42/42 | 10/10 · 10/10 |                  0 / 0 | Exact pixels, differing structure (prompts/prompts.go:214)                                                        |
| question-preview  | 40/70 · 43/69 | 19/20 · 19/20 |       0 |   41,848 | 67/70 · 69/69 | 20/20 · 20/20 |                0 / 127 | Much smaller with the gutter hidden. Choice and preview wrappers, selected control paint (prompts/prompts.go:214) |
| celebration-enter | 37/39 · 36/38 |     6/8 · 6/8 |   2,525 |   46,168 | 37/39 · 36/38 |     6/8 · 6/8 |         2,525 / 46,578 | Dinosaur pose, confetti seed and simulation timing (celebration/view.go:51)                                       |
| celebration-roar  | 37/39 · 36/38 |     6/8 · 6/8 |     297 |   54,638 | 37/39 · 36/38 |     6/8 · 6/8 |           153 / 56,043 | Dinosaur pose, confetti seed and simulation timing (celebration/view.go:51)                                       |

## Activity and subagents

| State                      |              Boxes |            Runs | Text px | Other px |        Hidden boxes |     Hidden runs | Hidden text / other px | Main difference and owner                                                                                                   |
| -------------------------- | -----------------: | --------------: | ------: | -------: | ------------------: | --------------: | ---------------------: | --------------------------------------------------------------------------------------------------------------------------- |
| subagents-timeline         |  73/148+8 · 83/142 |   41/63 · 43/63 |  22,877 |   29,700 | 121/148+8 · 140/142 |   55/63 · 58/63 |             43 / 5,099 | Much smaller with the gutter hidden. Agent row wrappers, status icons and event labels (subagents/rows.go:100)              |
| subagents-updates          |  34/146+8 · 35/140 |     7/62 · 7/62 |  52,144 |  124,742 | 119/146+8 · 138/140 |   54/62 · 57/62 |            213 / 9,224 | Much smaller with the gutter hidden. Agent row wrappers, status icons and event labels (subagents/rows.go:100)              |
| side-panel-toggle          |  73/148+8 · 83/142 |   41/63 · 43/63 |  22,877 |   29,700 | 121/148+8 · 140/142 |   55/63 · 58/63 |             43 / 5,099 | Much smaller with the gutter hidden. Agent row wrappers, status icons and event labels (subagents/rows.go:100)              |
| side-panel-activity        | 69/244+7 · 180/242 | 43/102 · 73/102 |  24,280 |   34,502 | 122/244+7 · 240/242 | 55/102 · 86/102 |          1,319 / 5,634 | Much smaller with the gutter hidden. Activity card widths, elapsed labels and narrow scrim compositing (panel/panel.go:218) |
| side-panel-activity-dark   | 69/244+7 · 180/242 | 43/102 · 73/102 |  24,373 |   33,646 | 122/244+7 · 240/242 | 55/102 · 86/102 |          1,453 / 4,778 | Much smaller with the gutter hidden. Activity card widths, elapsed labels and narrow scrim compositing (panel/panel.go:218) |
| side-panel-activity-narrow | 69/244+7 · 180/242 | 45/100 · 75/100 |  16,079 |   70,126 | 122/244+7 · 240/242 | 55/100 · 86/100 |         7,566 / 62,956 | Activity card widths, elapsed labels and narrow scrim compositing (panel/panel.go:218)                                      |
| side-panel-pr              |    76/414 · 95/352 | 77/196 · 78/196 |  38,231 |   34,784 |   109/414 · 128/352 | 84/196 · 85/196 |        24,092 / 23,090 | Embedded PR stage, header allocation and transcript reflow (panel/panel.go:175)                                             |
| side-panel-pr-narrow       |    76/414 · 94/351 | 77/191 · 78/191 |  10,817 |    9,071 |   106/414 · 124/351 | 75/191 · 76/191 |         10,817 / 9,071 | Embedded PR stage, header allocation and transcript reflow (panel/panel.go:175)                                             |

## Pull request viewer

| State           |           Boxes |           Runs | Text px | Other px |    Hidden boxes |    Hidden runs | Hidden text / other px | Main difference and owner                                                      |
| --------------- | --------------: | -------------: | ------: | -------: | --------------: | -------------: | ---------------------: | ------------------------------------------------------------------------------ |
| pr-summary      | 2/212 · 191/208 |   0/82 · 60/82 |  10,795 |    9,799 | 2/212 · 191/208 |   0/82 · 60/82 |         10,795 / 9,799 | Summary layout, badges and control styling (pr/page.go:435)                    |
| pr-summary-dark | 2/212 · 191/208 |   0/82 · 60/82 |  15,808 |   22,841 | 2/212 · 191/208 |   0/82 · 60/82 |        15,808 / 22,841 | Summary layout, badges and control styling (pr/page.go:435)                    |
| pr-timeline     | 2/273 · 234/269 | 0/118 · 66/118 |  14,200 |   13,422 | 2/273 · 234/269 | 0/118 · 66/118 |        14,200 / 13,422 | Timeline event groups, avatar and text positions (pr/page.go:625)              |
| pr-actions-menu | 2/261 · 222/255 |   0/95 · 66/95 |  25,278 |   26,867 | 2/261 · 222/255 |   0/95 · 66/95 |        25,278 / 26,867 | Menu positioning, overlay shadow and action rows (pr/page.go:319)              |
| pr-code         | 2/288 · 221/256 | 0/101 · 59/101 |  11,551 |   15,208 | 2/288 · 221/256 | 0/101 · 59/101 |        11,551 / 15,208 | Toolbar, file header and collapsed file geometry (pr/diff.go:39)               |
| pr-code-diff    | 2/288 · 221/256 | 0/101 · 59/101 |  37,977 |   26,078 | 2/288 · 221/256 | 0/101 · 59/101 |        37,977 / 26,078 | Pierre line sizing, gutters, review controls and split columns (pr/diff.go:39) |
| pr-code-split   | 2/288 · 221/256 | 0/101 · 59/101 |  43,825 |   51,562 | 2/288 · 221/256 | 0/101 · 59/101 |        43,825 / 51,562 | Pierre line sizing, gutters, review controls and split columns (pr/diff.go:39) |

## Separate viewer check

The dashboard is outside the 68-state manifest. The ui-viewers Projects fixture matched 47/47 nonempty element boxes but differed by 7,205 text and 2,752 other pixels (projects/projects.go:182). The PR summary matched 192/208 boxes and the timeline matched 235/269 in that same harness. These figures use the second geometry metric above. Run from go with `nice go run -tags skia,native ./cmd/ui-viewers -compare cmd/ui-viewers/testdata/oracle`.

## Reproduce

Build the reference assets and Skia first as described in STATUS.md. Run from the repository root on Apple Silicon.

    export GOMAXPROCS=3 UI_GEOMETRY=1 GO_TAGS=skia,native,cef
    nice go/internal/page/cef/build.sh ui-chat ./cmd/ui-chat
    cd go
    runner=internal/page/cef/out/ui-chat.app/Contents/MacOS/ui-chat
    nice "$runner" -integrated -capture -oracle ../.tmp/integration-oracle
    UI_HIDE_SCROLLBARS=1 nice "$runner" -integrated -oracle ../.tmp/integration-oracle

The capture reuses the pinned spec/golden/capture.mjs and the core DOM dump. Omit -capture to reuse PNG/JSON pairs. Set UI_OUTPUT to an existing directory to save native frames. The runner replays expanded fixtures, recorded mock messages (bridge.json), manifest actions and scroll positions. Some actions use model intents or node handlers directly. Animated blocks use a bounded settling interval. In the runner output column seven counts differing pixels with an RGB channel delta above three. Neither run excludes shadows, floating buttons or moving canvas pixels.
