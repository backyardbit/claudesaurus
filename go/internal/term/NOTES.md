# Terminal engine notes

What PixelGUI's native engine (`@zenbu-labs/pixel` 0.3.3, `pixel-native-darwin-arm64/pixel.node`)
does on the wire, how `internal/term` matches it, and what it costs. Everything below about
PixelGUI was read from traces of the real engine in a Rex pane (Rex 1.0.1-preview.1), recorded
with `go/cmd/term-trace` around a plain-Node script that drives PixelGUI's `createRoot` and
`Surface.present` (no Electron, no agent). Strings pulled from the binary filled in names.

## Tools

- `go/cmd/term-trace -o t.bin -- CMD...` runs CMD in a pty and records both directions with
  timestamps. `-shm` also copies every kitty `t=s` shared-memory object (and `t=t` temp file) the
  program names, before the terminal can read and unlink it. `-dump t.bin` prints a trace;
  `-replay t.bin -compare frame.bgra -png pane.png` feeds the output to `kittysim` and compares the
  rebuilt pane with a frame.
- `go/internal/term/kittysim` models a kitty-graphics terminal (images, placements, `a=t/T/p/f/c/d/q`,
  `t=d/s/t`, chunking, zlib, tmux passthrough, Rex's overlap rule for `a=c`) and answers queries. The
  tests use it as the terminal on the far side of a real pty.
- `go/cmd/term-demo` is the acceptance demo and the benchmark (`-bench -phase ...`).

## What PixelGUI writes and reads

### Start-up

```
→ ESC[?1049h ESC[?25l ESC[?1003h ESC[?1006h ESC[?1016h ESC[?1004h ESC[?2004h ESC[?2048h ESC[>1u
→ ESC[?u
← ESC[48;75;200;1200;1600t          Rex answers 2048 at once with an in-band size report
← ESC[?1u
→ ESC[?1016$p   ← ESC[?1016;1$y     SGR pixel mouse: set
→ ESC[?5522$p   ← ESC[?5522;0$y     kitty clipboard/paste protocol: unknown to Rex
→ ESC[?2031$p   ← ESC[?2031;2$y     colour-scheme reports: known, reset
→ ESC[?2031h
→ ESC_Gi=299,a=q,t=s,f=32,s=1,v=1;<base64 "/px-<pid>-0-probe"> ESC\    ← ESC_Gi=299;OK ESC\
→ ESC[>0q       ← ESC P>|rex 1.0.1-preview.1 ESC\
→ OSC 10;? ST  OSC 11;? ST  OSC 4;0;? ST … OSC 4;15;? ST
← OSC 4;n;rgb:RRRR/GGGG/BBBB ST for all 16; OSC 10/11 only once the pane has a theme
→ ESC[16t       ← ESC[6;16;8t      cell height;width in pixels
→ ESC[<u ESC[>27u                  with keyEventTypes (Claudesaurus sets it): flags 1|2|8|16
```

Every query ends with ST (`ESC \`). A graphics probe that fails makes PixelGUI restore the cursor
and erase below (`ESC 8 ESC[J`) in case the terminal printed the payload.

### Frames in Rex (the default "tiles" path)

- Transmission is **shared memory** (`t=s`), uncompressed RGBA (`f=32`). Each transmission gets a
  new POSIX shm name, `/px-<pid>-<n>` or `/px-<pid>-0-p<n>`, which Rex reads and unlinks.
- Before the first present: a base layer `a=T,s=1600,v=1200,i=1,p=1,C=1,z=0` at `ESC[H` (the clear
  colour).
- Each present is one synchronized update, `ESC[?2026h … ESC[?2026l`. The page is cut into
  **256×256 px tiles** (`PIXEL_TILE_PX`), each its own image `i=100000+n`, placed with an absolute
  `ESC[row;colH` then `a=T,f=32,s=256,v=256,t=s,i=…,p=1,C=1,z=1,q=2`. Edge tiles are smaller.
  A full 1600×1200 frame is 35 tiles and about 3.1 KB of escapes.
- **Partial updates resend whole tiles.** A 64×64 damage rect costs one or two full tiles in shm
  (256 KB each); a 1600×40 strip costs seven. Tiles whose pixels didn't change are skipped: a
  present whose damage covers unchanged pixels sends nothing at all.
- `q=2` everywhere: Rex never answers frame traffic.
- On resize: delete every tile (`a=d,d=I,i=…`), overwrite the text area with spaces, then send a
  new base and every tile again from the last frame, before the renderer catches up.
- On exit: `a=d,d=I` for every tile, `a=d,d=A`, then
  `ESC[?2031l ESC[<u ESC[?2048l ESC[?2004l ESC[?1004l ESC[?1016l ESC[?1006l ESC[?1003l ESC[?25h ESC[?1049l`.
- Other paths in the binary, not used by default in Rex: `TERMINAL_BROWSER_PRESENT=animation`
  sends every present as a whole-frame `a=f,r=1,X=1` edit of one image (traced); "patches"
  (separate images for damage); `TERMINAL_BROWSER_FRAMES=file`; direct base64 with zlib for
  terminals without shm; a "cells" renderer for terminals without graphics; under tmux,
  passthrough wrapping. With Chromium it also reads the page's scroll tree (`scrollTree`,
  `drawnLayers`) to present layers and stripes separately. That path needs Chromium's paint
  metadata, so it wasn't traced. `PIXEL_KITTY_LOG=<file>` logs each present.

### Input (what Rex sends with flags 27)

| typed (`rex send-key`)                | bytes                                      | PixelGUI `onKey`            |
| ------------------------------------- | ------------------------------------------ | --------------------------- |
| `a`                                   | `ESC[97;;97u` then `ESC[97;1:3u`           | `a` press text `a`, release |
| `shift+a`                             | `ESC[97;2;65u`                             | `a` text `A` shift          |
| `ctrl+c`                              | `ESC[99;5u`                                | `c` ctrl, no text           |
| `escape`, `enter`, `backspace`, `tab` | `ESC[27u`, `ESC[13u`, `ESC[127u`, `ESC[9u` | names, no text              |
| `up`, `ctrl+shift+left`               | `ESC[1;1:1A`, `ESC[1;6:1D`                 | `up`, `left`                |
| `f5`, `pagedown`                      | `ESC[15~`, `ESC[6~`                        | `f5`, `pagedown`            |
| `alt+b`, `super+a`                    | `ESC[98;3u`, `ESC[97;9u`                   | mods set, no text           |
| `rex send "hi"`                       | plain `hi`                                 | two presses with text       |
| a newline in `rex send`               | `0x0a`                                     | `j` with ctrl               |

Mouse is SGR with pixel coordinates (1016), 1-based; PixelGUI reports 0-based pixels.
`ESC[<65;x;yM` (wheel down) becomes `deltaY: 16` (one cell height), `precise: false`. Focus is
`ESC[I`/`ESC[O`; paste is bracketed (`ESC[200~ … ESC[201~`). While the pointer moves, PixelGUI
sets the pointer shape with OSC 22 (`ESC]22;default ESC\`, CSS cursor names). Clipboard writes
are OSC 52 (`ESC]52;c;<base64> ESC\`), titles OSC 2. The binary also has `OSC 52;c;?` (read) and
OSC 5522 (kitty clipboard, for pasted images), which Rex doesn't support.

### What Rex supports (probed directly)

| feature                                                      | Rex                                                   |
| ------------------------------------------------------------ | ----------------------------------------------------- |
| `t=s` shared memory, `t=t` temp file, `t=d` direct, `o=z`    | yes                                                   |
| `t=f` plain file                                             | PNG only (`EBADF: a file transmission must be a PNG`) |
| `a=f` frame edit of a shown image, from shm, `X=1` overwrite | yes (`Gi=…,r=1;OK`)                                   |
| `a=c` compose within the root frame                          | yes, but `EINVAL` if source and destination overlap   |
| placement offsets `X`/`Y`, crops `x,y,w,h`, `S`/`O`          | yes                                                   |
| 2026 sync, 1004, 2004, 2048, 1016, kitty keyboard, 2031      | yes                                                   |
| 5522                                                         | no                                                    |
| DA1                                                          | `ESC[?62;22c`                                         |

## The Go engine

`term.Open(Options)` puts the tty in raw mode (a fresh `/dev/tty` descriptor, so the shell's stdin
is untouched), writes PixelGUI's mode set, pushes kitty flags 27 (or 1), and probes everything
in one batch ending in DA1. Terminals answer in order, so the DA1 reply means "everything else has
answered or never will". The timeout is 500 ms, as PixelGUI's. Probing covers kitty keyboard, 1016,
2026, 2031, 5522, graphics over shm and over a temp file, frame edits, compose, XTVERSION, the 18
colours, and cell and window pixel size. `Caps` reports the results.

`Close` (idempotent) deletes the images and restores PixelGUI's exact sequence, then the termios.
SIGINT/TERM/HUP/QUIT restore the terminal and re-raise the signal. SIGTSTP hands the terminal back
and stops; SIGCONT takes it again, and surfaces resend whole on their next frame.
`defer t.Recover()` restores on a panic and lets it continue. The reader waits in `select(2)`
with a wake-up pipe: idle input costs nothing, and Close always interrupts it.

`t.NewSurface(opts).Present(frame, damage...)` takes a BGRA frame from any renderer (slice, any
stride, optional premultiplied alpha, optional `Release` callback) and never blocks:

- A writer goroutine sends the newest frame at most `MaxFPS` (60) times a second. Frames that
  arrive meanwhile coalesce: damage is unioned, and the older frame is released.
- **One image per surface, updated with frame edits.** The first frame (or a new size or place)
  is a single `a=T`. After that each damaged rectangle is one `a=f,r=1,X=1` carrying only its own
  pixels in shared memory, all in one synchronized update. A 64×64 change sends 16 KB instead of
  PixelGUI's 256–512 KB of tiles, and a full frame is 96 bytes of escapes instead of 3.1 KB.
- **Damage is trimmed to real changes**, as PixelGUI skips unchanged tiles. The surface keeps a
  shadow of what the terminal shows. Each damaged row is compared, rects shrink to the changed
  span, and a present that changed nothing sends nothing (`Stats.Unchanged`). `NoDiff` turns it off.
- **Scrolls are moved inside the terminal.** When much of the frame changed, the surface hashes
  rows of the changed region in the frame and in the shadow. It looks for a vertical shift that
  lines most of them up, and moves those rows with `a=c` compose commands, in bands no taller than
  the shift (Rex refuses overlapping compose). Then it sends only what still differs, usually the
  newly exposed rows. No renderer metadata is needed. Correctness never depends on the guess,
  because terminal and shadow move together and the diff catches the rest.
- Fallbacks: the tiles strategy (PixelGUI's, with pixel offsets so any cell size works) when the
  terminal lacks frame edits; a temp file, then direct base64 in 4096-byte chunks, when shm isn't
  available or fails; tmux passthrough wrapping (`Options.Tmux`).
- Images are RGBA. BGRA is swizzled eight bytes at a time while being copied into shm. That
  copy is the only pass over the pixels.

Other output: `SetTitle` (OSC 2), `SetClipboard` / `RequestClipboard` (OSC 52), `SetPointer`
(OSC 22, reset on close), `RequestColors`.

### Input parser

`Parser` is a streaming parser (sequences split across reads wait for their rest; `Flush` after
25 ms of quiet turns a lone ESC into escape). It produces:

- `KeyEvent`: the full kitty protocol (`CSI code:shifted:base ; mods:event ; text u`,
  `CSI n;mods:event ~`, `CSI 1;mods:event A-D,E,F,H,P,Q,R,S`), with press/repeat/release, alternate
  keys, associated text with several codepoints, all eight modifiers (shift, alt, ctrl, super, hyper,
  meta, caps lock, num lock), and functional keys named as PixelGUI names them (`leftshift`,
  `pagedown`, `f13`–`f35`, keypad and media keys). Legacy input too: plain UTF-8, C0 controls as
  ctrl+letter, ESC-prefixed alt, SS3 keys, backtab.
- `MouseEvent`: SGR, in pixels with 1016 (converted from cells otherwise). Down, up, and move with
  the held button; left, middle, right, back, forward; modifiers.
- `WheelEvent` (one notch = one cell height, as PixelGUI), `FocusEvent`, `PasteEvent` (bracketed,
  any size, split anywhere).
- `ResizeEvent`, from SIGWINCH/TIOCGWINSZ and from Rex's in-band 2048 reports, de-duplicated, with
  cells, pixels and cell size.
- `ColorSchemeEvent` (2031 reports, which also re-read the colours), `ColorsEvent`, `ClipboardEvent`.
- Replies: `GraphicsReply`, `ModeReport`, `KeyboardFlagsReport`, `DeviceAttributes`,
  `VersionReport`, `ColorReply`, `WindowReport`. Anything unrecognised becomes `UnknownEvent`
  rather than being dropped. A cursor position report is not mistaken for F3.

## Measurements

1600×1200 frames in a 200×75-cell Rex pane (8×16 cells), 60 presents per phase at 30 a second,
each phase in its own process (`term-demo -bench -phase P`; PixelGUI: the same frames and phases
through `createRoot`/`Surface.present` in Node). **CPU** is the engine process's own user+system
time (`getrusage` / `process.cpuUsage`, which covers PixelGUI's native threads), per frame.
**tty** is bytes written to the terminal per frame, from the traces. **pixels** is bytes put in
shared memory for the terminal to read per frame. Every Go phase finished with 0 errors; Rex
acked every command in the demo runs.

| per frame                                               | PixelGUI (tiles)                                   | Go, frame edits (default)           | Go, tiles   |
| ------------------------------------------------------- | -------------------------------------------------- | ----------------------------------- | ----------- |
| **full frame** tty                                      | 3,135 B                                            | **96 B**                            | 2,884 B     |
| pixels                                                  | 7,680,000 B (35 tiles)                             | 7,680,000 B (1 edit)                | 7,680,000 B |
| CPU                                                     | 6.96 ms                                            | **3.98 ms**                         | 3.81 ms     |
| **64×64 damage** tty                                    | 125 B                                              | **96 B**                            | 119 B       |
| pixels                                                  | 327,680 B (1.2 tiles)                              | **16,384 B**                        | 327,680 B   |
| CPU                                                     | 0.68 ms                                            | **0.13 ms**                         | 0.30 ms     |
| **1600×40 strip** tty                                   | 687 B                                              | **97 B**                            | 648 B       |
| pixels                                                  | 1,802,240 B (7.7 tiles)                            | **255,893 B**                       | 1,802,240 B |
| CPU                                                     | 1.78 ms (2.48 minus 0.70 of JS painting the strip) | **0.26 ms**                         | 0.90 ms     |
| **scroll 40 px** (whole new frame, no damage given) tty | 3,135 B                                            | 1,840 B (30 compose bands + 1 edit) | 2,886 B     |
| pixels                                                  | 7,680,000 B                                        | **256,000 B** (the exposed rows)    | 7,680,000 B |
| CPU                                                     | 7.02 ms                                            | **2.17 ms**                         | 3.41 ms     |
| **whole damage, nothing changed**, sent                 | nothing                                            | nothing                             | nothing     |
| CPU                                                     | 1.14 ms                                            | 0.84 ms                             | 0.47 ms     |
| **idle**, CPU per 33 ms                                 | 0.017 ms                                           | 0.001 ms                            |             |

Throughput: a full 1600×1200 frame takes about 3–4 ms of CPU (swizzle and copy into fresh shm,
plus the diff against the shadow), which is roughly 2 GB/s, or 250 full frames a second on one
core. At 30 full frames a second that's about 11% of one core, against PixelGUI's 21%. Small
updates, the common case for a chat UI, cost 0.1–0.3 ms. The diff costs ~0.8 ms per full-frame
compare. `NoDiff` removes it for renderers whose damage is exact, but then scroll detection and
the skipping of unchanged frames are off too.

Rex's own CPU over the same windows (`ps` on the Rex server and app, sampled at the phase
boundaries) was too noisy to rank anything. Phases that sent nothing at all read 3–36 ms per
frame depending on what else Rex was doing (the user's other panes were live). Over the quiet
runs, frame edits and tiles cost Rex about the same for full frames (≈10 vs ≈12 ms per frame
including its ~4 ms baseline), and less for small damage and strips. Compose scrolling cost
about as much as a full frame (≈9 ms). So moving rows inside Rex isn't free for Rex, even though
it saves 97% of the pixel transfer. Also note: the pane wasn't on screen, so the Rex app may not
have been drawing it at all.

## How it was verified

- `go test -race ./internal/term/...`. Parser: the bytes Rex sent during the traced PixelGUI
  session (`testdata/rex-input.bin`), parsed whole and one byte at a time, must give the events
  PixelGUI reported. There are also 30-odd sequence cases and split, paste and lone-ESC cases.
  Encoder: golden bytes, chunked direct transmission, tmux wrapping, pixel conversion,
  premultiplied alpha, rect merging. End to end: `Open` against `kittysim` on a real pty checks
  probing, the restore bytes, and that no images are left. Every strategy and medium presents
  full frames, damage, a new size, coalescing, damage trimming and scrolling, and the simulated
  pane must equal the frame pixel for pixel, with the bytes sent bounded.
- `term-demo` in a Rex split, driven by `rex send` / `rex send-key`, with mouse, focus and
  paste sequences injected as bytes, a resize through `rex block call resize`, and wheel scrolls.
  `rex capture` read the event log back, e.g.:

  ```
   frames 115 (coalesced 0) | sends 233 acked 233 errors 0 | scrolls 8 | frame edits via shared memory | 6127 KB pixels, 28 KB tty | events 31
    3.30s mouse down right at 499,99 px (cell 62,6) mods=-
    3.44s focus true
    3.57s paste "pasted text\nline 2"
    3.71s wheel dx=0 dy=16 at 399,299 mods=-
  ```

  and earlier lines showed every key with the same names, text and modifiers PixelGUI reported.
  Rex answered `OK` to every transmission, frame edit and compose (`q=0` in the demo).
- The demo ran under `term-trace -shm`. Replaying the trace through `kittysim` rebuilt the pane
  exactly as the demo's last frame (0 of 778,240 pixels differ), including the compose scrolls.

Rex has no API for a pane's pixels (`rex capture` is text only), and the pane wasn't on screen,
so nobody has looked at these frames in Rex itself. See "needs a visual check" below.

## Not matched yet

- PixelGUI's resize behaviour: it re-sends the last frame (resampled) at once, and blanks the
  text area. Here the program presents a new frame at the new size, and a surface resends whole
  after SIGCONT only when the next frame arrives.
- Chromium scroll-tree and layer presentation (`scrollTree`, `drawnLayers`, stripes). The Go
  engine detects vertical scrolls from pixels instead; horizontal scrolls and several regions
  scrolling at once in one frame aren't detected.
- Terminals without graphics: PixelGUI's "cells" renderer (half-block text art) has no
  counterpart. Without graphics the Go surface still sends kitty commands.
- IOSurface frames and the `released` callback for shm frames from Chromium: `Frame` takes a
  slice and a `Release` func, so a renderer that hands out IOSurfaces must lock and pass the base
  address itself.
- Hosted and streamed terminals (`PIXEL_TERMINAL_STREAM`, `host`, `retarget`/`handoff` to another
  tty), frame capture (`startSurfaceCapture`), the profiler, and `setClearColor`'s base layer.
  The Go surface draws only the frame, so a transparent frame shows the terminal behind it.
- OSC 5522 (kitty clipboard: pasting images). Rex doesn't support it, so it isn't probed past the
  DECRQM.
- Linux has its own termios, pty and shared memory (`tty_linux.go`, `shm_linux.go`, where a shared
  memory object is a file in `/dev/shm`), so the tests run there; nothing was drawn in a real
  terminal on Linux.
- macOS shared memory goes through cgo (`shm_darwin.go`), and macOS releases are built with cgo on
  (`internal/updater/PACKAGING.md`): the CEF renderer needs it as well. `shm_darwin_nocgo.go` is
  only there so that a build without cgo, such as the cross-compile from Linux that checks the
  tree, still compiles: it has no shared memory, and the surface falls back to a temp file or
  inline pixels. The two files give the same names (`shmSegment` with `name` and `data`,
  `createShm`, `unmap`, `unlinkShm`, `ReadSharedMemory`, `PeekSharedMemory`), as `shm_linux.go`
  does; `go vet` on a Mac compiles the cgo one.

## Needs a visual check in Rex

1. `term-demo` in a visible Rex pane: the gradient, white 64 px grid, orange-to-yellow bouncing square and
   black progress bar should animate without tearing or flicker. A click should leave a blue dot
   under the pointer, which checks the pixel mapping.
2. Mouse-wheel over it: the background should scroll smoothly with no stale stripes. That is the
   compose path (`scrolls N` in the status line counts it).
3. `f` repaints the whole frame in a new hue (a whole-frame `a=f`).
4. Resizing the pane: the image should be replaced at the new size, with no leftovers.
5. Quitting with `q`, or `kill -INT` / `kill -TERM` on it from another pane: the shell should come
   back clean, with no image, mouse reporting or kitty keyboard left on.
6. `term-demo -strategy tiles` should look the same as the default.
