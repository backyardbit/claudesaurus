//go:build darwin

package main

// "page-demo verify" drives the real CEF page host through a golden fixture into a simulated
// kitty terminal (internal/term/kittysim on a pty, as the terminal engine's own tests use), and
// checks after every present that what the terminal would show is CEF's frame:
//
//   - the buffer the host hands the surface equals the whole IOSurface CEF painted (the frame
//     store's damage bookkeeping), and
//   - the simulated pane, rebuilt from every byte the surface wrote (frame edits, compose
//     scrolls, shared memory), equals that frame pixel for pixel, with nothing outside it.
//
// The page is scrolled hard both ways (notches fast and slow, trackpad deltas), tool cards are
// opened and folded, and the pane is resized and restored. It exits 1 on the first mismatch,
// after writing the frames it compared to -out.

import (
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
	"github.com/backyardbit/claudesaurus/go/internal/page/fixture"
	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/term/kittysim"
)

func verify(args []string) {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	repo := fs.String("repo", findRepo(), "the claudesaurus checkout")
	name := fs.String("fixture", "tools", "chat fixture to play")
	out := fs.String("out", filepath.Join(os.TempDir(), "page-verify"), "where mismatching frames are written")
	noDiff := fs.Bool("nodiff", false, "surface without damage trimming and scroll detection (bisecting)")
	strategy := fs.String("strategy", "auto", "surface strategy: auto, edits or tiles")
	rex := fs.Bool("rex", false, "round the page's corners as in Rex")
	lenient := fs.Bool("lenient-buffer", false, "count buffer mismatches instead of failing on them (bisecting)")
	tolerance := fs.Int("tolerance", 0, "allow pane pixels this far off in any channel (bisecting; 0 is exact)")
	fs.Parse(args)
	*repo, _ = filepath.Abs(*repo)
	os.MkdirAll(*out, 0o755)
	tty, _ := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if tty == nil {
		tty = os.Stdout
	}
	logger := log.New(tty, "verify: ", log.Lmicroseconds) // stdout goes to CEF's log
	cef.Main(cef.Config{Stderr: filepath.Join(*out, "cef.stderr"), Locale: "en-US"}, func() int {
		v, err := newVerifier(logger, *out, verifyCols, verifyRows)
		if err != nil {
			logger.Println(err)
			return 1
		}
		defer v.close()
		opts := term.SurfaceOptions{Z: 1, NoDiff: *noDiff}
		switch *strategy {
		case "edits":
			opts.Strategy = term.StrategyFrameEdits
		case "tiles":
			opts.Strategy = term.StrategyTiles
		}
		v.surface = v.t.NewSurface(opts)
		v.lenientBuffer = *lenient
		v.tolerance = *tolerance
		if *rex {
			v.radius = 20 // 10 px × scale 2, as the host rounds them
		}
		if err := v.run(*repo, *name, *rex); err != nil {
			logger.Println("FAIL:", err)
			return 1
		}
		logger.Printf("buffer mismatches: %d", v.bufferMismatches)
		// A check that saw no scrolling proves nothing.
		if stats := v.surface.Stats(); v.presents < 200 || stats.Scrolls < 50 {
			logger.Printf("FAIL: only %d presents and %d scrolls were checked", v.presents, stats.Scrolls)
			return 1
		}
		logger.Printf("PASS: %d presents checked, %d buffer checks, surface %+v", v.presents, v.paints, v.surface.Stats())
		return 0
	})
}

type verifier struct {
	log     *log.Logger
	out     string
	t       *term.Terminal
	surface *term.Surface
	master  *os.File
	slave   *os.File
	sim     *kittysim.Screen

	mu       sync.Mutex
	read     int64
	truth    []byte
	truthW   int
	truthH   int
	paints   int
	presents int
	err      error

	lenientBuffer    bool
	tolerance        int
	radius           int
	bufferMismatches int
}

const (
	verifyCols, verifyRows   = 160, 48
	verifyCellW, verifyCellH = 8, 16
)

func newVerifier(logger *log.Logger, out string, cols, rows int) (*verifier, error) {
	master, slave, err := term.OpenPty()
	if err != nil {
		return nil, err
	}
	term.SetWinsize(master.Fd(), term.Winsize{Rows: uint16(rows), Cols: uint16(cols),
		XPixel: uint16(cols * verifyCellW), YPixel: uint16(rows * verifyCellH)})
	v := &verifier{log: logger, out: out, master: master, slave: slave,
		sim: kittysim.New(cols, rows, verifyCellW, verifyCellH)}
	v.sim.ReadShm = term.ReadSharedMemory
	v.sim.Reply = func(b []byte) { master.Write(b) }
	go func() {
		buf := make([]byte, 1<<20)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				v.mu.Lock()
				v.sim.Write(buf[:n])
				v.read += int64(n)
				v.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	v.t, err = term.Open(term.Options{In: slave, Out: slave, KeyEventTypes: true, KeepSignals: true})
	if err != nil {
		return nil, err
	}
	return v, nil
}

func (v *verifier) close() {
	if v.surface != nil {
		v.surface.Close()
	}
	v.t.Close()
	v.slave.Close()
	v.master.Close()
}

func (v *verifier) fail(format string, args ...any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.err == nil {
		v.err = fmt.Errorf(format, args...)
		v.log.Println("mismatch:", v.err)
	}
}

func (v *verifier) failed() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.err
}

// tap runs on CEF's UI thread for every paint: it keeps the whole IOSurface as the truth and
// checks the frame built from its damage against it.
func (v *verifier) tap(src []byte, width, height, stride int, f cef.Frame) {
	truth := make([]byte, width*height*4)
	for y := 0; y < height; y++ {
		copy(truth[y*width*4:(y+1)*width*4], src[y*stride:y*stride+width*4])
	}
	if v.radius > 0 {
		cef.RoundCorners(truth, width, height, v.radius)
	}
	v.mu.Lock()
	v.truth, v.truthW, v.truthH = truth, width, height
	v.paints++
	n := v.paints
	v.mu.Unlock()
	if x, y, ok := firstDiff(f.Pix, truth, width, height); !ok {
		if v.lenientBuffer {
			v.mu.Lock()
			v.bufferMismatches++
			v.mu.Unlock()
			return
		}
		v.dump(fmt.Sprintf("paint%04d-buffer", n), f.Pix, width, height)
		v.dump(fmt.Sprintf("paint%04d-truth", n), truth, width, height)
		v.fail("paint %d: the buffer handed to the surface differs from CEF's frame at %d,%d (damage %v)", n, x, y, f.Damage)
	}
}

func firstDiff(a, b []byte, width, height int) (int, int, bool) {
	for i := 0; i < width*height*4; i += 4 {
		if a[i] != b[i] || a[i+1] != b[i+1] || a[i+2] != b[i+2] || a[i+3] != b[i+3] {
			return (i / 4) % width, (i / 4) / width, false
		}
	}
	return 0, 0, true
}

// Present is the host's presenter: the real surface, then a wait until the simulated terminal
// has read every byte, then the pane against the frame's truth.
func (v *verifier) Present(f term.Frame, damage ...term.Rect) {
	v.surface.Present(f, damage...)
	if !v.surface.Flush(5 * time.Second) {
		v.fail("the surface did not catch up")
		return
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		v.mu.Lock()
		done := v.read >= v.t.BytesWritten()
		v.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			v.fail("the simulated terminal did not read everything")
			return
		}
		time.Sleep(time.Millisecond)
	}
	v.mu.Lock()
	pane := v.sim.Render()
	truth, w, h := v.truth, v.truthW, v.truthH
	v.presents++
	n := v.presents
	errs := v.sim.Errors
	v.mu.Unlock()
	if len(errs) > 0 {
		v.fail("present %d: the terminal reported %v", n, errs)
		return
	}
	if truth == nil || w != f.Width || h != f.Height {
		return // an overlay-only present; nothing painted to compare with
	}
	bounds := pane.Rect
	for y := 0; y < bounds.Dy(); y++ {
		for x := 0; x < bounds.Dx(); x++ {
			o := pane.PixOffset(x, y)
			got := [4]byte(pane.Pix[o : o+4])
			want := [4]byte{}
			if x < w && y < h {
				i := (y*w + x) * 4
				want = shown(truth[i+2], truth[i+1], truth[i], truth[i+3])
			}
			if got != want && !(v.tolerance > 0 && near(got, want, v.tolerance)) {
				v.dumpRGBA(fmt.Sprintf("present%04d-pane", n), pane)
				v.dump(fmt.Sprintf("present%04d-truth", n), truth, w, h)
				v.fail("present %d: the terminal shows %v at %d,%d where CEF painted %v (damage %v)", n, got, x, y, want, damage)
				return
			}
		}
	}
}

func (v *verifier) Close() {}

func (v *verifier) dump(name string, bgra []byte, w, h int) {
	cef.WritePNG(filepath.Join(v.out, name+".png"), bgra, w, h)
}

func (v *verifier) dumpRGBA(name string, img *image.RGBA) {
	f, err := os.Create(filepath.Join(v.out, name+".png"))
	if err == nil {
		png.Encode(f, img)
		f.Close()
	}
}

func (v *verifier) run(repo, name string, rex bool) error {
	chat, err := fixture.LoadChat(filepath.Join(repo, "spec", "golden", "fixtures"), name)
	if err != nil {
		return err
	}
	var host *cef.Host
	player := fixture.NewPlayer(chat, time.Now(), func(raw json.RawMessage) {
		if m, err := protocol.DecodeMainMessage(raw); err == nil {
			host.Send(m)
		}
	})
	dark := &pixel.Theme{Background: [3]int{30, 30, 46}, Foreground: [3]int{205, 214, 244}}
	pageURL := url.URL{Scheme: "file", Path: filepath.Join(repo, "dist", "ui", "index.html")}
	host, err = cef.OpenHost(cef.Options{
		Terminal:  v.t,
		URL:       pageURL.String(),
		Theme:     dark,
		InRex:     rex,
		Surface:   v,
		Scale:     2,
		FrameTap:  v.tap,
		OnMessage: func(m protocol.UiMessage) { player.Ui(m.MessageType()) },
		Log:       func(string, ...any) {},
	})
	if err != nil {
		return err
	}
	defer host.Close()
	// Click positions come back in pane pixels (CSS × devicePixelRatio, which counts the zoom).
	g := &goldenRun{log: v.log, host: host, scale: 1, contexts: map[int]bool{}}
	quiet := func() error {
		time.Sleep(400 * time.Millisecond) // a frame may still be on its way
		deadline := time.Now().Add(10 * time.Second)
		for time.Since(host.Browser().LastFrame()) < 300*time.Millisecond && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		return v.failed()
	}
	step := func(what string) error {
		if err := quiet(); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		pos, _ := g.eval(0, `(() => { const s = document.querySelector(".scroller"); return s ? [s.scrollTop, s.scrollHeight, s.clientHeight] : null; })()`)
		v.log.Printf("%-40s presents %d, scrolls %d, scroller %s", what, v.presents, v.surface.Stats().Scrolls, pos)
		return nil
	}
	// The fixture streams for about 12 s.
	time.Sleep(14 * time.Second)
	if err := step("fixture played"); err != nil {
		return err
	}
	wheel := func(dy float64, precise bool) {
		host.Dispatch(term.WheelEvent{X: 640, Y: 300, DeltaY: dy, Precise: precise})
	}
	// Zoom in twice (ctrl+=), so the conversation is taller than the pane.
	for range 2 {
		host.Dispatch(term.KeyEvent{Key: "=", Kind: term.KeyPress, Mods: term.Mods{Ctrl: true}})
		host.Dispatch(term.KeyEvent{Key: "=", Kind: term.KeyRelease, Mods: term.Mods{Ctrl: true}})
	}
	if err := step("zoomed in"); err != nil {
		return err
	}
	// Wheels go where the pointer last was, as in a terminal.
	host.Dispatch(term.MouseEvent{Kind: term.MouseMove, X: 640, Y: 300})
	// Open and fold the tool cards, previews and diffs on screen.
	clicks := func() error {
		for i := 0; i < 6; i++ {
			at, err := g.eval(0, fmt.Sprintf(`(() => {
  const all = [...document.querySelectorAll("button, [role=button]")]
    .filter((e) => e.matches("[aria-expanded], .run-more, .thought-row") || /^(preview|show diff|hide|source)/i.test(e.textContent.trim()))
    .filter((e) => { const r = e.getBoundingClientRect(); return r.height > 0 && r.top > 0 && r.bottom < innerHeight * 0.75; });
  const e = all[%d %% Math.max(1, all.length)];
  if (!e) return null;
  const r = e.getBoundingClientRect();
  return { x: (r.x + Math.min(r.width / 2, 40)) * devicePixelRatio, y: (r.y + r.height / 2) * devicePixelRatio };
})()`, i))
			if err != nil {
				return err
			}
			var p *struct{ X, Y float64 }
			json.Unmarshal(at, &p)
			if p == nil {
				v.log.Printf("no toggle on screen")
				continue
			}
			g.mouse(term.MouseMove, term.ButtonNone, p.X, p.Y)
			g.mouse(term.MouseDown, term.ButtonLeft, p.X, p.Y)
			g.mouse(term.MouseUp, term.ButtonLeft, p.X, p.Y)
			g.mouse(term.MouseMove, term.ButtonNone, 640, 300)
			time.Sleep(550 * time.Millisecond) // no double clicks
			if err := step(fmt.Sprintf("click toggle %d", i)); err != nil {
				return err
			}
		}
		return nil
	}
	for round := 0; round < 3; round++ {
		if err := clicks(); err != nil {
			return err
		}
		for i := 0; i < 25; i++ { // fast notches up
			wheel(-16, false)
		}
		if err := step("25 fast notches up"); err != nil {
			return err
		}
		for i := 0; i < 12; i++ { // slow notches down
			wheel(16, false)
			time.Sleep(60 * time.Millisecond)
		}
		if err := step("12 slow notches down"); err != nil {
			return err
		}
		for i := 0; i < 40; i++ { // a trackpad flick up, then down
			wheel(-7, true)
			time.Sleep(8 * time.Millisecond)
		}
		for i := 0; i < 60; i++ {
			wheel(9, true)
			time.Sleep(8 * time.Millisecond)
		}
		if err := step("trackpad flicks"); err != nil {
			return err
		}
		if err := clicks(); err != nil {
			return err
		}
	}
	// A resize, the pane shrunk, and back.
	host.Dispatch(term.ResizeEvent{Cols: 140, Rows: 40, Width: 1120, Height: 640, CellWidth: 8, CellHeight: 16})
	if err := step("resize to 1120x640"); err != nil {
		return err
	}
	for i := 0; i < 15; i++ {
		wheel(-16, false)
	}
	if err := step("scroll after resize"); err != nil {
		return err
	}
	host.Dispatch(term.ResizeEvent{Cols: verifyCols, Rows: verifyRows, Width: 1280, Height: 768, CellWidth: 8, CellHeight: 16})
	if err := step("resize back"); err != nil {
		return err
	}
	for i := 0; i < 30; i++ {
		wheel(16, false)
	}
	return step("scroll to the bottom")
}

func near(a, b [4]byte, tolerance int) bool {
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < -tolerance || d > tolerance {
			return false
		}
	}
	return true
}

// shown is what a premultiplied pixel looks like in the simulated pane: the surface hands kitty
// straight alpha (internal/term unpremultiply), and the pane blends that over transparency.
func shown(r, g, b, a byte) [4]byte {
	if a == 255 || a == 0 {
		if a == 0 {
			return [4]byte{}
		}
		return [4]byte{r, g, b, a}
	}
	out := [4]byte{0, 0, 0, a}
	for i, c := range []byte{r, g, b} {
		straight := min(uint32(c)*255/uint32(a), 255)
		out[i] = uint8(straight * uint32(a) / 255)
	}
	return out
}

// The conversation mock draws a moving 36x24 orange rectangle every 100ms.
// Check the terminal pixels inside the auto-sized sandbox, then advance one tick.
func (v *verifier) checkPreview(g *goldenRun) error {
	raw, err := g.eval(0, `document.querySelector(".html-frame").getBoundingClientRect().toJSON()`)
	if err != nil {
		return err
	}
	var box struct{ X, Y, Width, Height float64 }
	if err := json.Unmarshal(raw, &box); err != nil {
		return err
	}
	if box.Height != 64 {
		return fmt.Errorf("preview height %v, want 40px canvas plus 12px margins", box.Height)
	}
	px := func(css float64) int { return int(css * g.scale) }
	area := image.Rect(px(box.X), px(box.Y), px(box.X+box.Width), px(box.Y+box.Height))
	previous := -1
	for tick := range 2 {
		if tick > 0 {
			g.runFor(100)
			if _, _, _, err := g.capture(); err != nil {
				return err
			}
		}
		if err := v.failed(); err != nil {
			return err
		}
		v.mu.Lock()
		pane := v.sim.Render()
		v.mu.Unlock()
		left, count := area.Max.X, 0
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				p := pane.RGBAAt(x, y)
				if p.R == 0xd9 && p.G == 0x77 && p.B == 0x57 {
					left = min(left, x)
					count++
				}
			}
		}
		// Ignore a one-CSS-pixel fringe on each edge of the scaled canvas.
		if count < px(36-2)*px(24-2) || left == previous {
			return fmt.Errorf("preview tick %d: %d orange pixels at x=%d, previous x=%d", tick, count, left, previous)
		}
		previous = left
	}
	return nil
}
