# Native media test host

On macOS use the existing Graphite and CEF builds and the UI assets from
pnpm build. Run from the repository root.

    go/cmd/ui-media/build.sh
    go/internal/page/cef/out/ui-media.app/Contents/MacOS/ui-media -video /absolute/path/clip.mp4
    (cd go && nice go test -p 3 -tags skia,native,cef -count=1 -v ./cmd/ui-media)

Ctrl-Q exits. The tests launch the bundle, so rebuild it after changing Go
code. The PTY tests read Kitty graphics including shared memory, click the
preview and verify animation, then exercise four video containers when
ffmpeg is available. TestFences compares slot crops at 2x. It reports the
raw pixel count and excludes only the floating Latest button from the
slot check. The conversation fixture steps its sandboxed canvas to 1,000 ms
using the same test clock as the Chromium, CEF and integrated native captures.
The PTY animation test runs without that clock. Writing and Source are native code-widget
states. The math oracle is documented in internal/ui/katex.

## Shell integration

Run the page loop under cef.Main. See run in main.go for the callbacks.
Use one htmlblock.Manager and video.Manager per page. Both Wake functions
should enqueue a redraw without blocking, including from a CEF callback.
Bind WebM to the preview manager. Supply the four shell slots from main.go,
using the host's image loader if available. Rebuild the tree for each frame,
call both Sweep methods after Scene.Frame, then Close both managers before
CEF shutdown. Preview browsers are hidden when clipped, and closed when
their block disappears or switches to Source.

AVFoundation supplies H.264 and system codecs without a separate browser
per video. Native controls support play/pause, seek and mute. WebM uses the
CEF media element and its built-in controls because the system player
could not decode the VP9 fixture. The WebM surface is destroyed on leaving
the viewport, so it stops playing and loses its position.

## Conversation capture reproducibility

Measured on the integrated Graphite build based on c2c1116, at 800 × 600 CSS
pixels and scale 2. Each hash is the first 12 hex digits of the SHA-256 of
the complete PNG, equal across three independent captures in that column.
Pixel counts compare decoded images to Chromium over all 1,920,000 pixels,
including the preview and the Latest button.

| State                         | Chromium     | CEF          | Native       | CEF px | Native px |
| ----------------------------- | ------------ | ------------ | ------------ | -----: | --------: |
| conversation                  | 817fb7f388e1 | 27ddb220a381 | a3eb797717ce |      0 |       126 |
| conversation-dark             | fdcb5fa7144f | 2b64eca09b67 | faadf1ac7947 |      0 |       132 |
| conversation-copied-toast     | 2d1eeae9167d | 19d6f056dab4 | e6656d335fa9 |     11 |       302 |
| conversation-jump-latest      | cb1d18d91bb0 | 79b1afb9bc71 | efc6cef3303d |      0 |       151 |
| conversation-jump-latest-dark | 48678582bd62 | 223ef878d442 | 1aad4d6bca24 |      0 |       259 |

To repeat, build the page-demo and ui-chat bundles and generate the
[DOM oracle](../../internal/page/native/PARITY.md) first. Set ORACLE to
its absolute path and run from the repository root.

    states=conversation,conversation-dark,conversation-copied-toast,conversation-jump-latest,conversation-jump-latest-dark
    out=$(mktemp -d)
    for i in 1 2 3; do
      nice node spec/golden/capture.mjs --no-build --only "$states" --out "$out/web$i"
      nice node spec/golden/capture.mjs --only "$states" --target go/cmd/page-demo/golden-target.sh --out "$out/cef$i"
      mkdir "$out/native$i"
      (cd go && UI_STATE="$states" UI_OUTPUT="$out/native$i" nice internal/page/cef/out/ui-chat.app/Contents/MacOS/ui-chat -integrated -oracle "$ORACLE")
    done
    shasum -a 256 "$out"/*/*.png | sort
