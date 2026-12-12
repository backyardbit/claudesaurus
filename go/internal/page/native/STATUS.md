# Native integration

Merged the eight requested branch tips. Bitmap, SVG, path clips and BGRA frame operations coexist in the display list. Frozen install, web oracle build and CEF bundle build passed. Full-page Chromium capture in progress.

At 867f87d the media branch supplies BGRA drawing only. Waiting on implementations for widgets/markdown/view.go (Media) and widgets/shell/shell.go (Preview). Retaining the reference UI and capture scripts for the requested selectable CEF renderer and parity checks.

## Terminal verification

The native-default bundle ran through dev-run.sh --mode default --agent claude in an unfocused Rex split. Enter submitted “Reply with the single word pong.” The live trace shows pong with the working indicator, then the completed turn. Wheel input and /agent reached the page. The picker appeared. Ctrl+Q cleared the images and restored terminal modes. Replay counted 201 graphics commands, 0 errors and no outstanding images or placements.

That turn supplied neither tools nor panel entries. A separate unfocused terminal run of ui-chat -integrated -trace replayed the recorded tools and subagent list. Keyboard activation expanded the turn, earlier steps and Bash card. The wheel moved the timeline and Activity opened. The automatic assertions passed and term-trace replayed 33 graphics commands with zero errors. Both splits closed.

The first full sweep gave five exact frames before math and page-specific styles. The production shell now mounts the composer, timeline, tools, prompts, timed overlays, side panel and native math. Standalone PR and Projects use typed calls. Projects has no state in the 68-state manifest.
