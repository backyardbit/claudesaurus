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
