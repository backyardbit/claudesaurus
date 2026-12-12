# Native composer

Construct one `composer.New(chat, bridge.Schedule)` on the UI loop. Set `Slots.Composer = w.Slot`, append `w.Capture` to `Slots.Capture`, and call `w.Close()` on disposal. Standalone hosts can add `w.Tree()` under `.dock` and call `w.Capture(e)` from the document capture handler. The capture handler delegates window shortcuts to `Chat.WindowKey`. Avoid dispatching those a second time. The field requests initial focus. Use `w.Focus()` to request focus on the next tree and `w.SetDisabled(bool)` for an explicitly unavailable input. The React composer keeps typing enabled while connecting, with the send control disabled.

The widget receives bracketed text paste through the editor hook. A delivered Command-V reads PNG, TIFF or text from the local macOS pasteboard. Hosts with their own clipboard can call `w.PasteImages([]protocol.PromptImage)`. For preedit events, call `w.Compose(text, false)` and commit with `w.Compose(text, true)`. Pass empty text to cancel. Rex currently delivers committed text without marked ranges.

## Reproduce

After the native core setup and UI build, run these commands from the repository root. The first command installs the capture suite's pinned Playwright in the worktree.

```sh
nice node spec/golden/capture.mjs --only welcome-light --out .tmp/composer --no-build
nice node go/cmd/ui-composer/oracle.mjs
cd go
GOMAXPROCS=2 nice go test -count=1 -v -tags skia,native ./internal/ui/widgets/composer
```

The editor test falls back to the checked-in Chromium trace when fresh captures are unavailable. The layout and pixel test uses the local captures. For a Rex test, build `./cmd/ui-composer` with the same tags and launch the executable at the repo root. The optional file argument logs fixture intents. The demo makes no requests to a live agent.

## Integrated Graphite parity

This comparison uses the full production document from `7cbd354`, Chromium 158.0.8127.18 and the same oracle files before and after the changes. Run `ui-chat -integrated` using the [integration instructions](../../../page/native/PARITY.md#reproduce). The table shows strict box and text-fragment counts, followed by full-frame differing text and other pixel counts. Fresh captures can differ by a few pixels at button edges.

| State               | Boxes before | Boxes after | Runs before | Runs after | Text / other before | Text / other after |
| ------------------- | -----------: | ----------: | ----------: | ---------: | ------------------: | -----------------: |
| slash-menu          |        44/75 |       75/75 |       21/41 |      41/41 |              0 / 35 |             0 / 35 |
| slash-menu-filtered |        44/54 |       54/54 |       21/27 |      27/27 |              0 / 10 |             0 / 10 |
| model-menu          |        44/59 |       59/59 |       21/31 |      31/31 |              0 / 62 |             0 / 62 |
| resume-menu         |        48/55 |       55/55 |       23/28 |      28/28 |               0 / 2 |              0 / 2 |
| agent-menu-loading  |        53/53 |       53/53 |       24/24 |      24/24 |              0 / 46 |             0 / 46 |
| agent-menu          |        59/91 |       91/91 |       28/36 |      36/36 |             0 / 298 |             0 / 58 |
| agent-menu-filtered |        58/75 |       75/75 |       27/32 |      32/32 |             0 / 179 |            0 / 179 |
| chip-model          |        69/69 |       69/69 |       32/32 |      32/32 |              0 / 11 |             0 / 11 |
| chip-effort         |        60/60 |       60/60 |       25/25 |      25/25 |             0 / 822 |             0 / 12 |
| chip-mode           |        69/69 |       69/69 |       32/32 |      32/32 |              0 / 11 |             0 / 11 |
| chip-settings       |        52/52 |       52/52 |       26/26 |      26/26 |               0 / 0 |              0 / 0 |
| chip-context        |        56/56 |       56/56 |       31/31 |      31/31 |               0 / 1 |              0 / 1 |
| other-agent         |        40/40 |       40/40 |       20/20 |      20/20 |               0 / 0 |              0 / 0 |
| queue               |        45/61 |       47/61 |       10/17 |      14/17 |       11784 / 44763 |       6612 / 14037 |
| suggestion          |        38/38 |       38/38 |       12/12 |      12/12 |               0 / 0 |              0 / 0 |
| attachment          |        49/49 |       49/49 |       21/21 |      21/21 |               0 / 0 |              0 / 0 |

The queue fixture delivers a tool update before the first paint. The scroll target now survives that update and is applied after the reserved column has its final height. The user row starts at 16 CSS pixels. The production scrollbar still takes 10 CSS pixels of width, moving the right-aligned bubble relative to the default headless capture.

| Queue comparison            | Matched visible boxes | Matched text fragments | Text pixels | Other pixels |
| --------------------------- | --------------------: | ---------------------: | ----------: | -----------: |
| Production against headless |                 52/59 |                  16/17 |        6612 |        14037 |
| Both hide scrollbars        |                 59/59 |                  17/17 |           0 |          264 |
| Both show scrollbars        |                 59/59 |                  17/17 |           0 |          306 |

The last row uses a separate headless reference with Playwright’s `--hide-scrollbars` default argument omitted. The strict queue comparison still skips a tool subtree because the React tool class has a trailing space. The visible-box comparison includes it.

In the full agent grid the nine logo rectangles match. The Antigravity mask now uses the full 24×24 filter surface while retaining its original white path. The filtered picker includes the welcome screen under the shadow. Of its 179 differing pixels, 124 fall on welcome keycaps. The model and mode chip popovers themselves match. The remaining effort differences are one channel level at the thumb edge.

## Earlier standalone Graphite measurements

Chromium 160.0.8195.19, 2× device scale, 600 CSS pixels tall. The native fixture replaces the core parity fixture's composer with the live widget and uses the captured timeline scroll height to reproduce the dock’s compositing context. It replays the captured incoming messages and picker actions. All measured element boxes and text ranges matched. SVG internals and textarea content are checked through pixels. The table gives total element boxes and text nodes checked, then counts of differing pixels. The last column counts differences greater than three levels in any RGB channel across both classes.

The pixel region is the union of the composer wrapper and open menu or popover rectangles. It excludes shadows outside these bounds. The oracle hides unrelated side panels, scrims and celebration overlays without changing layout, and hides the blinking caret. The no-text pass uses the same Graphite tiles as the normal pass. A changed pixel counts as text when it falls inside a text box within one pixel of ink. Counts vary slightly between captures, particularly at the send button edge. The short-menu test verifies the shadow across the layer tile seam.

### Reproducing the differences

- With the textarea focused, Chromium’s LayerTree shows a caret and an overlapping command menu. The chip popover has button focus. Both shadows resolve to black at 16% alpha, 0 horizontal offset, 8px vertical offset, 28px blur, zero spread and a 12px corner radius. At 2×, a 1510×208 device-pixel filtered menu starting at (45,808) casts a shadow with sigma 28. Its layer starts at y=740. The two 320px strips start at 740 and 1058. Using the page’s strip grid changes Graphite’s blur samples. The test compares x=400 from y=1032 through 1095.
- For the queue, changing the React timeline from scrollable to `overflow: clip` changes the dock’s compositing. A separate transparent layer when the timeline scrolls eliminates the text differences. The dashed borders use a clipped stroke between the inner and outer rounded edges.
- Before the integrated fix, the Antigravity logo accounted for 240 pixels in the agent grid. To isolate it, use a 64×64 CSS pixel white page at 2× with the stock 8px body margin. Put `src/ui/agents/antigravity.svg` on an 18.75px square as a centered, contained, nonrepeating background. Compare to `logo.Paint` on a white 128×128 Graphite surface with node bounds (16,16,37.5,37.5). The standalone comparison differs at 241 pixels, maximum channel delta 17. Removing only the SVG group’s mask gives zero differences. Keeping the mask and removing the filter attributes leaves six. Expanding the mask surface to the viewBox removes the standalone differences.

| State                      | Boxes | Text nodes | Text pixels | Other pixels | Delta > 3 |
| -------------------------- | ----: | ---------: | ----------: | -----------: | --------: |
| agent-menu-filtered        |    54 |         15 |           0 |           56 |         3 |
| agent-menu-loading         |    32 |          7 |           0 |           30 |         0 |
| agent-menu                 |    70 |         19 |           0 |          299 |        11 |
| attachment                 |    28 |          4 |           0 |            0 |         0 |
| auth                       |    14 |          0 |           0 |           15 |         0 |
| celebration-enter          |    23 |          4 |           0 |            1 |         0 |
| celebration-roar           |    23 |          4 |           0 |            1 |         0 |
| chip-context               |    35 |         14 |           0 |            1 |         0 |
| chip-effort                |    39 |          8 |           0 |            0 |         0 |
| chip-mode                  |    48 |         15 |           0 |            0 |         0 |
| chip-model                 |    48 |         15 |           0 |            0 |         0 |
| chip-settings              |    31 |          9 |           0 |            1 |         0 |
| connecting                 |    14 |          0 |           0 |            5 |         4 |
| conversation-copied-toast  |    24 |          6 |           0 |           23 |         5 |
| conversation-dark          |    24 |          6 |           0 |           46 |        26 |
| conversation-jump-latest   |    24 |          6 |           0 |           23 |         5 |
| conversation-unfolded      |    24 |          6 |           0 |           23 |         5 |
| conversation               |    24 |          6 |           0 |           33 |         5 |
| failed                     |    24 |          6 |           0 |            1 |         0 |
| markdown-blocks            |    24 |          6 |           0 |           20 |         3 |
| markdown-html-source       |    24 |          6 |           0 |           40 |         7 |
| markdown-table-math        |    24 |          6 |           0 |           20 |         3 |
| markdown-top               |    24 |          6 |           0 |           20 |         3 |
| model-menu                 |    38 |         14 |           0 |           32 |         0 |
| notices-top                |    24 |          6 |           0 |           40 |         7 |
| notices                    |    24 |          6 |           0 |           40 |         7 |
| other-agent                |    20 |          4 |           0 |           15 |         0 |
| permission-dark            |    24 |          6 |           0 |           36 |        21 |
| permission                 |    24 |          6 |           0 |          192 |        25 |
| plan-approval              |    23 |          4 |           0 |            1 |         0 |
| plan-popover               |    24 |          6 |           0 |          192 |        25 |
| question-form              |    23 |          4 |           0 |            1 |         0 |
| question-link              |    23 |          4 |           0 |            1 |         0 |
| question-preview           |    23 |          4 |           0 |           33 |         5 |
| queue                      |    39 |         10 |           0 |           57 |        40 |
| resume-menu                |    34 |         11 |           0 |           22 |        20 |
| side-panel-activity-dark   |    24 |          6 |           0 |           33 |        17 |
| side-panel-activity-narrow |    24 |          6 |           0 |           23 |         1 |
| side-panel-activity        |    24 |          6 |           0 |           30 |         3 |
| side-panel-pr-narrow       |    24 |          6 |           0 |           30 |         3 |
| side-panel-pr              |    24 |          6 |           0 |           40 |         7 |
| side-panel-toggle          |    24 |          6 |           0 |           40 |         7 |
| slash-menu-filtered        |    33 |         10 |           0 |           26 |        16 |
| slash-menu                 |    54 |         24 |           0 |           32 |         0 |
| streaming-html             |    24 |          6 |           0 |           30 |        23 |
| streaming                  |    24 |          6 |           0 |           24 |        15 |
| subagents-timeline         |    24 |          6 |           0 |           40 |         7 |
| subagents-updates          |    24 |          6 |           0 |           40 |         7 |
| suggestion                 |    24 |          6 |           0 |            1 |         0 |
| tool-agent                 |    24 |          6 |           0 |           30 |         3 |
| tool-bash                  |    24 |          6 |           0 |           30 |         3 |
| tool-diff                  |    24 |          6 |           0 |           30 |         3 |
| tool-mcp                   |    24 |          6 |           0 |           30 |         3 |
| tool-write-preview         |    24 |          6 |           0 |            1 |         0 |
| tools-folded               |    24 |          6 |           0 |            1 |         0 |
| tools-unfolded-bottom      |    24 |          6 |           0 |           30 |         3 |
| tools-unfolded-top         |    24 |          6 |           0 |           30 |         3 |
| update-toast               |    23 |          4 |           0 |            8 |         4 |
| welcome-dark               |    23 |          4 |           0 |            7 |         5 |
| welcome-light              |    23 |          4 |           0 |            8 |         4 |
