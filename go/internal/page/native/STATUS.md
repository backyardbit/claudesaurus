# Native integration

The tagged macOS build defaults to the native renderer. All eight branches are integrated. The current round includes the panel width and narrow overlay fixes, corrected sent-turn scroll targets, menu focus handling, diff gutters, tool classes, video failure paths and CEF viewport conversion. The updated Chromium and CEF captures are running. [PARITY.md](PARITY.md) still records the previous baseline at 7cbd354 until the full new set is available.

## Run from the repository root

    pnpm install --frozen-lockfile
    nice pnpm build
    nice go/internal/skia/build-skia.sh
    GOMAXPROCS=3 GO_TAGS=skia,native,cef nice go/internal/page/cef/build.sh claudesaurus ./cmd/claudesaurus
    go/cmd/claudesaurus/dev-run.sh --mode default --agent claude

Set CLAUDESAURUS_RENDERER=cef on the last command for the reference page. The bundle provides the framework and helper processes for embedded previews. The repository retains the reference React app, style compiler and capture scripts for the fallback, assets and measurements. The native chat UI runs in Go.

## Coverage

The terminal page owns input, viewport, zoom, theme, typed bridge calls and redraw scheduling. The shell mounts the composer, menus, timeline, Markdown, math, prompts, tool cards, overlays, Activity and embedded PR. PR and Projects also have independent roots. Chat loads file and HTTP(S) images asynchronously with cancellation and a 32 MiB encoded limit. HTML, SVG previews and WebM use composited CEF surfaces. Other video uses AVFoundation. Both managers sweep after frames and close on disposal. The media harness passed separately.

The chat reserves a 10 CSS px vertical gutter on overflow, as observed in normal CEF and Pixel. The test covers adding and removing the gutter. Horizontal overflow and scrollbar interaction have not been verified against both hosts.

## Terminal verification

The native-default bundle ran through dev-run.sh --mode default --agent claude in an unfocused Rex split. Enter submitted “Reply with the single word pong.” The live trace shows pong with the working indicator, then the completed turn. Wheel input and /agent reached the page. The picker appeared. Ctrl+Q cleared the images and restored terminal modes. Replay counted 201 graphics commands, 0 errors and no outstanding images or placements.

That turn supplied neither tools nor panel entries. A separate unfocused terminal run of ui-chat -integrated -trace replayed the recorded tools and subagent list. Keyboard activation expanded the turn, earlier steps and Bash card. The wheel moved the timeline and Activity opened. The automatic assertions passed and term-trace replayed 33 graphics commands with zero errors. Both splits closed.

After media integration a second live Claude run reproduced pong, the agent picker and Ctrl+Q cleanup. Replay counted 164 graphics commands with zero errors, images or placements remaining. All test splits closed. Tool expansion and panel opening were verified only with recorded data. A one-word reply cannot establish multi-chunk streaming.

## Remaining coverage

The largest differences involve timeline follow and reflow, live media sizing, the video failure card, notice and prompt positions, celebration timing, panel geometry and PR structure and diffs. The composer menus have small non-text differences. Projects has no golden in the manifest. The separate ui-viewers dashboard matched all 47 nonempty boxes with 9,957 differing pixels. Standalone PR and Projects were not exercised against live services.

Frozen install and build, Go vet and tests with and without skia,native,cef, and pnpm check passed. The tagged linker reports duplicate system libraries.
