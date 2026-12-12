package pixel

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
)

func TestLayoutMatchesPixelGUI(t *testing.T) {
	// Read from PixelGUI in a Rex pane: a 16 px cell gives basePx 12.121212005615234.
	if got := BasePx(16); got != 12.121212005615234 {
		t.Fatalf("BasePx(16) = %v", got)
	}
	if got := PageZoom(BasePx(16), 2); math.Abs(got-0.46620046) > 1e-6 {
		t.Fatalf("PageZoom = %v", got)
	}
	if w, h := CSSSize(641, 385, 2); w != 320 || h != 192 {
		t.Fatalf("CSSSize = %d×%d", w, h)
	}
	if w, h := SnapToCSSGrid(641, 385, 2); w != 640 || h != 384 {
		t.Fatalf("SnapToCSSGrid = %d×%d", w, h)
	}
	if got := ZoomFactor(ZoomLevel(0.75)); math.Abs(got-0.75) > 1e-12 {
		t.Fatalf("zoom round trip %v", got)
	}
}

func TestStepZoom(t *testing.T) {
	cases := []struct {
		from float64
		dir  int
		want float64
	}{{1, 1, 1.1}, {1, -1, 0.9}, {0.466, 1, 0.5}, {0.466, -1, 0.33}, {5, 1, 5}, {0.25, -1, 0.25}, {3, 0, 1}}
	for _, c := range cases {
		if got := StepZoom(c.from, c.dir); got != c.want {
			t.Errorf("StepZoom(%v, %d) = %v, want %v", c.from, c.dir, got, c.want)
		}
	}
	if got := ScaleZoom(0.466, 2); got != 0.932 {
		t.Errorf("ScaleZoom = %v", got)
	}
}

func TestCellZoomFollower(t *testing.T) {
	var f CellZoomFollower
	if _, ok := f.Ratio(384, 16, BasePx(16)); ok {
		t.Fatal("first size gave a ratio")
	}
	if _, ok := f.Ratio(400, 16, BasePx(16)); ok {
		t.Fatal("same font gave a ratio")
	}
	r, ok := f.Ratio(400, 20, BasePx(20)) // bigger font: fewer rows
	if !ok || math.Abs(r-1.25) > 1e-6 {
		t.Fatalf("ratio %v %v", r, ok)
	}
}

type recorder struct {
	scale  float64
	keys   []Key
	mice   []Mouse
	wheels []Wheel
	texts  []string
	board  string
}

func (r *recorder) Scale() float64           { return r.scale }
func (r *recorder) Focus()                   {}
func (r *recorder) Mouse(m Mouse)            { r.mice = append(r.mice, m) }
func (r *recorder) Wheel(w Wheel)            { r.wheels = append(r.wheels, w) }
func (r *recorder) Key(k Key)                { r.keys = append(r.keys, k) }
func (r *recorder) InsertText(s string)      { r.texts = append(r.texts, s) }
func (r *recorder) WritePasteboard(s string) { r.board = s }
func (r *recorder) ReadPasteboard() string   { return r.board }

func TestKeys(t *testing.T) {
	r := &recorder{scale: 2}
	in := NewInput(r)
	in.Key(term.KeyEvent{Key: "a", Kind: term.KeyPress, Text: "A", Mods: term.Mods{Shift: true}})
	in.Key(term.KeyEvent{Key: "a", Kind: term.KeyRelease, Mods: term.Mods{Shift: true}})
	want := []Key{
		{Type: "rawKeyDown", Key: "A", Code: "KeyA", WindowsVirtualKeyCode: 65, Modifiers: cdpShift},
		{Type: "char", Key: "A", Code: "KeyA", WindowsVirtualKeyCode: 65, Modifiers: cdpShift, Text: "A", UnmodifiedText: "A"},
		{Type: "keyUp", Key: "A", Code: "KeyA", WindowsVirtualKeyCode: 65, Modifiers: cdpShift},
	}
	if !reflect.DeepEqual(r.keys, want) {
		t.Fatalf("shift+a:\n got %+v\nwant %+v", r.keys, want)
	}

	r.keys = nil
	in.Key(term.KeyEvent{Key: "/", Kind: term.KeyPress, Text: "?", Mods: term.Mods{Shift: true}})
	if r.keys[0].Key != "?" || r.keys[0].Code != "Slash" || r.keys[0].WindowsVirtualKeyCode != 191 || r.keys[1].Text != "?" {
		t.Fatalf("shift+/: %+v", r.keys)
	}

	r.keys = nil
	in.Key(term.KeyEvent{Key: "c", Kind: term.KeyPress, Mods: term.Mods{Ctrl: true}})
	if len(r.keys) != 1 || r.keys[0].Modifiers != cdpCtrl {
		t.Fatalf("ctrl+c sent %+v", r.keys)
	}

	r.keys = nil
	in.Key(term.KeyEvent{Key: "enter", Kind: term.KeyPress, Text: "\r"})
	if len(r.keys) != 2 || r.keys[1].Text != "\r" || r.keys[0].NativeVirtualKeyCode != 13 {
		t.Fatalf("enter: %+v", r.keys)
	}

	r.keys = nil
	in.Key(term.KeyEvent{Key: "left", Kind: term.KeyPress, Mods: term.Mods{Alt: true}})
	if len(r.keys) != 1 || !reflect.DeepEqual(r.keys[0].Commands, []string{"moveWordLeft"}) {
		t.Fatalf("alt+left: %+v", r.keys)
	}

	r.keys = nil
	in.Key(term.KeyEvent{Key: "unknown", Kind: term.KeyPress, Text: "日本"})
	if len(r.keys) != 0 || !reflect.DeepEqual(r.texts, []string{"日本"}) {
		t.Fatalf("IME text: keys %+v texts %+v", r.keys, r.texts)
	}
}

func TestPointerAndWheel(t *testing.T) {
	r := &recorder{scale: 2}
	in := NewInput(r)
	now := time.Unix(0, 0)
	in.now = func() time.Time { return now }
	in.Pointer(term.MouseEvent{Kind: term.MouseDown, Button: term.ButtonLeft, X: 201, Y: 99})
	in.Pointer(term.MouseEvent{Kind: term.MouseUp, Button: term.ButtonLeft, X: 201, Y: 99})
	now = now.Add(200 * time.Millisecond)
	in.Pointer(term.MouseEvent{Kind: term.MouseDown, Button: term.ButtonLeft, X: 202, Y: 100})
	got := r.mice[2]
	if got.X != 101 || got.Y != 50 || got.ClickCount != 2 || got.Flags&FlagLeftButton == 0 {
		t.Fatalf("double click: %+v", got)
	}
	in.Wheel(term.WheelEvent{X: 10, Y: 10, DeltaY: 16})
	if w := r.wheels[0]; w.DeltaY != -WheelDetentPx || w.WheelTicksY != -1 || w.Precise {
		t.Fatalf("notch: %+v", w)
	}
	in.Wheel(term.WheelEvent{X: 10, Y: 10, DeltaY: 3, Precise: true})
	in.Wheel(term.WheelEvent{X: 10, Y: 10, DeltaY: 3, Precise: true})
	// 3 pane pixels at scale 2 is 1.5 CSS pixels: whole pixels go out, the half carries over.
	if len(r.wheels) != 3 || r.wheels[1].DeltaY != -1 || r.wheels[2].DeltaY != -2 || !r.wheels[1].Precise {
		t.Fatalf("precise: %+v", r.wheels)
	}
}

func TestPaste(t *testing.T) {
	r := &recorder{scale: 2}
	NewInput(r).Paste("hi")
	if r.board != "hi" || len(r.keys) != 2 || r.keys[0].Commands[0] != "Paste" || r.keys[0].Modifiers != cdpMeta {
		t.Fatalf("paste: %q %+v", r.board, r.keys)
	}
}

func TestMenu(t *testing.T) {
	items := MenuItems(MenuParams{Editable: true, SelectionText: " word ", LinkURL: "https://x"})
	var ids []string
	for _, i := range items {
		ids = append(ids, i.ID)
	}
	if !reflect.DeepEqual(ids, []string{"back", "forward", "reload", "copy", "paste", "open-link", "copy-link"}) {
		t.Fatalf("items %v", ids)
	}
	g := LayOutMenu(items, 630, 10, 640, 384, BasePx(16))
	if g.RowHeight != 19 || g.Left+g.Width != 640-4 || g.Height != 7*19 {
		t.Fatalf("geometry %+v", g)
	}
	if g.Row(g.Left+1, g.Top+19) != 1 || g.Row(0, 0) != -1 {
		t.Fatal("hit test")
	}
}

func TestThemeAndCursor(t *testing.T) {
	bg, fg := term.RGBA{255, 255, 255, 255}, term.RGBA{0, 0, 0, 255}
	theme := ThemeOf(term.Colors{Background: &bg, Foreground: &fg})
	if theme == nil || theme.Background != [3]int{255, 255, 255} || theme.ANSI[0] != nil {
		t.Fatalf("theme %+v", theme)
	}
	if Dark(Background(term.Colors{})) != true || Dark("#ffffff") {
		t.Fatal("colour scheme")
	}
	if CursorShape(CursorName(2)) != "pointer" || CursorShape(CursorName(3)) != "text" || CursorShape(CursorName(18)) != "ew-resize" {
		t.Fatal("cursors")
	}
}
