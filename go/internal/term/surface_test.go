package term

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term/kittysim"
)

func TestEncoderGolden(t *testing.T) {
	var g graphicsWriter
	g.moveTo(0, 0)
	g.transmitAndPlace(1, 1, 1600, 1200, 0, 0, 1, MediumShm, []byte("/px-1-0"), QuietAll)
	g.editFrame(1, Rect{200, 300, 64, 64}, MediumShm, []byte("/px-1-1"), QuietErrors)
	g.transmitAndPlace(7, 1, 256, 256, 3, 5, 0, MediumShm, []byte("/a"), QuietNone)
	g.deleteImage(7)
	g.deleteAll()
	want := "\x1b[1;1H" +
		"\x1b_Ga=T,f=32,s=1600,v=1200,i=1,p=1,C=1,z=1,t=s,q=2;L3B4LTEtMA==\x1b\\" +
		"\x1b_Ga=f,f=32,i=1,r=1,X=1,x=200,y=300,s=64,v=64,t=s,q=1;L3B4LTEtMQ==\x1b\\" +
		"\x1b_Ga=T,f=32,s=256,v=256,i=7,p=1,X=3,Y=5,C=1,z=0,t=s,q=0;L2E=\x1b\\" +
		"\x1b_Ga=d,d=I,i=7,q=2\x1b\\" +
		"\x1b_Ga=d,d=A,q=2\x1b\\"
	if got := string(g.out); got != want {
		t.Fatalf("got\n%q\nwant\n%q", got, want)
	}
}

func TestEncoderDirectChunks(t *testing.T) {
	var g graphicsWriter
	pix := bytes.Repeat([]byte{1, 2, 3, 4}, 2000) // 8000 bytes, 10668 base64: three chunks
	g.transmitAndPlace(9, 1, 100, 20, 0, 0, 0, MediumDirect, pix, QuietAll)
	out := string(g.out)
	if n := strings.Count(out, "\x1b_G"); n != 3 {
		t.Fatalf("%d chunks, want 3: %q", n, out[:200])
	}
	if !strings.Contains(out, ",t=d,q=2,m=1;") || !strings.Contains(out, "\x1b_Gq=2,m=1;") || !strings.Contains(out, "\x1b_Gq=2,m=0;") {
		t.Fatalf("chunk keys wrong: %q", out)
	}
	sim := kittysim.New(20, 10, 10, 20)
	sim.Write(g.out)
	if img := sim.Images[9]; img == nil || !bytes.Equal(img.Pix, pix) {
		t.Fatal("simulated terminal did not rebuild the chunked image")
	}
}

func TestEncoderTmux(t *testing.T) {
	g := graphicsWriter{tmux: true}
	g.deleteImage(3)
	if got, want := string(g.out), "\x1bPtmux;\x1b\x1b_Ga=d,d=I,i=3,q=2\x1b\x1b\\\x1b\\"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	sim := kittysim.New(10, 10, 10, 10)
	var g2 = graphicsWriter{tmux: true}
	g2.transmitAndPlace(4, 1, 1, 1, 0, 0, 0, MediumDirect, []byte{9, 8, 7, 255}, QuietAll)
	sim.Write(g2.out)
	if sim.Images[4] == nil {
		t.Fatal("tmux-wrapped transmit not understood")
	}
}

func TestCopyBGRAToRGBA(t *testing.T) {
	// 3x2 image with a stride of 16 bytes (one pixel of padding per row).
	src := []byte{
		1, 2, 3, 255, 4, 5, 6, 255, 7, 8, 9, 255, 0xee, 0xee, 0xee, 0xee,
		10, 11, 12, 128, 13, 14, 15, 0, 50, 100, 150, 200, 0xee, 0xee, 0xee, 0xee,
	}
	dst := make([]byte, 3*2*4)
	copyBGRAToRGBA(dst, src, 16, Rect{0, 0, 3, 2}, false)
	want := []byte{3, 2, 1, 255, 6, 5, 4, 255, 9, 8, 7, 255, 12, 11, 10, 128, 15, 14, 13, 0, 150, 100, 50, 200}
	if !bytes.Equal(dst, want) {
		t.Fatalf("got %v", dst)
	}
	// A sub-rectangle, unpremultiplied.
	dst = make([]byte, 2*1*4)
	copyBGRAToRGBA(dst, src, 16, Rect{1, 1, 2, 1}, true)
	want = []byte{15, 14, 13, 0, 191, 127, 63, 200}
	if !bytes.Equal(dst, want) {
		t.Fatalf("premultiplied: got %v want %v", dst, want)
	}
}

func TestMergeRects(t *testing.T) {
	got := mergeRects([]Rect{{0, 0, 10, 10}, {10, 0, 10, 10}, {100, 100, 5, 5}})
	if len(got) != 2 || got[0] != (Rect{0, 0, 20, 10}) || got[1] != (Rect{100, 100, 5, 5}) {
		t.Fatalf("got %v", got)
	}
	var many []Rect
	for i := range 40 {
		many = append(many, Rect{i * 10, i * 10, 2, 2})
	}
	if got := mergeRects(many); len(got) > 16 {
		t.Fatalf("%d rects left", len(got))
	}
}

// fakeTerminal is the far side of a pty, played by kittysim.
type fakeTerminal struct {
	t      *testing.T
	master *os.File
	slave  *os.File
	mu     sync.Mutex
	sim    *kittysim.Screen
	read   int64
	raw    bytes.Buffer
}

func newFakeTerminal(t *testing.T, cols, rows, cellW, cellH int) *fakeTerminal {
	master, slave, err := OpenPty()
	if err != nil {
		t.Fatal(err)
	}
	SetWinsize(master.Fd(), Winsize{Rows: uint16(rows), Cols: uint16(cols), XPixel: uint16(cols * cellW), YPixel: uint16(rows * cellH)})
	f := &fakeTerminal{t: t, master: master, slave: slave, sim: kittysim.New(cols, rows, cellW, cellH)}
	f.sim.ReadShm = ReadSharedMemory
	f.sim.Reply = func(b []byte) { master.Write(b) }
	go func() {
		buf := make([]byte, 1<<20)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				f.mu.Lock()
				f.raw.Write(buf[:n])
				f.sim.Write(buf[:n])
				f.read += int64(n)
				f.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	return f
}

// settle waits until the fake has read everything the terminal wrote.
func (f *fakeTerminal) settle(term *Terminal) {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		done := f.read >= term.BytesWritten()
		f.mu.Unlock()
		if done {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	f.t.Fatalf("fake terminal read %d of %d bytes", f.read, term.BytesWritten())
}

func (f *fakeTerminal) close() {
	f.slave.Close()
	f.master.Close()
}

// waitPresented waits for the surface to send n frames.
func waitPresented(t *testing.T, s *Surface, n int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for s.Stats().Presented < n {
		if time.Now().After(deadline) {
			t.Fatalf("presented %d of %d", s.Stats().Presented, n)
		}
		time.Sleep(time.Millisecond)
	}
}

// pattern makes a BGRA frame whose pixels depend on seed.
func pattern(w, h, seed int) Frame {
	pix := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			i := (y*w + x) * 4
			pix[i], pix[i+1], pix[i+2], pix[i+3] = byte(x+seed), byte(y*3+seed), byte(x^y+seed), 255
		}
	}
	return Frame{Pix: pix, Width: w, Height: h}
}

func paint(f Frame, r Rect, seed int) {
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			i := (y*f.Width + x) * 4
			f.Pix[i], f.Pix[i+1], f.Pix[i+2] = byte(seed), byte(255-seed), byte(x*y)
		}
	}
}

// checkShown compares the simulated pane with the frame placed at cell (col, row).
func checkShown(t *testing.T, ft *fakeTerminal, f Frame, col, row int) {
	t.Helper()
	ft.mu.Lock()
	img := ft.sim.Render()
	ft.mu.Unlock()
	ox, oy := col*ft.sim.CellW, row*ft.sim.CellH
	for y := range f.Height {
		for x := range f.Width {
			i := (y*f.Width + x) * 4
			want := [4]byte{f.Pix[i+2], f.Pix[i+1], f.Pix[i], f.Pix[i+3]}
			o := img.PixOffset(ox+x, oy+y)
			got := [4]byte(img.Pix[o : o+4])
			if got != want {
				t.Fatalf("pixel %d,%d: got %v want %v", x, y, got, want)
			}
		}
	}
	_ = image.Point{}
}

func openFake(t *testing.T, opts Options) (*Terminal, *fakeTerminal) {
	ft := newFakeTerminal(t, 80, 40, 8, 16)
	opts.In, opts.Out = ft.slave, ft.slave
	opts.KeepSignals = true
	term, err := Open(opts)
	if err != nil {
		t.Fatal(err)
	}
	return term, ft
}

func TestOpenProbesAndRestores(t *testing.T) {
	term, ft := openFake(t, Options{KeyEventTypes: true})
	defer ft.close()
	caps := term.Caps()
	if !caps.Graphics || caps.Medium != MediumShm || !caps.FrameEdits || !caps.Compose || !caps.KittyKeyboard ||
		!caps.PixelMouse || !caps.SyncOutput || caps.KittyPaste || caps.Version != "kittysim" {
		t.Fatalf("caps %+v", caps)
	}
	if c := term.Colors(); c.Background == nil || *c.Background != (RGBA{0x20, 0x20, 0x20, 255}) || c.Palette[15] == nil {
		t.Fatalf("colours %+v", c)
	}
	if s := term.Size(); s != (ResizeEvent{Cols: 80, Rows: 40, Width: 640, Height: 640, CellWidth: 8, CellHeight: 16}) {
		t.Fatalf("size %+v", s)
	}
	s := term.NewSurface(SurfaceOptions{})
	s.Present(pattern(64, 32, 1))
	waitPresented(t, s, 1)
	ft.settle(term) // the terminal reads the frame before Close unlinks what it never consumed
	term.Close()
	ft.settle(term)
	ft.mu.Lock()
	defer ft.mu.Unlock()
	raw := ft.raw.String()
	if !strings.HasPrefix(raw, modesOn+"\x1b[>27u") {
		t.Fatalf("setup %q", raw[:80])
	}
	if !strings.HasSuffix(raw, "\x1b[<u"+modesOff) {
		t.Fatalf("restore %q", raw[len(raw)-120:])
	}
	if len(ft.sim.Images) != 0 || len(ft.sim.Placements) != 0 {
		t.Fatalf("images left after close: %d", len(ft.sim.Images))
	}
	if len(ft.sim.Errors) != 0 {
		t.Fatalf("terminal errors: %v", ft.sim.Errors)
	}
}

func TestSurfaceStrategies(t *testing.T) {
	for _, c := range []struct {
		strategy Strategy
		medium   Medium
	}{
		{StrategyFrameEdits, 0},
		{StrategyTiles, 0},
		{StrategyFrameEdits, MediumDirect},
		{StrategyFrameEdits, MediumTempFile},
		{StrategyTiles, MediumDirect},
	} {
		name := fmt.Sprintf("%v %v", c.strategy, c.medium)
		if c.medium == 0 {
			name = fmt.Sprintf("%v auto", c.strategy)
		}
		t.Run(name, func(t *testing.T) {
			term, ft := openFake(t, Options{Medium: c.medium})
			defer ft.close()
			defer term.Close()
			s := term.NewSurface(SurfaceOptions{Col: 2, Row: 1, Strategy: c.strategy, Quiet: QuietNone, MaxFPS: 1000, TileSize: 100})
			f := pattern(300, 250, 7)
			s.Present(f)
			waitPresented(t, s, 1)
			ft.settle(term)
			checkShown(t, ft, f, 2, 1)

			// Small damage: only the damaged pixels (frame edits) or tile (tiles) go out.
			before := s.Stats()
			d := Rect{120, 40, 30, 20}
			paint(f, d, 9)
			s.Present(f, d)
			waitPresented(t, s, 2)
			ft.settle(term)
			checkShown(t, ft, f, 2, 1)
			sent := s.Stats().PixelBytes - before.PixelBytes
			if c.strategy == StrategyFrameEdits && sent != int64(d.Area()*4) {
				t.Fatalf("frame edit sent %d bytes for %d pixels", sent, d.Area())
			}
			if c.strategy == StrategyTiles && sent != 100*100*4 {
				t.Fatalf("tiles sent %d bytes, want one 100px tile", sent)
			}

			// Two separate rects and a whole frame.
			d1, d2 := Rect{0, 0, 10, 10}, Rect{290, 240, 10, 10}
			paint(f, d1, 1)
			paint(f, d2, 2)
			s.Present(f, d1, d2)
			waitPresented(t, s, 3)
			f2 := pattern(300, 250, 99)
			s.Present(f2)
			waitPresented(t, s, 4)
			ft.settle(term)
			checkShown(t, ft, f2, 2, 1)

			// A new size replaces the image.
			f3 := pattern(120, 90, 3)
			s.Present(f3)
			waitPresented(t, s, 5)
			ft.settle(term)
			ft.mu.Lock()
			errs := ft.sim.Errors
			ft.mu.Unlock()
			if len(errs) != 0 {
				t.Fatalf("terminal errors: %v", errs)
			}
			checkShown(t, ft, f3, 2, 1)
			// The terminal has read every transmit by now, but its answers are still on their
			// way back through the pty and the parser.
			st := s.Stats()
			for deadline := time.Now().Add(5 * time.Second); st.Acks+st.Errors < st.Transmits && time.Now().Before(deadline); st = s.Stats() {
				time.Sleep(time.Millisecond)
			}
			if st.Acks != st.Transmits || st.Errors != 0 {
				t.Fatalf("acks %d of %d transmits, errors %d", st.Acks, st.Transmits, st.Errors)
			}
		})
	}
}

func TestSurfaceCoalesces(t *testing.T) {
	term, ft := openFake(t, Options{})
	defer ft.close()
	defer term.Close()
	s := term.NewSurface(SurfaceOptions{MaxFPS: 5})
	var released int
	var mu sync.Mutex
	s.Present(pattern(50, 50, 0))
	waitPresented(t, s, 1)
	last := pattern(50, 50, 0)
	for i := range 20 {
		// Each frame is the previous one with one more small square painted.
		f := Frame{Pix: append([]byte(nil), last.Pix...), Width: 50, Height: 50}
		paint(f, Rect{i * 2, i * 2, 2, 2}, i)
		f.Release = func() { mu.Lock(); released++; mu.Unlock() }
		last = f
		s.Present(f, Rect{i * 2, i * 2, 2, 2})
	}
	time.Sleep(300 * time.Millisecond)
	ft.settle(term)
	st := s.Stats()
	if st.Presented > 4 || st.Coalesced < 17 {
		t.Fatalf("stats %+v", st)
	}
	mu.Lock()
	if released != 20 {
		t.Fatalf("released %d of 20 frames", released)
	}
	mu.Unlock()
	checkShown(t, ft, last, 0, 0)
}

func TestTerminalEvents(t *testing.T) {
	term, ft := openFake(t, Options{KeyEventTypes: true})
	defer ft.close()
	defer term.Close()
	ft.master.Write([]byte("\x1b[97;;97u\x1b[<0;10;20M\x1b[I\x1b[200~pasted\x1b[201~\x1b[48;30;100;600;1000t"))
	want := []Event{
		KeyEvent{Key: "a", Code: 97, Text: "a"},
		MouseEvent{Kind: MouseDown, Button: ButtonLeft, X: 9, Y: 19, Col: 1, Row: 1},
		FocusEvent{Focused: true},
		PasteEvent{Text: "pasted"},
		ResizeEvent{Cols: 100, Rows: 30, Width: 1000, Height: 600, CellWidth: 10, CellHeight: 20},
	}
	for i, w := range want {
		select {
		case e := <-term.Events():
			if fmt.Sprint(e) != fmt.Sprint(w) {
				t.Fatalf("event %d: got %#v want %#v", i, e, w)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("event %d never came", i)
		}
	}
	// A lone ESC becomes the escape key after a pause.
	ft.master.Write([]byte("\x1b"))
	select {
	case e := <-term.Events():
		if k, ok := e.(KeyEvent); !ok || k.Key != "escape" {
			t.Fatalf("got %#v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("escape never came")
	}
	// A colour scheme change re-reads the colours.
	ft.master.Write([]byte("\x1b[?997;2n"))
	gotScheme, gotColors := false, false
	timeout := time.After(2 * time.Second)
	for !gotColors {
		select {
		case e := <-term.Events():
			switch e.(type) {
			case ColorSchemeEvent:
				gotScheme = true
			case ColorsEvent:
				gotColors = true
			}
		case <-timeout:
			t.Fatal("no colours after a scheme change")
		}
	}
	if !gotScheme {
		t.Fatal("scheme event missing")
	}
}

func TestSurfaceTrimsDamage(t *testing.T) {
	term, ft := openFake(t, Options{})
	defer ft.close()
	defer term.Close()
	s := term.NewSurface(SurfaceOptions{MaxFPS: 1000})
	f := pattern(200, 100, 1)
	s.Present(f)
	s.Flush(time.Second)

	// Damage over pixels that did not change sends nothing.
	s.Present(f, Rect{0, 0, 200, 50})
	s.Flush(time.Second)
	if st := s.Stats(); st.Unchanged != 1 || st.Transmits != 1 {
		t.Fatalf("unchanged damage: %+v", st)
	}

	// A whole-frame present where only a small square changed sends only that square.
	g := Frame{Pix: append([]byte(nil), f.Pix...), Width: 200, Height: 100}
	paint(g, Rect{50, 20, 7, 5}, 3)
	before := s.Stats().PixelBytes
	s.Present(g)
	s.Flush(time.Second)
	if sent := s.Stats().PixelBytes - before; sent != 7*5*4 {
		t.Fatalf("sent %d bytes for a 7x5 change", sent)
	}
	ft.settle(term)
	checkShown(t, ft, g, 0, 0)

	// With NoDiff the damage is trusted.
	s2 := term.NewSurface(SurfaceOptions{MaxFPS: 1000, NoDiff: true, Row: 10})
	s2.Present(f)
	s2.Flush(time.Second)
	s2.Present(f, Rect{0, 0, 10, 10})
	s2.Flush(time.Second)
	if st := s2.Stats(); st.Transmits != 2 {
		t.Fatalf("NoDiff: %+v", st)
	}
}

func TestDiffSpan(t *testing.T) {
	a := make([]byte, 40)
	b := make([]byte, 40)
	if lo, _ := diffSpan(a, b); lo != -1 {
		t.Fatal("equal rows differ")
	}
	b[13] = 1
	b[22] = 1
	if lo, hi := diffSpan(a, b); lo != 12 || hi != 24 {
		t.Fatalf("got %d..%d", lo, hi)
	}
}

// scrolled draws a tall "document" and returns the window of it starting at top.
func scrolled(doc Frame, top, h int) Frame {
	f := Frame{Width: doc.Width, Height: h, Pix: make([]byte, doc.Width*h*4)}
	copy(f.Pix, doc.Pix[top*doc.Width*4:][:doc.Width*h*4])
	return f
}

func TestSurfaceScrolls(t *testing.T) {
	term, ft := openFake(t, Options{})
	defer ft.close()
	defer term.Close()
	s := term.NewSurface(SurfaceOptions{MaxFPS: 1000})
	doc := pattern(240, 900, 5)
	for y := 0; y < 900; y += 37 {
		paint(doc, Rect{10, y, 200, 3}, y) // "text lines" so rows are distinct
	}
	shown := scrolled(doc, 100, 300)
	s.Present(shown)
	s.Flush(time.Second)
	for _, top := range []int{140, 220, 160, 400, 395} { // down, down, up, far, up a little
		before := s.Stats()
		shown = scrolled(doc, top, 300)
		s.Present(shown) // no damage given: the surface works it out
		s.Flush(time.Second)
		ft.settle(term)
		checkShown(t, ft, shown, 0, 0)
		st := s.Stats()
		moved := top - (map[int]int{140: 100, 220: 140, 160: 220, 400: 160, 395: 400})[top]
		sent := st.PixelBytes - before.PixelBytes
		if abs(moved) < 300/2 && (st.Scrolls != before.Scrolls+1 || sent > int64(abs(moved)*240*4)) {
			t.Fatalf("scroll by %d: scrolls %d, sent %d bytes (exposed rows are %d bytes)", moved, st.Scrolls-before.Scrolls, sent, abs(moved)*240*4)
		}
	}
	ft.mu.Lock()
	defer ft.mu.Unlock()
	if len(ft.sim.Errors) != 0 {
		t.Fatalf("terminal errors: %v", ft.sim.Errors)
	}
}
