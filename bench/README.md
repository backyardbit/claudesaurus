# HTML rendering benchmark

Which engine should a Go Claudesaurus use to turn HTML into pixels that it then draws into a Rex
pane with the Kitty graphics protocol? Today PixelGUI does this with a patched Electron that hands
each frame over by IOSurface or shared memory, with the damaged rectangle.

Each engine lives in `bench/<engine>/` and builds one command, `bench/<engine>/run` (a shell script
is fine), that a Go host drives. All engines take the same arguments and print the same JSON, so
results compare directly. The final comparison is run on one machine, one engine at a time.

## Corpus (`bench/corpus/`)

Every page loads its libraries from `corpus/vendor/`, never the network, and sets
`document.title = "ready"` once it has rendered, web fonts included (`katex.html` waits for
`document.fonts.ready`). An engine without JavaScript can't see the title: for it, ready means no
resources are pending and a frame has been painted.

| Page                 | Tests                                                                       |
| -------------------- | --------------------------------------------------------------------------- |
| `katex.html`         | KaTeX auto-render: fonts, CSS-heavy layout                                  |
| `d3-chart.html`      | D3 building an SVG chart                                                    |
| `canvas-anim.html`   | `requestAnimationFrame` canvas animation; `window.__frames()` counts frames |
| `tailwind-mock.html` | Tailwind's JIT script, grid, flex, gradients, shadows                       |
| `scroll-long.html`   | A long static chat-like page, for scrolling                                 |

## Command

```
bench/<engine>/run --page <abs path to .html> --width 800 --height 600 --scale 2 \
                   --out <dir> [--seconds 5]
```

Viewport is 800x600 CSS pixels at device scale 2, so frames are 1600x1200 BGRA. It must:

1. Start the engine cold (no process left over from an earlier run), load the page as a `file://`
   URL, and wait for `document.title == "ready"` plus one more frame.
2. Save that frame as `<out>/<page>.png` (1600x1200, from the frame buffer the host received, not
   from an engine screenshot API, unless that API is the only way the engine delivers frames).
3. Idle for `--seconds`, then animate/scroll as below, then print one JSON object on stdout and
   exit, leaving no process behind.

"The host received a frame" means: a Go process holds the frame's pixels in memory it can read (or
an IOSurface/shared-memory handle it can map), as it would to hand them to a Kitty graphics encoder.
Encoding to Kitty is out of scope.

## Output JSON

```json
{
  "engine": "cef-osr",
  "page": "katex.html",
  "cold_start_ms": 0,       // process spawn -> first frame received with page content
  "ready_ms": 0,            // process spawn -> title "ready" + frame received
  "rss_mb": 0,              // sum of RSS over the whole process tree, after the idle period
  "idle_cpu_pct": 0,        // whole tree, averaged over the idle period (100 = one core)
  "anim_fps": 0,            // canvas-anim.html only: frames received per second over --seconds
  "anim_cpu_pct": 0,        // canvas-anim.html only: whole tree CPU during that
  "scroll_p50_ms": 0,       // scroll-long.html only: 60 wheel events of 100px, 16ms apart;
  "scroll_p95_ms": 0,       //   latency from sending the input to receiving the frame showing it
  "frame_transport": "iosurface | shm | bitmap-copy | png | jpeg",
  "damage_rects": true,     // does the engine say which region changed?
  "js": true,               // does the page's JS run?
  "notes": "anything that failed or was approximated"
}
```

Use `null` for metrics that don't apply to the page or that the engine can't do, and explain in
`notes`. Also write the same JSON to `<out>/<page>.json`.

`bench/<engine>/RESULTS.md` holds the engine's numbers for all five pages, how to build it, what
it needs installed, its licence, and what went wrong.
