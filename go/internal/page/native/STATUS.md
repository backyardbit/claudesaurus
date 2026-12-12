# Native integration

The tagged macOS build defaults to the native renderer. All eight branches are integrated. Earlier rounds included the panel width and narrow overlay fixes, corrected sent-turn scroll targets, menu focus handling, diff gutters, tool classes, video failure paths and CEF viewport conversion. [PARITY.md](PARITY.md) records full-frame native and CEF comparisons.

## Golden refresh

All 68 original states were recaptured from the rebuilt TypeScript UI. Swarms and Projects now use the same capture and replay path, bringing the total to 70. Removing the Playwright and CEF hide switches matched the persistent scrollbar in Pixel and the CEF client. Of the original 61 chat captures, 33 showed a 10px gutter and 28 had no overflow and no gutter. Swarms also reserves 10px. Seven states are standalone PRs and one is Projects. Thirty-seven PNGs changed. The new manifest moved six click points across five states. Those five CEF replays were repeated with the updated coordinates. Both new states matched CEF exactly. Before the preview clock change CEF produced 49 exact frames, 16 with 1–29 different pixels, and five with a moving canvas.

At 338d627 all 70 native frames are within 1,000 pixels. Compared with 80581bb, exact stayed at 13, near rose from 49 to 57 and far fell from eight to zero. All nine PR frames improved. The largest difference is 977 pixels on side-panel-activity-dark. Strict layout and fragments match in 40 states and 56 have no differing text pixels. The native bundle was rebuilt and dev-run.sh --version printed 0.16.0.

At da1d8cc the native sweep improved from 11 exact, 39 near and 20 far to 13 exact, 49 near and 8 far across 70 states. All eight far states involve PRs. Forty match strict layout and fragments, and 52 have zero differing text pixels. The independent KaTeX check matched all 338 images and boxes. Integrated formula comparisons stop at the outer rectangle and include all pixels. Two inline heights still differ.

Media 0081374 pins the five animated fixtures to a test-only clock. All five native PNGs repeated byte-for-byte. Refreshing those CEF frames brought the comparison to 53 exact and 17 near. Panel 79ae37d includes live one-second redraws of Activity and Swarms elapsed labels (4586713). Composer 0d5c212 brings the Chromium 158 Skia and Dawn revisions, single-fill opacity and composited scrollbar thumbs. The Skia build script linked the 158 cache before testing.

## Run from the repository root

    pnpm install --frozen-lockfile
    nice pnpm build
    nice go/internal/skia/build-skia.sh
    GOMAXPROCS=3 GO_TAGS=skia,native,cef nice go/internal/page/cef/build.sh claudesaurus ./cmd/claudesaurus
    go/cmd/claudesaurus/dev-run.sh --mode default --agent claude

Set CLAUDESAURUS_RENDERER=cef on the last command for the reference page. The bundle provides the framework and helper processes for embedded previews. The repository retains the reference React app, style compiler and capture scripts for the fallback, assets and measurements. The native chat UI runs in Go.

## Coverage

The terminal page owns input, viewport, zoom, theme, typed bridge calls and redraw scheduling. The shell mounts the composer, menus, timeline, Markdown, math, prompts, tool cards, overlays, Activity and embedded PR. PR and Projects also have independent roots. Chat loads file and HTTP(S) images asynchronously with cancellation and a 32 MiB encoded limit. HTML, SVG previews and WebM use composited CEF surfaces. Other video uses AVFoundation. Both managers sweep after frames and close on disposal. The media harness passed separately.

The chat reserves a 10 CSS px vertical gutter on overflow, as observed in normal CEF and Pixel. Tests cover adding and removing the gutter as well as horizontal overflow after vertical reflow. Scrollbar dragging has not been verified against both hosts.

## Terminal verification

The native-default bundle ran through dev-run.sh --mode default --agent claude in an unfocused Rex split. Enter submitted “Reply with the single word pong.” The live trace shows pong with the working indicator, then the completed turn. Wheel input and /agent reached the page. The picker appeared. Ctrl+Q cleared the images and restored terminal modes. Replay counted 201 graphics commands, 0 errors and no outstanding images or placements.

That turn supplied neither tools nor panel entries. A separate unfocused terminal run of ui-chat -integrated -trace replayed the recorded tools and subagent list. Keyboard activation expanded the turn, earlier steps and Bash card. The wheel moved the timeline and Activity opened. The automatic assertions passed and term-trace replayed 33 graphics commands with zero errors. Both splits closed.

After media integration a second live Claude run reproduced pong, the agent picker and Ctrl+Q cleanup. Replay counted 164 graphics commands with zero errors, images or placements remaining. All test splits closed.

## Live streaming and transport

The longer Claude session used the native default-mode bundle at c93f7e4 in an unfocused split. I approved one read-only Bash call to list the folder at two-second intervals. Ctrl+. opened Activity while the listing ran, and the command finished with exit code 0. I scrolled the timeline, expanded the Bash card and opened the /agent picker. A longer follow-up without tools visibly streamed. The trace shows paragraphs 6, 14 and 29 in progress at 161.76, 165.56 and 173.26 seconds. Ctrl+Q closed the split. Replay counted 2,503 graphics commands, zero protocol errors and no remaining images or placements.

That run exposed stale pixels near the working indicator and scrollbar. A stationary-indicator test failed at pixel (0, 180) before a57ba05. After merging the fix, the regression and TestWidgetTraceAuto passed three times. A separate post-fix ui-tools fixture in an unfocused Rex split used automatic updates and matched all 245,760 pixels of its native frame. The replay counted 27 commands with no errors or residual placements. Both splits closed. The post-fix transport test used recorded input, without another Claude request.

The entire internal/term suite and the tagged internal/page/native suite each passed 20 consecutive iterations with a three-minute suite timeout and GOMAXPROCS=2. TestTerminalEvents and TestNativeTerminal each passed 20 times. The reported stall did not recur. No transport code was changed this round.

## Live verification at 338d627

In one unfocused Rex split the default-mode Claude adapter requested approval for one read-only Bash folder listing. I approved it once and received 20 lines. The trace shows scrolling and the /agent picker. The listing had already finished, so Activity was unavailable (go/internal/ui/state/panel.go:93). A separate 35-second background timer in the same chat needed no additional approval. Ctrl+. opened Activity. The elapsed label advanced from 12 to 17 to 33 seconds. The timer exited with code 0 and the panel closed automatically.

The first answer appeared in one frame. A longer follow-up without tools showed paragraphs 5, 16 and 28 streaming at trace times 230, 237 and 245 seconds. Ctrl+Q closed the split. Replay counted 3,575 graphics commands with zero errors, zero missing shared memory snapshots and no remaining images or placements.

Five more passes of internal/term succeeded without tags. The native package is excluded in that configuration. With skia,native,cef, internal/term, internal/page/native and internal/ui/widgets/pr each passed five more iterations.

## Narrow slash menu at 4adc7e3

The live run exposed overlapping command names and descriptions. Commit c278569 preserves the command width and truncates long descriptions with a one-line ellipsis. TestNarrowSlashMenu passed against Chromium’s 320 CSS px measurements for /patches, /restart and /tiles. All six integrated slash, model and agent menu states matched the preceding sweep’s layout and pixel counts, with zero differing text pixels. Only those six states and the narrow regression were rerun for parity. The rebuilt native launcher reported 0.16.0 and go test ./... passed.

## Remaining coverage

Inline formula heights, dark scrollbar rounding, agent rows, Swarms, panel geometry, Projects labels and PR structure and diffs still differ. Standalone PR and Projects used local fixture responses only.

Frozen install and build, Go vet and tests with and without skia,native,cef, and pnpm check passed. Rebuild the ui-media bundle after changing its probe or the scrollbars, since the tagged test launches the existing binary. The tagged linker reports duplicate system libraries.
