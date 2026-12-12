//go:build skia && native && darwin

package parity

import (
	"bytes"
	"fmt"
	"image"
	"syscall"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/term/kittysim"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

type counted struct {
	paint.Canvas
	reads int
}

func (c *counted) Image() *image.NRGBA { c.reads++; return c.Canvas.Image() }

func workload(t testing.TB, scroll bool) (*ui.Scene, func(int)) {
	t.Helper()
	env, err := style.Load("../../../../dist/ui/assets")
	if err != nil {
		t.Fatal(err)
	}
	env.Width, env.Height = 800, 600
	root := Build(env, false)
	s := &ui.Scene{Root: root, Env: env, Zoom: 2}
	t.Cleanup(s.Close)
	var column, panel, editor *node
	root.Walk(func(n *node) {
		if n.Cls == "column" {
			column = n
		}
		if n.Cls == "scroller" {
			panel = n
		}
		if n.Tag == "textarea" {
			editor = n
		}
	})
	if !scroll {
		// Exercise real key dispatch and the fixture's single-line painter.
		// The application editor isn't part of the core.
		s.Input.Focus(editor, false)
		text := "Ask Claude "
		editor.Handler = func(e *ui.Event) {
			if e.Type != "keypress" {
				return
			}
			if len(text) == len("Ask Claude ")+24 {
				text = "Ask Claude "
			}
			text += e.Input.(term.KeyEvent).Key
			editor.Content = &paint.Placeholder{Text: text, Color: editor.S.Color}
		}
		return s, func(int) { s.Handle(term.KeyEvent{Kind: term.KeyPress, Key: "x"}) }
	}
	column.Kids = nil
	for i := range 80 {
		row := ui.El("div", "mono", ui.Text(fmt.Sprintf("Message %03d   %016x   %016x   %016x", i, uint64(i)*0x9e3779b97f4a7c15, uint64(i)*0x94d049bb133111eb, uint64(i)*0xbf58476d1ce4e5b9)))
		column.Add(row)
	}
	return s, func(i int) {
		dy := 120.
		if i/8%2 == 1 {
			dy = -dy
		}
		if !s.Handle(term.WheelEvent{X: 800, Y: 300, Precise: true, DeltaY: dy}) {
			t.Fatalf("scroll failed at %g of %g", panel.ScrollY, panel.MaxScrollY)
		}
	}
}

func render(t testing.TB, s *ui.Scene) (term.Frame, []term.Rect) {
	f, d, _, err := s.Frame(1600, 1200, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return f, d
}

func TestTileReuse(t *testing.T) {
	s, edit := workload(t, false)
	var c counted
	s.Backend = func(w, h int) (paint.Canvas, error) {
		surface, err := paint.Metal(w, h)
		c.Canvas = surface
		return &c, err
	}
	f, _ := render(t, s)
	before := bytes.Clone(f.Pix)
	if _, d := render(t, s); len(d) != 0 || c.reads != 4 {
		t.Fatal(d, c.reads)
	}
	edit(1)
	next, d := render(t, s)
	if len(d) == 0 || c.reads != 5 || !bytes.Equal(before, f.Pix) {
		t.Fatal(d, c.reads)
	}
	s.Close()
	cold, _ := render(t, s)
	if !bytes.Equal(cold.Pix, next.Pix) {
		t.Fatal("stale cached pixels")
	}
	s.Root.Walk(func(n *node) {
		if n.Tag == "textarea" {
			n.Content = nil
		}
	})
	removed, d := render(t, s)
	if len(d) == 0 || c.reads != 10 {
		t.Fatal("removed text", d, c.reads)
	}
	s.Close()
	cold, _ = render(t, s)
	if !bytes.Equal(cold.Pix, removed.Pix) {
		t.Fatal("stale text after removal")
	}
}

func TestTerminalTransport(t *testing.T) {
	master, slave, err := term.OpenPty()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	term.SetWinsize(master.Fd(), term.Winsize{Cols: 160, Rows: 60, XPixel: 1600, YPixel: 1200})
	screen := kittysim.New(160, 60, 10, 20)
	screen.ReadShm = term.ReadSharedMemory
	screen.Reply = func(b []byte) { master.Write(b) }
	go func() {
		buf := make([]byte, 65536)
		for {
			n, err := master.Read(buf)
			if err != nil {
				return
			}
			screen.Write(buf[:n])
		}
	}()
	tty, err := term.Open(term.Options{In: slave, Out: slave, KeepSignals: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	surface := tty.NewSurface(term.SurfaceOptions{MaxFPS: 1000})
	defer surface.Close()
	for _, name := range []string{"typing", "scroll"} {
		s, step := workload(t, name == "scroll")
		present := func() {
			f, d := render(t, s)
			surface.Present(f, d...)
			if !surface.Flush(time.Second) {
				t.Fatal("flush timed out")
			}
		}
		present()
		before := surface.Stats()
		const frames = 16
		for i := range frames {
			step(i)
			present()
		}
		st := surface.Stats()
		moves := st.Scrolls - before.Scrolls
		t.Logf("%s: %d moves, %v encode/frame, %d bytes/frame", name, moves, (st.EncodeTime-before.EncodeTime)/frames, (st.PixelBytes-before.PixelBytes)/frames)
		if st.Errors > 0 || st.Presented-before.Presented != frames {
			t.Fatal(st)
		}
		if name == "scroll" && moves == 0 {
			t.Fatal("expected terminal scroll moves")
		}
	}
}

func cpu(t testing.TB) time.Duration {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		t.Fatal(err)
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}

func BenchmarkFrame(b *testing.B) {
	for _, name := range []string{"typing", "scroll"} {
		b.Run(name, func(b *testing.B) {
			s, step := workload(b, name == "scroll")
			render(b, s)
			b.ResetTimer()
			start := cpu(b)
			for i := range b.N {
				step(i)
				if _, d := render(b, s); len(d) == 0 {
					b.Fatal("unchanged frame")
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(cpu(b)-start)/float64(b.N)/1e6, "msCPU/frame")
		})
	}
}
