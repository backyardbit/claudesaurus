# Native composer

Construct one `composer.New(chat, bridge.Schedule)` on the UI loop. Add `w.Tree()` under `.dock`, call `w.Capture(e)` from the document capture handler and call `w.Close()` on disposal. The capture handler delegates window shortcuts to `Chat.WindowKey`. Avoid dispatching those a second time. The field requests initial focus. Use `w.Focus()` to request focus on the next tree and `w.SetDisabled(bool)` for an explicitly unavailable input. The React composer keeps typing enabled while connecting, with the send control disabled.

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

## Graphite parity

Chromium 160.0.8195.19, 2× device scale, 600 CSS pixels tall. The native fixture replaces the core parity fixture's composer with the live widget. It replays the captured incoming messages and picker actions. All measured element boxes and text ranges matched. SVG internals and textarea content are checked through pixels. The table gives total element boxes and text nodes checked, then counts of differing pixels. The last column counts differences greater than three levels in any RGB channel across both classes.

The pixel region is the union of the composer wrapper and open menu or popover rectangles. It excludes shadows outside these bounds. The oracle hides unrelated side panels, scrims and celebration overlays without changing layout, and hides the blinking caret. The no-text pass uses the same Graphite tiles as the normal pass. A changed pixel counts as text when it falls inside a text box within one pixel of ink. Counts are observations, not enforced pixel budgets.

| State                      | Boxes | Text nodes | Text pixels | Other pixels | Delta > 3 |
| -------------------------- | ----: | ---------: | ----------: | -----------: | --------: |
| agent-menu-filtered        |    54 |         15 |         359 |        22300 |       533 |
| agent-menu-loading         |    32 |          7 |         221 |        21404 |         0 |
| agent-menu                 |    70 |         19 |         268 |        23327 |       878 |
| attachment                 |    28 |          4 |           0 |            0 |         0 |
| auth                       |    14 |          0 |           0 |          100 |        66 |
| celebration-enter          |    23 |          4 |           0 |            0 |         0 |
| celebration-roar           |    23 |          4 |           0 |            0 |         0 |
| chip-context               |    35 |         14 |           0 |            1 |         0 |
| chip-effort                |    39 |          8 |           0 |          605 |       568 |
| chip-mode                  |    48 |         15 |           0 |            1 |         0 |
| chip-model                 |    48 |         15 |           0 |            1 |         0 |
| chip-settings              |    31 |          9 |           0 |            0 |         0 |
| connecting                 |    14 |          0 |           0 |          341 |        80 |
| conversation-copied-toast  |    24 |          6 |        1447 |          485 |         8 |
| conversation-dark          |    24 |          6 |        1467 |          375 |         1 |
| conversation-jump-latest   |    24 |          6 |        1447 |          485 |         8 |
| conversation-unfolded      |    24 |          6 |        1447 |          495 |        12 |
| conversation               |    24 |          6 |        1447 |          475 |         8 |
| failed                     |    24 |          6 |           0 |            0 |         0 |
| markdown-blocks            |    24 |          6 |        1245 |          499 |         9 |
| markdown-html-source       |    24 |          6 |        1245 |          499 |         9 |
| markdown-table-math        |    24 |          6 |        1245 |          489 |         5 |
| markdown-top               |    24 |          6 |        1245 |          479 |         5 |
| model-menu                 |    38 |         14 |         308 |        21149 |        20 |
| notices-top                |    24 |          6 |        1245 |          499 |         9 |
| notices                    |    24 |          6 |        1245 |          499 |         9 |
| other-agent                |    20 |          4 |           0 |          356 |        80 |
| permission-dark            |    24 |          6 |        1455 |          400 |        23 |
| permission                 |    24 |          6 |        1428 |          648 |        31 |
| plan-approval              |    23 |          4 |           0 |            0 |         0 |
| plan-popover               |    24 |          6 |        1428 |          648 |        31 |
| question-form              |    23 |          4 |           0 |            0 |         0 |
| question-link              |    23 |          4 |           0 |            0 |         0 |
| question-preview           |    23 |          4 |        1285 |          485 |         8 |
| queue                      |    39 |         10 |        3755 |         2195 |       158 |
| resume-menu                |    34 |         11 |         339 |        21102 |         0 |
| side-panel-activity-dark   |    24 |          6 |        1441 |          379 |         8 |
| side-panel-activity-narrow |    24 |          6 |        1245 |          486 |         2 |
| side-panel-activity        |    24 |          6 |        1245 |          487 |         4 |
| side-panel-pr-narrow       |    24 |          6 |        1245 |          490 |         6 |
| side-panel-pr              |    24 |          6 |         932 |          498 |         9 |
| side-panel-toggle          |    24 |          6 |        1245 |          499 |         9 |
| slash-menu-filtered        |    33 |         10 |         120 |        34747 |        20 |
| slash-menu                 |    54 |         24 |          35 |        21438 |         0 |
| streaming-html             |    24 |          6 |        1245 |          505 |        27 |
| streaming                  |    24 |          6 |        1428 |          493 |        20 |
| subagents-timeline         |    24 |          6 |        1245 |          499 |         9 |
| subagents-updates          |    24 |          6 |        1245 |          499 |         9 |
| suggestion                 |    24 |          6 |           0 |            0 |         0 |
| tool-agent                 |    24 |          6 |        1245 |          489 |         5 |
| tool-bash                  |    24 |          6 |        1245 |          489 |         5 |
| tool-diff                  |    24 |          6 |        1245 |          489 |         5 |
| tool-mcp                   |    24 |          6 |        1245 |          489 |         5 |
| tool-write-preview         |    24 |          6 |           0 |            0 |         0 |
| tools-folded               |    24 |          6 |           0 |            0 |         0 |
| tools-unfolded-bottom      |    24 |          6 |        1245 |          489 |         5 |
| tools-unfolded-top         |    24 |          6 |        1245 |          489 |         5 |
| update-toast               |    23 |          4 |           0 |            7 |         4 |
| welcome-dark               |    23 |          4 |           0 |            6 |         5 |
| welcome-light              |    23 |          4 |           0 |            7 |         4 |
