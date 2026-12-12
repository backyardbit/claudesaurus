//go:build skia && darwin

package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

func scene(t *testing.T, kids ...*Node) *Scene {
	t.Helper()
	env, err := style.Load("../../../dist/ui/assets")
	if err != nil {
		t.Fatal(err)
	}
	s := &Scene{Root: El("html", "", El("body", "", kids...)), Env: env, Zoom: 1, Backend: paint.CPU}
	t.Cleanup(s.Close)
	return s
}

func frame(t *testing.T, s *Scene) []term.Rect {
	t.Helper()
	_, d, _, err := s.Frame(400, 300, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestInputAndDamage(t *testing.T) {
	a, b := El("button", "status-button", Text("A")), El("button", "status-button", Text("B"))
	a.Key, b.Key = "a", "b"
	s := scene(t, El("div", "composer-status", a, b))
	frame(t, s)
	if got := frame(t, s); len(got) != 0 {
		t.Fatal(got)
	}
	var order []string
	s.Root.Capture = func(e *Event) {
		if e.Type == "click" {
			order = append(order, "capture")
		}
	}
	a.Handler = func(e *Event) {
		if e.Type == "click" {
			order = append(order, "target")
		}
	}
	s.Root.Handler = func(e *Event) {
		if e.Type == "click" {
			order = append(order, "bubble")
		}
	}
	var cursor string
	s.Input.Cursor = func(c string) { cursor = c }
	for _, kind := range []term.MouseKind{term.MouseMove, term.MouseDown, term.MouseUp} {
		s.Handle(term.MouseEvent{X: int(a.X) + 1, Y: int(a.Y) + 1, Kind: kind, Button: term.ButtonLeft})
		if kind == term.MouseDown && !a.Active {
			t.Fatal("missing active")
		}
	}
	if !a.Hover || a.Active || !a.Focus || a.FocusVisible || cursor != "pointer" || strings.Join(order, " ") != "capture target bubble" {
		t.Fatal(order, cursor, a.Hover, a.Focus)
	}
	if d := frame(t, s); len(d) == 0 || d[0].W >= 400 {
		t.Fatal(d)
	}
	s.Handle(term.KeyEvent{Key: "tab"})
	if !b.FocusVisible || a.Focus {
		t.Fatal("tab focus")
	}
	first := El("button", "")
	first.Key = "b"
	parent := Reconcile(b.Parent, El("div", "", first))
	if parent.Kids[0] != b || !b.FocusVisible {
		t.Fatal("keyed state lost")
	}
}

func TestSelectionScrollAndClip(t *testing.T) {
	a, b := Text("one"), Text("two")
	panel := El("div", "", El("div", "", a), El("div", "", b), El("div", "", Text("three")), El("div", "", Text("four")))
	panel.Inline = map[string]string{"height": "50px", "overflow-y": "auto"}
	s := scene(t, panel)
	frame(t, s)
	var copied string
	s.Input.Copy = func(v string) { copied = v }
	for _, e := range []term.MouseEvent{{Kind: term.MouseDown, Button: term.ButtonLeft, X: 0, Y: 10}, {Kind: term.MouseMove, X: 33, Y: 33}, {Kind: term.MouseUp, X: 33, Y: 33}} {
		s.Handle(e)
	}
	s.Handle(term.KeyEvent{Key: "c", Mods: term.Mods{Super: true}})
	if copied != "one\ntwo" {
		t.Errorf("copied %q", copied)
	}
	frame(t, s)
	if a.Frags[0].SelectedW == 0 {
		t.Error("no highlight")
	}
	s.Handle(term.WheelEvent{X: 3, Y: 5, DeltaY: 16})
	if panel.ScrollY != 40 {
		t.Fatal(panel.ScrollY, panel.MaxScrollY)
	}
	frame(t, s)
	if a.Frags[0].Y > 0 || Hit(s.Root, 3, 60) == panel.Kids[3] {
		t.Fatal("scroll clip")
	}
	panel.Kids[0].ScrollIntoView()
	if panel.ScrollY != 0 {
		t.Fatal(panel.ScrollY)
	}
}

func TestUnicode(t *testing.T) {
	if got := gfx.Segments("á👩‍💻", true); len(got) != 2 {
		t.Fatal(got)
	}
	if got := gfx.Segments("中文", false); len(got) != 2 {
		t.Fatal(got)
	}
	a := Text("English العربية עברית 中文 👩‍💻")
	s := scene(t, El("div", "", a))
	frame(t, s)
	if len(a.Frags) == 0 || a.Frags[0].W < 100 {
		t.Fatal(a.Frags)
	}
}

func TestClockAndTheme(t *testing.T) {
	panel := El("div", "side-panel-activity")
	pulse := El("span", "animate-ghost-pulse")
	s := scene(t, panel, pulse)
	s.Env.Dark = true
	frame(t, s)
	if panel.S.Opacity != 0 || s.Root.Vars["--bg"] != "#191724" || s.Root.Computed["color-scheme"] != "dark" {
		t.Fatal(panel.S.Opacity, s.Root.Vars)
	}
	_, _, active, err := s.Frame(400, 300, time.Unix(0, 70e6))
	if err != nil || !active || panel.S.Opacity <= 0 || panel.S.Opacity >= 1 {
		t.Fatal(panel.S.Opacity, err)
	}
	s.Frame(400, 300, time.Unix(1, 300e6))
	if pulse.S.Opacity != .55 || panel.S.Opacity != 1 {
		t.Fatal(pulse.S.Opacity, panel.S.Opacity)
	}
}

func TestGeneratedAndWrappedBoxes(t *testing.T) {
	line := El("div", "compaction-line", Text("Fold"))
	wrap := El("div", "", El("div", ""), El("div", ""))
	wrap.Inline = map[string]string{"display": "flex", "flex-wrap": "wrap", "gap": "8px"}
	for _, kid := range wrap.Kids {
		kid.Inline = map[string]string{"width": "300px", "height": "20px"}
	}
	pre := El("pre", "", Text("  hello\n世界"))
	pre.Inline = map[string]string{"white-space": "pre"}
	row := El("div", "swarm-row", El("div", ""), El("span", "swarm-row-name", Text("name")), El("div", ""), El("div", "swarm-row-sub", Text("second")))
	s := scene(t, line, wrap, pre, row)
	frame(t, s)
	frame(t, s)
	if line.Before == nil || line.After == nil || line.Before.W <= 0 || len(line.Kids) != 3 {
		t.Fatalf("compaction line children %d", len(line.Kids))
	}
	if wrap.H != 48 || wrap.Kids[1].Y-wrap.Kids[0].Y != 28 {
		t.Fatal(wrap.H)
	}
	if f := pre.Kids[0].Frags; len(f) != 3 || f[0].Text != "  hello" ||
		f[1].W != 0 || f[1].X != f[0].X+f[0].W || f[1].Y != f[0].Y ||
		f[2].Text != "世界" || f[2].Y <= f[0].Y {
		t.Fatal(f)
	}
	if row.Kids[1].X != row.Kids[3].X || row.Kids[1].Y >= row.Kids[3].Y {
		t.Fatal("grid placement")
	}
}

func TestScrollAfterContainerSizing(t *testing.T) {
	column := El("div", "column reserve", El("div", "user", Text("send")))
	column.Kids[0].Inline = map[string]string{"height": "130px"}
	scroller := El("div", "scroller", column)
	scroller.Inline = map[string]string{"height": "300px"}
	calls := 0
	scroller.BeforeScroll = func(n *Node) {
		calls++
		n.ScrollBy(0, 8)
	}
	s := scene(t, scroller)
	if _, _, _, err := s.Frame(800, 600, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || scroller.ScrollY != 8 {
		t.Fatalf("%d scroll callbacks, offset %g, max %g", calls, scroller.ScrollY, scroller.MaxScrollY)
	}
}

func TestHorizontalGutterAfterColumnNarrows(t *testing.T) {
	line := El("div", "")
	line.Inline = map[string]string{"height": "20px", "width": "395px"}
	block := El("div", "", line)
	block.Inline = map[string]string{"overflow-x": "auto"}
	panel := El("div", "", block)
	panel.Inline = map[string]string{"height": "15px", "overflow-y": "auto"}
	s := scene(t, panel)
	s.ScrollbarGutter = 10
	frame(t, s)
	if block.W != 390 || block.H != 30 || block.MaxScrollX != 5 || panel.MaxScrollY != 15 {
		t.Fatalf("block %gx%g scroll %g, panel scroll %g", block.W, block.H, block.MaxScrollX, panel.MaxScrollY)
	}
	line.Inline["width"] = "380px"
	frame(t, s)
	if block.H != 20 || block.MaxScrollX != 0 {
		t.Fatalf("stale horizontal track %g, overflow %g", block.H, block.MaxScrollX)
	}
}
