# Integrated Graphite edge measurements

Compared c2c1116 and 4a3e483 on Apple Silicon against the same 70 headless
Chromium 158.0.8127.18 captures. Use the integrated ui-chat procedure in
[PARITY.md](../../page/native/PARITY.md), capture once on the baseline, then
reuse its oracle directory without `-capture`. Run
`go/internal/skia/build-skia.sh` in each worktree before building.
The new link is `.tmp/skia158`. The original two Chromium 160 core goldens
and budgets are unchanged and still pass at 7 and 11 pixels.

The paired runs went from 11 exact, 40 near and 19 far to 13 exact, 37 near
and 20 far. 38 frames improved, 30 had equal totals, and two got worse.
The original integration report had 39 near and 20 far. The paired baseline
was freshly captured, so use the counts below for this comparison.
Text and other are the integrated harness classifications. Their sum counts
every unequal RGB pixel, including single-channel differences of one.
The classification can change without the total changing, as in pr-timeline.

## Causes and limits

- Matching Chromium's Skia and Dawn pins and enabling its legacy rounded
  clip shader reduced queue from 306 to 122 before the scrollbar change.
  The isolated dashed border became exact. The shader switch is gone in
  the 160 Skia tree. The revision and flag were changed together, so the
  sweep does not isolate the flag's contribution.
- A single rounded fill at 40% opacity can absorb the layer opacity.
  Rendering it through an intermediate 8-bit surface quantized its edge
  twice. A five-row stress probe dropped from 170 to 9 unequal pixels
  in the opacity regions. Multiple draws and unit-opacity layers retain
  their original compositing order.
- Many errors at the right edge were thumb endpoints. For example at
  x=1590 in tool-bash Chromium covers rows 375 through 862. The old
  renderer covered 375 through 863. Rounding the proportional length,
  truncating the position, then drawing on transparent reproduced the
  endpoint intensities 209, 208 and the reversed pair at the bottom.
  Isolating the entire scroller changed thousands of text pixels.
- The two jump-to-latest totals include a changing HTML iframe at
  (47,971) sized 1486 by 128 device pixels. A second run of the same
  binary gave 831 light and 541 dark. Outside the iframe the paired
  light counts were 136 to 97 and dark 244 to 287. In dark mode 82
  pixels at x=1595 differed in blue by one (66 vs 67) after the change,
  replacing 42 endpoint errors. Restricting the layer to the thumb's
  bounds worsened permission-dark to 269, so that experiment was dropped.
  Conversation also repeated at 7,378 instead of 2,878. Its region
  outside the iframe fell from 116 to 68. The table keeps the first
  complete sweep, including these fluctuations.

## Minimal reproduction

[TestEdgeCoverage](edgeprobe_test.go) records the CSS coordinates, arrow
paths, and individual grayscale samples. Use a white 800 by 600 CSS pixel
page, zero margin, overflow hidden and scale 2. The overlay uses
`will-change: transform`, overflow hidden and z-index 2. On white,
a black sample of 212 corresponds to 43/255 coverage. The arrow's
2-unit round stroke in a 24-unit viewBox scales to 7/3 device pixels.
Both rows 318 and 319 read 255, 212, 0, 0, 212, 255 across the stem.
The rounded box starts at y=300.5 snapped to 301. Its corner on row 304
reads 255, 255, 255, 186, 9, 0. These isolated shapes, the opacity
box and the queue border matched throughout their bounds.

The ordinary shadow still differs by one at 4,397 pixels on rows 859–874
of that synthetic page, including gray 254 vs 253 at (801,862). The short
promoted shadow differs by one at 1,201 pixels from row 1036 down.
These are synthetic counts. None of the actual menu totals changed.
The isolated stroke straddles the tile seam without a discontinuity.
In a denser probe, draw batching still matters. Repeat nine columns at
x=12.5 + 88i and five rows at y=24, 150.25, 276.5, 309.75, 474.25.
Use 52.75 by 22.25 boxes with radii 6.25+i, a 26.25 square circle in
column 1, arrow sizes 13/14/15/16/18 by row in column 2, the same arrow
in the original box in column 6, 1px black borders over #eee in columns
3 and 5, and opacity .4 in column 7. Move the dash to y=435.75.
Removing the arrows in Chromium alone changed 53 fill pixels. Forcing
one sample in Graphite worsened the original 26 arrow errors to 936.
Keeping 4x MSAA and folding the single fills left three arrow errors,
including 101 vs 115 at (1135,318). The remaining variation between
analytic rounded edges and adjacent MSAA draws is unresolved. No
widget-specific offsets, pixel corrections or tolerance changes were used.

## Full sweep

| State                         | Before text | Before other | After text | After other | Total change |
| ----------------------------- | ----------: | -----------: | ---------: | ----------: | -----------: |
| welcome-light                 |           0 |            0 |          0 |           0 |            0 |
| welcome-dark                  |           0 |            0 |          0 |           0 |            0 |
| connecting                    |           0 |            0 |          0 |           0 |            0 |
| auth                          |           0 |          102 |          0 |         102 |            0 |
| failed                        |           0 |            0 |          0 |           0 |            0 |
| update-toast                  |           0 |            4 |          0 |           0 |           -4 |
| conversation                  |           0 |         7426 |          0 |        2878 |        -4548 |
| conversation-dark             |           0 |         4332 |          0 |        4284 |          -48 |
| conversation-unfolded         |           0 |          120 |          0 |          81 |          -39 |
| conversation-jump-latest      |           0 |          391 |          0 |         831 |          440 |
| conversation-jump-latest-dark |           0 |          499 |          0 |        1021 |          522 |
| conversation-copied-toast     |           0 |         7893 |          0 |        7845 |          -48 |
| permission                    |           0 |          134 |          0 |          90 |          -44 |
| permission-dark               |           0 |           89 |          0 |          45 |          -44 |
| plan-popover                  |         202 |          258 |        202 |         215 |          -43 |
| streaming                     |           0 |           80 |          0 |          44 |          -36 |
| slash-menu                    |           0 |           35 |          0 |          35 |            0 |
| slash-menu-filtered           |           0 |           30 |          0 |          30 |            0 |
| model-menu                    |           0 |           62 |          0 |          62 |            0 |
| resume-menu                   |           0 |            2 |          0 |           2 |            0 |
| agent-menu-loading            |           0 |           46 |          0 |          46 |            0 |
| agent-menu                    |           0 |           58 |          0 |          58 |            0 |
| agent-menu-filtered           |           0 |          179 |          0 |         179 |            0 |
| chip-model                    |           0 |           11 |          0 |          11 |            0 |
| chip-effort                   |           0 |           12 |          0 |           0 |          -12 |
| chip-mode                     |           0 |           11 |          0 |          11 |            0 |
| chip-settings                 |           0 |            0 |          0 |           0 |            0 |
| chip-context                  |           0 |            1 |          0 |           1 |            0 |
| other-agent                   |           0 |            0 |          0 |           0 |            0 |
| queue                         |           0 |          306 |          0 |          80 |         -226 |
| suggestion                    |           0 |            0 |          0 |           0 |            0 |
| attachment                    |           0 |           15 |          0 |          15 |            0 |
| tools-folded                  |           0 |            0 |          0 |           0 |            0 |
| tools-unfolded-top            |           1 |           99 |          1 |          61 |          -38 |
| tools-unfolded-bottom         |           0 |          177 |          0 |         152 |          -25 |
| tool-bash                     |           1 |          137 |          1 |          85 |          -52 |
| tool-diff                     |           0 |           92 |          0 |          41 |          -51 |
| tool-agent                    |           0 |          113 |          0 |          84 |          -29 |
| tool-mcp                      |           0 |          129 |          0 |          89 |          -40 |
| tool-write-preview            |           0 |           18 |          0 |          18 |            0 |
| markdown-top                  |           0 |          196 |          0 |         175 |          -21 |
| markdown-table-math           |           0 |           90 |          0 |          41 |          -49 |
| markdown-blocks               |           0 |          127 |          0 |         109 |          -18 |
| markdown-html-source          |           0 |          294 |          0 |         232 |          -62 |
| streaming-html                |           0 |          452 |          0 |         410 |          -42 |
| notices                       |           0 |           96 |          0 |          74 |          -22 |
| notices-top                   |           0 |           84 |          0 |          57 |          -27 |
| question-form                 |           0 |            0 |          0 |           0 |            0 |
| question-preview              |           0 |          113 |          0 |          51 |          -62 |
| question-link                 |           0 |            0 |          0 |           0 |            0 |
| plan-approval                 |           0 |            0 |          0 |           0 |            0 |
| celebration-enter             |           0 |          287 |          0 |         287 |            0 |
| celebration-roar              |           1 |          778 |          1 |         778 |            0 |
| subagents-timeline            |           1 |         1631 |          1 |        1598 |          -33 |
| subagents-updates             |           0 |          547 |          0 |         521 |          -26 |
| side-panel-toggle             |           1 |         1631 |          1 |        1598 |          -33 |
| side-panel-activity           |        1238 |         2748 |       1237 |        2707 |          -42 |
| side-panel-activity-dark      |        1387 |         2821 |       1386 |        2587 |         -235 |
| side-panel-pr                 |         234 |         2269 |        234 |        2209 |          -60 |
| pr-summary                    |         234 |         1036 |        234 |        1001 |          -35 |
| pr-summary-dark               |         475 |         1147 |        475 |        1108 |          -39 |
| pr-timeline                   |        2122 |         1769 |       2254 |        1637 |            0 |
| pr-code                       |        1190 |         2579 |       1190 |        2579 |            0 |
| pr-actions-menu               |         234 |         1132 |        234 |        1097 |          -35 |
| pr-code-diff                  |        2502 |         1270 |       2502 |        1270 |            0 |
| pr-code-split                 |        1648 |         1591 |       1648 |        1591 |            0 |
| side-panel-activity-narrow    |         339 |         2133 |        339 |        2095 |          -38 |
| side-panel-pr-narrow          |         237 |         1741 |        236 |        1715 |          -27 |
| side-panel-swarms             |         529 |         2763 |        529 |        2723 |          -40 |
| projects-dashboard            |         679 |          695 |        679 |         495 |         -200 |
