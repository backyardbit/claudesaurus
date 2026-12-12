// Command term-demo exercises internal/term in a real terminal: an animated test pattern sent
// with damage-rect updates, and a log of every input event below it, printed as terminal text so
// `rex capture` can read it.
//
//	term-demo                      # q or ctrl+c quits; f repaints everything; click paints a dot
//	term-demo -duration 10s -dump /tmp/final.bgra
//	term-demo -bench -frames 60 -out /tmp/bench.txt
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
)

func main() {
	duration := flag.Duration("duration", 0, "quit after this long (0: run until q)")
	fps := flag.Int("fps", 20, "animation frames per second")
	strategy := flag.String("strategy", "auto", "auto, edits or tiles")
	medium := flag.String("medium", "", "force shm, file or direct")
	dump := flag.String("dump", "", "on exit, write the last frame here (for term-trace -replay)")
	bench := flag.Bool("bench", false, "measure full frames and small damaged regions, then quit")
	frames := flag.Int("frames", 60, "with -bench, frames of each kind")
	width := flag.Int("width", 1600, "with -bench, frame width")
	height := flag.Int("height", 1200, "with -bench, frame height")
	out := flag.String("out", "", "with -bench, write the results here too")
	phase := flag.String("phase", "all", "with -bench: all, idle, full, damage, strip, scroll or same")
	flag.Parse()

	opts := term.Options{KeyEventTypes: true}
	switch *medium {
	case "shm":
		opts.Medium = term.MediumShm
	case "file":
		opts.Medium = term.MediumTempFile
	case "direct":
		opts.Medium = term.MediumDirect
	}
	t, err := term.Open(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer t.Close()
	defer t.Recover()

	sopts := term.SurfaceOptions{Quiet: term.QuietNone, MaxFPS: 60}
	switch *strategy {
	case "edits":
		sopts.Strategy = term.StrategyFrameEdits
	case "tiles":
		sopts.Strategy = term.StrategyTiles
	}
	if *bench {
		report := runBench(t, sopts, *frames, *width, *height, *phase)
		t.Close()
		fmt.Print(report)
		if *out != "" {
			os.WriteFile(*out, []byte(report), 0o644)
		}
		return
	}
	d := newDemo(t, sopts)
	d.run(*duration, *fps)
	d.s.Flush(time.Second)
	t.Close()
	if *dump != "" {
		d.dump(*dump)
	}
}

const logRows = 12

type demo struct {
	t       *term.Terminal
	s       *term.Surface
	opts    term.SurfaceOptions
	f       term.Frame
	size    term.ResizeEvent
	log     []string
	events  int
	tick    int
	box     term.Rect
	vx, vy  int
	hue     int
	scrollY int
	started time.Time
}

func newDemo(t *term.Terminal, opts term.SurfaceOptions) *demo {
	d := &demo{t: t, opts: opts, vx: 7, vy: 5, started: time.Now()}
	d.s = t.NewSurface(opts)
	c := t.Caps()
	d.logf("caps: graphics=%v medium=%v frame-edits=%v kitty-keyboard=%v pixel-mouse=%v version=%q",
		c.Graphics, c.Medium, c.FrameEdits, c.KittyKeyboard, c.PixelMouse, c.Version)
	d.layout(t.Size())
	return d
}

// layout sizes the frame to the pane above the log rows and repaints it whole.
func (d *demo) layout(size term.ResizeEvent) {
	d.size = size
	cw, ch := max(size.CellWidth, 1), max(size.CellHeight, 1)
	rows := max(size.Rows-logRows, 2)
	w, h := size.Cols*cw, rows*ch
	if w <= 0 || h <= 0 {
		w, h = 640, 320
	}
	d.f = term.Frame{Pix: make([]byte, w*h*4), Width: w, Height: h}
	d.box = term.Rect{X: w / 4, Y: h / 4, W: 48, H: 48}
	d.background()
	d.s.Present(d.copy())
	d.t.Write([]byte("\x1b[2J"))
	d.drawLog()
}

// copy hands the surface its own buffer, so the next frame can be drawn meanwhile.
func (d *demo) copy() term.Frame {
	f := d.f
	f.Pix = append([]byte(nil), d.f.Pix...)
	return f
}

func (d *demo) set(x, y int, r, g, b byte) {
	if x < 0 || y < 0 || x >= d.f.Width || y >= d.f.Height {
		return
	}
	i := (y*d.f.Width + x) * 4
	d.f.Pix[i], d.f.Pix[i+1], d.f.Pix[i+2], d.f.Pix[i+3] = b, g, r, 255
}

func (d *demo) background() { d.restore(term.Rect{W: d.f.Width, H: d.f.Height}) }

// restore repaints the background under r. The background scrolls with the wheel.
func (d *demo) restore(r term.Rect) {
	r = r.Intersect(term.Rect{W: d.f.Width, H: d.f.Height})
	for y := r.Y; y < r.Y+r.H; y++ {
		v := y + d.scrollY
		for x := r.X; x < r.X+r.W; x++ {
			r8 := byte(x * 255 / max(d.f.Width, 1))
			g := byte(v)
			b := byte(d.hue)
			if x%64 == 0 || v%64 == 0 {
				r8, g, b = 255, 255, 255
			}
			d.set(x, y, r8, g, b)
		}
	}
}

func (d *demo) fill(r term.Rect, cr, cg, cb byte) {
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			d.set(x, y, cr, cg, cb)
		}
	}
}

// step moves the bouncing square and advances the progress bar: two small damaged regions.
func (d *demo) step() {
	d.tick++
	old := d.box
	d.box.X += d.vx
	d.box.Y += d.vy
	if d.box.X < 0 || d.box.X+d.box.W > d.f.Width {
		d.vx = -d.vx
		d.box.X += 2 * d.vx
	}
	if d.box.Y < 0 || d.box.Y+d.box.H > d.f.Height {
		d.vy = -d.vy
		d.box.Y += 2 * d.vy
	}
	d.restore(old)
	d.fill(d.box, 255, byte(d.tick*8), 40)
	bar := term.Rect{X: (d.tick * 4) % max(d.f.Width-4, 1), Y: d.f.Height - 8, W: 4, H: 8}
	d.fill(bar, 0, 0, 0)
	d.s.Present(d.copy(), old.Union(d.box), bar)
}

func (d *demo) logf(format string, args ...any) {
	line := fmt.Sprintf("%6.2fs ", time.Since(d.started).Seconds()) + fmt.Sprintf(format, args...)
	d.log = append(d.log, line)
	if len(d.log) > 200 {
		d.log = d.log[len(d.log)-200:]
	}
}

// drawLog prints the status line and the newest events as text under the image.
func (d *demo) drawLog() {
	if d.size.Rows == 0 {
		return
	}
	st := d.s.Stats()
	first := max(d.size.Rows-logRows, 0)
	var b strings.Builder
	b.WriteString("\x1b7")
	fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2K\x1b[7m frames %d (coalesced %d) | sends %d acked %d errors %d | scrolls %d | %s via %s | %d KB pixels, %d KB tty | events %d \x1b[0m",
		first+1, st.Presented, st.Coalesced, st.Transmits, st.Acks, st.Errors, st.Scrolls, st.Strategy, st.Medium,
		st.PixelBytes/1024, st.TTYBytes/1024, d.events)
	if st.LastError != "" {
		fmt.Fprintf(&b, " last error: %s", st.LastError)
	}
	lines := d.log
	if n := logRows - 1; len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i := 0; i < logRows-1; i++ {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[2K", first+2+i)
		if i < len(lines) {
			line := lines[i]
			if len(line) > d.size.Cols {
				line = line[:d.size.Cols]
			}
			b.WriteString(line)
		}
	}
	b.WriteString("\x1b8")
	d.t.Write([]byte(b.String()))
}

func describe(e term.Event) string {
	switch e := e.(type) {
	case term.KeyEvent:
		return fmt.Sprintf("key %s %q text=%q mods=%s code=%d", e.Kind, e.Key, e.Text, mods(e.Mods), e.Code)
	case term.MouseEvent:
		return fmt.Sprintf("mouse %s %s at %d,%d px (cell %d,%d) mods=%s", e.Kind, e.Button, e.X, e.Y, e.Col, e.Row, mods(e.Mods))
	case term.WheelEvent:
		return fmt.Sprintf("wheel dx=%g dy=%g at %d,%d mods=%s", e.DeltaX, e.DeltaY, e.X, e.Y, mods(e.Mods))
	case term.FocusEvent:
		return fmt.Sprintf("focus %v", e.Focused)
	case term.PasteEvent:
		return fmt.Sprintf("paste %q", e.Text)
	case term.ResizeEvent:
		return fmt.Sprintf("resize %dx%d cells, %dx%d px, cell %dx%d", e.Cols, e.Rows, e.Width, e.Height, e.CellWidth, e.CellHeight)
	case term.ColorSchemeEvent:
		return fmt.Sprintf("colour scheme dark=%v", e.Dark)
	case term.ColorsEvent:
		c := e.Colors
		return fmt.Sprintf("colours fg=%v bg=%v", deref(c.Foreground), deref(c.Background))
	case term.ClipboardEvent:
		return fmt.Sprintf("clipboard %q", e.Text)
	case term.GraphicsReply:
		return fmt.Sprintf("graphics reply i=%d r=%d %s", e.ID, e.Frame, e.Message)
	case term.UnknownEvent:
		return fmt.Sprintf("unknown %q", e.Bytes)
	}
	return fmt.Sprintf("%T %+v", e, e)
}

func deref(c *term.RGBA) any {
	if c == nil {
		return nil
	}
	return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2])
}

func mods(m term.Mods) string {
	var parts []string
	for _, p := range []struct {
		on   bool
		name string
	}{{m.Shift, "shift"}, {m.Alt, "alt"}, {m.Ctrl, "ctrl"}, {m.Super, "super"}, {m.Hyper, "hyper"}, {m.Meta, "meta"}} {
		if p.on {
			parts = append(parts, p.name)
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, "+")
}

func (d *demo) run(duration time.Duration, fps int) {
	tick := time.NewTicker(time.Second / time.Duration(max(fps, 1)))
	defer tick.Stop()
	redraw := time.NewTicker(250 * time.Millisecond)
	defer redraw.Stop()
	var end <-chan time.Time
	if duration > 0 {
		end = time.After(duration)
	}
	for {
		select {
		case <-end:
			return
		case <-tick.C:
			d.step()
		case <-redraw.C:
			d.drawLog()
		case e, ok := <-d.t.Events():
			if !ok {
				return
			}
			if _, ack := e.(term.GraphicsReply); ack {
				continue // counted in the status line, too many to log
			}
			d.events++
			d.logf("%s", describe(e))
			switch e := e.(type) {
			case term.KeyEvent:
				if e.Kind == term.KeyPress && (e.Key == "q" && e.Mods == (term.Mods{}) || e.Key == "q" && e.Mods == (term.Mods{Ctrl: true})) {
					d.drawLog()
					return
				}
				if e.Kind == term.KeyPress && e.Key == "f" {
					d.hue = (d.hue + 80) % 256
					d.background()
					d.s.Present(d.copy())
				}
			case term.MouseEvent:
				if e.Kind == term.MouseDown {
					dot := term.Rect{X: e.X - 6, Y: e.Y - 6, W: 12, H: 12}.Intersect(term.Rect{W: d.f.Width, H: d.f.Height})
					d.fill(dot, 0, 0, 255)
					d.s.Present(d.copy(), dot)
				}
			case term.WheelEvent:
				// Scroll the background and send the whole frame without damage: the surface
				// finds the shift itself and moves the rows inside the terminal.
				d.scrollY += int(e.DeltaY) * 2
				d.background()
				d.fill(d.box, 255, byte(d.tick*8), 40)
				d.s.Present(d.copy())
			case term.ResizeEvent:
				d.layout(e)
			case term.ColorsEvent:
			}
			d.drawLog()
		}
	}
}

// dump writes the last frame: width, height (uint32 LE) and BGRA pixels.
func (d *demo) dump(path string) {
	hdr := make([]byte, 8)
	binary.LittleEndian.PutUint32(hdr, uint32(d.f.Width))
	binary.LittleEndian.PutUint32(hdr[4:], uint32(d.f.Height))
	os.WriteFile(path, append(hdr, d.f.Pix...), 0o644)
}

// runBench presents full frames, then frames with one 64x64 damaged region, at 30 per second, and
// reports bytes written and CPU used per frame.
func runBench(t *term.Terminal, opts term.SurfaceOptions, n, w, h int, phase string) string {
	opts.Quiet = term.QuietErrors
	s := t.NewSurface(opts)
	a, b := benchFrame(w, h, 0), benchFrame(w, h, 1)
	s.Present(a)
	s.Flush(2 * time.Second)
	time.Sleep(200 * time.Millisecond)

	measure := func(name string, present func(i int)) string {
		st0 := s.Stats()
		bytes0 := t.BytesWritten()
		rex0 := terminalCPU()
		cpu0 := cpuTime()
		start := time.Now()
		// Present at 30 a second without polling, so waiting costs no CPU; each frame is sent
		// long before the next (Presented == frames below shows none coalesced).
		for i := range n {
			present(i)
			time.Sleep(time.Second/30 - time.Since(start)%(time.Second/30))
		}
		s.Flush(2 * time.Second)
		cpu := cpuTime() - cpu0
		rex := terminalCPU() - rex0
		st := s.Stats()
		frames := int64(n)
		return fmt.Sprintf("%-28s frames %3d (sent %3d)  tty %8.0f B/frame  pixels %10.0f B/frame  transmits %.1f/frame  cpu %6.3f ms/frame  encode %6.3f ms/frame  terminal cpu %6.2f ms/frame  errors %d\n",
			name, frames, st.Presented-st0.Presented,
			float64(t.BytesWritten()-bytes0)/float64(frames),
			float64(st.PixelBytes-st0.PixelBytes)/float64(frames),
			float64(st.Transmits-st0.Transmits)/float64(frames),
			float64(cpu.Microseconds())/1000/float64(frames),
			float64((st.EncodeTime-st0.EncodeTime).Microseconds())/1000/float64(frames),
			rex*1000/float64(frames),
			st.Errors-st0.Errors)
	}
	var report strings.Builder
	fmt.Fprintf(&report, "term-demo bench %dx%d, %s via %s, terminal %q\n", w, h, s.Stats().Strategy, s.Stats().Medium, t.Caps().Version)
	run := func(name string) bool { return phase == "all" || phase == name }
	if run("idle") {
		cpu0 := cpuTime()
		time.Sleep(time.Duration(n) * time.Second / 30)
		fmt.Fprintf(&report, "%-28s %d frame times  cpu %6.3f ms/frame time\n", "idle", n,
			float64((cpuTime()-cpu0).Microseconds())/1000/float64(n))
	}
	if run("full") {
		report.WriteString(measure("full frame", func(i int) {
			if i%2 == 0 {
				s.Present(b)
			} else {
				s.Present(a)
			}
		}))
	}
	cur := benchFrame(w, h, 0)
	if run("damage") {
		report.WriteString(measure("64x64 damage", func(i int) {
			// The surface copies the damaged pixels out when it sends, and each frame waits for the
			// previous one, so painting the same buffer in place is safe and keeps renderer-side
			// copying out of the measurement.
			r := term.Rect{X: 200 + (i%16)*80, Y: 300, W: 64, H: 64}
			for y := r.Y; y < r.Y+r.H; y++ {
				for x := r.X; x < r.X+r.W; x++ {
					cur.Pix[(y*w+x)*4] = byte(i * 40)
				}
			}
			s.Present(cur, r)
		}))
	}
	if run("strip") {
		report.WriteString(measure("1600x40 strip damage", func(i int) {
			r := term.Rect{X: 0, Y: 600 + (i%10)*40, W: w, H: 40}
			for y := r.Y; y < r.Y+r.H; y++ {
				for x := r.X; x < r.X+r.W; x++ {
					cur.Pix[(y*w+x)*4+1] = byte(i * 40)
				}
			}
			s.Present(cur, r)
		}))
	}
	if run("scroll") {
		// A window sliding 40px a frame over a tall document, as a chat transcript scrolls. The
		// frame points into the document (Stride), so the renderer copies nothing.
		doc := benchFrame(w, h+n*40, 2)
		for y := 0; y < doc.Height; y += 24 {
			for x := 40; x < w-40; x++ {
				doc.Pix[(y*w+x)*4+2] = byte(y)
			}
		}
		s.Present(term.Frame{Pix: doc.Pix, Width: w, Height: h})
		s.Flush(2 * time.Second)
		report.WriteString(measure("scroll 40px", func(i int) {
			top := (i + 1) * 40
			s.Present(term.Frame{Pix: doc.Pix[top*w*4:], Width: w, Height: h, Stride: w * 4})
		}))
		fmt.Fprintf(&report, "%-28s %d of %d frames moved inside the terminal\n", "", s.Stats().Scrolls, n)
	}
	if run("same") {
		report.WriteString(measure("whole damage, no change", func(int) { s.Present(cur) }))
	}
	return report.String()
}

func benchFrame(w, h, seed int) term.Frame {
	pix := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			i := (y*w + x) * 4
			pix[i], pix[i+1], pix[i+2], pix[i+3] = byte(x+seed*17), byte(y*3+seed), byte(x^y), 255
		}
	}
	return term.Frame{Pix: pix, Width: w, Height: h}
}

// terminalCPU is the CPU seconds used so far by the processes in TERMINAL_PIDS (comma-separated),
// so a bench can say what the terminal spent drawing; 0 without it.
func terminalCPU() float64 {
	pids := os.Getenv("TERMINAL_PIDS")
	if pids == "" {
		return 0
	}
	out, err := exec.Command("ps", "-o", "cputime=", "-p", pids).Output()
	if err != nil {
		return 0
	}
	total := 0.0
	for _, line := range strings.Fields(string(out)) {
		parts := strings.Split(line, ":")
		secs := 0.0
		for _, p := range parts {
			v, _ := strconv.ParseFloat(p, 64)
			secs = secs*60 + v
		}
		total += secs
	}
	return total
}

func cpuTime() time.Duration {
	var ru syscall.Rusage
	syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}
