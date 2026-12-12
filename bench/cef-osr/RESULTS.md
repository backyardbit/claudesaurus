# CEF off-screen rendering (cef-osr)

CEF 158.0.7 (Chromium 158.0.8127.108), macOS arm64 "minimal" distribution, driven from Go
through cgo. The Go binary is the CEF browser process: `CefRunMessageLoop` owns the main thread
and the benchmark runs in a goroutine. Windowless rendering at `windowless_frame_rate = 60`,
800x600 CSS px at device scale 2 (1600x1200 BGRA frames).

Two frame paths, chosen with `--mode`:

- `iosurface` (default, main result): `shared_texture_enabled`, `OnAcceleratedPaint`. The shim
  locks the IOSurface read-only and Go copies the damaged rows into its own buffer, then the
  surface is unlocked (the handle is only valid during the callback).
- `cpu`: `OnPaint`. Go copies the damaged rows of CEF's BGRA buffer into its own buffer.

Every frame in both modes ends up in a Go-owned `[]byte`, and the PNGs are written from that
buffer.

## Results (Apple Silicon Mac, `--seconds 5`)

### Main: `--mode iosurface`

| page               | cold_start_ms | ready_ms | rss_mb | idle_cpu_pct | anim_fps | anim_cpu_pct | scroll p50 / p95 ms |
| ------------------ | ------------- | -------- | ------ | ------------ | -------- | ------------ | ------------------- |
| katex.html         | 323           | 326      | 718    | 1.7          | –        | –            | –                   |
| d3-chart.html      | 288           | 288      | 711    | 4.3          | –        | –            | –                   |
| canvas-anim.html   | 258           | 258      | 726    | 26.7         | 59.98    | 25.5         | –                   |
| tailwind-mock.html | 364           | 405      | 737    | 3.3          | –        | –            | –                   |
| scroll-long.html   | 306           | 306      | 523    | 3.6          | –        | –            | 12.2 / 19.0         |

### `--mode cpu` (OnPaint)

| page               | cold_start_ms | ready_ms | rss_mb | idle_cpu_pct | anim_fps | anim_cpu_pct | scroll p50 / p95 ms |
| ------------------ | ------------- | -------- | ------ | ------------ | -------- | ------------ | ------------------- |
| katex.html         | 313           | 319      | 738    | 1.8          | –        | –            | –                   |
| d3-chart.html      | 298           | 298      | 715    | 3.3          | –        | –            | –                   |
| canvas-anim.html   | 246           | 246      | 756    | 25.9         | 59.98    | 24.8         | –                   |
| tailwind-mock.html | 365           | 412      | 744    | 1.5          | –        | –            | –                   |
| scroll-long.html   | 327           | 327      | 718    | 2.2          | –        | –            | 12.6 / 18.8         |

`frame_transport` is `iosurface` for the main mode and `bitmap-copy` for `cpu`. `damage_rects` is
true in both modes, and `js` is true on every page.

The two paths are within noise of each other. Over two more runs each, the IOSurface path used
0.5 to 1.5 points less CPU while animating (27.3/29.8% against 27.9/30.9%) and scrolled the same
(p50 9.7 to 11 ms, p95 17.7 to 19.4 ms). That is why it is the main result. The difference is
small because both paths still copy 7.7 MB per frame into Go: OnPaint's buffer is already a
CPU readback, and locking the IOSurface on Apple Silicon's unified memory costs about the same.
A host that handed the IOSurface straight to a GPU encoder would see a bigger gap.

Memory: `rss_mb` sums the RSS of 7 processes (browser, GPU, network, storage, renderer, and
others), and each one counts the shared 340 MB framework mapping again. The physical footprint
(private dirty memory, what Activity Monitor shows) adds up to 265 to 335 MB for the tree; each
page's `notes` gives its figure. The scroll-long RSS of 523 MB in the main run is an outlier
(the disk was full and the Mac under memory pressure), and other runs measured about 715 MB.

Idle CPU on static pages (1.5 to 4%) comes with zero frames, so it is Chromium's own timers and
IPC across 7 processes, not painting.

## Screenshots

All five PNGs match what Chrome draws: KaTeX's fonts and layout are complete, the D3 chart has
correct colours (so BGRA is handled right), Tailwind's gradients, shadows, rounded borders and
grid are all present, and the long page's text is crisp at 2x. On canvas-anim only the top-left
quarter of the spiral shows. That comes from the page, not the engine: it sets `canvas.width` to
`innerWidth*devicePixelRatio` without a CSS size, so at scale 2 the canvas is twice the viewport
in every engine that is Chromium-faithful.

## What was approximated or needed care

- **The ready frame.** CEF delivers the title and the frames by separate paths, and the frame that
  arrives just after `title == "ready"` can be stale. On KaTeX that frame had no glyphs, even
  though `document.fonts.ready` had resolved. So, on `ready`, the shim calls
  `CefBrowserHost::Invalidate` to force one more frame (Tailwind sets its title 100 ms after
  its last paint and would otherwise never send one). The ready frame is then the last frame
  before 100 ms with no new frame, and `ready_ms` is that frame's time; `notes` also gives the
  time of the first frame after the title, which was 0 to 6 ms earlier. Animating pages never go
  quiet, so there `ready_ms` is the first frame after the title and the PNG is taken 1 s later.
- **cold_start_ms** runs from the process start time reported by the kernel (`kern.proc`
  `p_starttime`, so dyld and framework loading count) to the first frame that is not plain white.
  The first launch after a build pays about 2 s of macOS code-signature checks on the framework,
  so `runall.sh` does one warm-up run first.
- **Scroll.** `SendMouseWheelEvent` with deltaY -100 at the view centre, posted to the CEF UI
  thread, 60 times at 16 ms intervals. Smooth scrolling is turned off
  (`--disable-smooth-scrolling`), so each event is one 100 px jump rather than an animation.
  Latency for event _i_ runs from the send to the first frame whose scroll offset (from
  `OnScrollOffsetChanged`, which arrives just before that frame's paint) has reached
  start + 100·(i+1) CSS px. `OnScrollOffsetChanged` reports device pixels (12000 after scrolling
  6000 CSS px), which the code allows for. All 60 events were matched to a frame, and the page's
  `scrollY` ended at 6000 every time.
- **anim_fps** counts frames the Go host received. The page's own `__frames()` rAF count, read
  back through the title, is given in `notes` (60.0/s).
- **Sandbox off.** `no_sandbox = true` (the helpers run unsandboxed). The minimal distribution
  supports the sandbox, but setting it up was outside the timebox.
- **Chromium switches:** `use-mock-keychain` (no Keychain prompt), `disable-background-networking`,
  `disable-component-update`, `disable-smooth-scrolling`, `no-first-run`,
  `allow-file-access-from-files` (without it CORS blocks KaTeX's `@font-face` loads, because every
  `file://` page is its own origin; Electron's `file://` handling allows them), and
  `disable-features=MacAppCodeSignClone`. Without that last one, Chromium makes a clone of the
  signed bundle and leaves a `--type=code-sign-clone-cleanup` helper running after exit. It has
  to be merged into CEF's own `disable-features` value: overwriting that value made every GPU
  process launch fail (`error_code=1003`, "GPU process isn't usable").
- **Exit:** `CloseBrowser(true)` → `OnBeforeClose` → `CefQuitMessageLoop` → `CefShutdown`. Then
  the host reaps the exited children (Chromium leaves them as zombies) and checks that none are
  left. No CEF process outlived any run.

## Build

```
bench/cef-osr/build.sh      # downloads CEF (~140 MB, sha1-checked) into third_party/, builds out/cefbench.app
bench/cef-osr/run --page /abs/path/katex.html --width 800 --height 600 --scale 2 --out /tmp/o [--seconds 5] [--mode iosurface|cpu]
bench/cef-osr/runall.sh /tmp/o [--mode cpu]
```

`build.sh` does the following:

1. It downloads and unpacks the minimal distribution and deletes the archive.
2. It builds `libcef_dll_wrapper.a` with CMake.
3. It compiles `shim/shim.mm` (C entry points over CEF's C++ API, plus the
   `NSApplication<CefAppProtocol>` subclass CEF needs) into `libcefshim.a`.
4. It runs `go build`, which links the shim.
5. It compiles `helper/helper.mm`.
6. It lays out the bundle the way cefclient's is laid out: `cefbench.app/Contents/MacOS/cefbench`,
   plus `Contents/Frameworks/cefbench Helper{, (GPU), (Renderer), (Plugin), (Alerts)}.app`. All of
   these are `LSUIElement`/`LSBackgroundOnly`, and the activation policy is "prohibited", so
   nothing ever appears on screen or in the Dock.

The framework is symlinked into the bundle rather than copied, so there is one 340 MB copy on
disk. The Go build cache does not track the C++ `.a` files, so `build.sh` passes their hash as an
`-ldflags -X` value to force a relink. Until that was in place, stale links made the
`disable-features` bug above look random.

**Needs:** Xcode command-line tools (clang), CMake, Go 1.24, about 750 MB of disk space for the
unpacked distribution and build. Nothing is installed system-wide. Each run puts its cache in a
fresh temporary directory and deletes it afterwards.

**Size:** the framework is 340 MB unpacked, the Go host 4.4 MB, and the helper 1.1 MB (copied 5
times).

**Licence:** CEF is BSD-3-Clause (`LICENSE.txt`). The framework bundles Chromium and its
third-party code under their own licences (BSD, LGPL for some parts, and others), listed in
`CREDITS.html` in the distribution. Shipping it means shipping those notices.

## What went wrong along the way

- The helper-launch failure described above (`error_code=1003`) took the longest. The Go build
  cache hid the real cause by linking old shim objects.
- On KaTeX, the first frame after the title showed blank maths until fonts were allowed from
  `file://` and the ready frame logic described above was added.
- None of these were blockers: CEF's helper bundles, the Cocoa main thread, and the IOSurface
  path all worked from Go without patches.
