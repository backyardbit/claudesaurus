# Split synchronization in the Rex Mac app

Live Mac chats use predictive clipping for the standard Cmd+D and Cmd+Shift+D shortcuts. Rex supplies the final bounds. The Kitty and baseline comparisons remain limited to local recorded chats. Run one command from a checkout with dependencies installed, select the new Claudesaurus session in Rex, and try Cmd+D or Cmd+Shift+D with Rex’s standard bindings.

| Command                    | Behavior                                                                                            |
| -------------------------- | --------------------------------------------------------------------------------------------------- |
| `pnpm split-sync baseline` | Forward the shortcut and follow Rex’s Accessibility geometry.                                       |
| `pnpm split-sync clip`     | Estimate the retained half using the pane margins, resize the panel and let Rex correct the bounds. |
| `pnpm split-sync kitty`    | Send one WebKit snapshot to the terminal, hide the panel and restore it after the split.            |

The launcher prints timing events in milliseconds. Set `CHAT_SPLIT_MARKER=1` to add two colored lines spanning the chat. They make the edges visible through the snapshot transition. The prototypes assume a focused chat and equal splits to the right or below. They don't predict mouse, menu, external or custom Lua splits. Close the extra shell with `exit`.

## Measurements

Tested with Rex 1.0.1-preview.1 on a Mac, starting at 1258 × 890 points. Twelve splits compared the panel’s WindowServer bounds with Rex’s Accessibility bounds, two runs per direction per mode. Rex reported the smaller rectangle roughly 640 ms after forwarding. That signal arrives too late to serve as a measurement of the first visible split frame.

A second pass measured the visible marker spans with ScreenCaptureKit, limited to the Rex and demo windows. Each cell below represents one split. Times start at the shortcut handler after it verified focus. The results describe this machine, not a latency guarantee.

| Mode             | Right split                             | Lower split                                       |
| ---------------- | --------------------------------------- | ------------------------------------------------- |
| Existing tracker | First narrower marker at 685 ms         | First shorter marker at 669 ms                    |
| Predictive clip  | First narrower marker at 28 ms          | First shorter marker at 22 ms                     |
| Kitty            | Both markers missing from 128 to 753 ms | Both missing from 117 to 184 ms and 742 to 759 ms |

The clip timings measure the first changed edge, not final text layout. The initial clip estimated a 621-point visible width against a final 615, and 423-point height against a final 417. In the downward case, cropping also hid the horizontal line. After this pass the prototype was changed to resize WebKit with the panel. The native smoke test checks the new viewport size and anchor in both directions. The visual timings predate that change.

Kitty took 42–50 ms to forward the shortcut in the visual pass, compared with 8–10 ms for clipping. A completed terminal write does not confirm presentation. The snapshot also temporarily freezes live content. Predictive clipping is the better candidate for further testing. Neither method guarantees frame synchronization with Rex.
