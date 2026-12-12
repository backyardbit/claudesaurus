# Native integration

The tagged macOS build defaults to the native renderer. All eight branches are integrated. The current round includes the panel width and narrow overlay fixes, corrected sent-turn scroll targets, menu focus handling, diff gutters, tool classes, video failure paths and CEF viewport conversion. [PARITY.md](PARITY.md) records full-frame native and CEF comparisons.

## Golden refresh

All 68 original states were recaptured from the rebuilt TypeScript UI. Swarms and Projects now use the same capture and replay path, bringing the total to 70. Removing the Playwright and CEF hide switches matched the persistent scrollbar in Pixel and the CEF client. Of the original 61 chat captures, 33 showed a 10px gutter and 28 had no overflow and no gutter. Swarms also reserves 10px. Seven states are standalone PRs and one is Projects. Thirty-seven PNGs changed. The new manifest moved six click points across five states. Those five CEF replays were repeated with the updated coordinates. Both new states matched CEF exactly. Across the expanded set CEF produced 49 exact frames, 16 with 1–29 different pixels, and five with a moving canvas.

At a451942 the 70-state sweep has 11 exact frames, 39 within 1–1,000 pixels and 20 above 1,000. 50 states have no differing text pixels. This includes conversation, streaming and all four Markdown states. The comparison counts only the outer box of each math slot while retaining all pixels. The independent KaTeX corpus matched 338/338 boxes and images. Two inline slots have a remaining height discrepancy in the integrated page.

This round includes timeline 2f28ac5 and panel a5d0296. The Latest chip, source scroll layers, Markdown previews, PR transcript compositing, header, summary and code toolbar changes are included. PR highlighting now loads 19 Shiki grammars on demand.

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

## Remaining coverage

The moving canvas, inline formula heights, agent rows, Swarms, panel geometry, Projects labels and PR structure and diffs still differ. Standalone PR and Projects used local fixture responses only.

Frozen install and build, Go vet and tests with and without skia,native,cef, and pnpm check passed. Rebuild the ui-media bundle after changing its probe or the scrollbars, since the tagged test launches the existing binary. The tagged linker reports duplicate system libraries.
