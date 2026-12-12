//go:build darwin && skia && native

package composer

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/parity"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

const rootDir = "../../../../../"
const captures = rootDir + ".tmp/composer/"

type oracle struct {
	Tag, Cls, Text string
	Box            [4]float64
	Lines          [][4]float64
	Children       []*oracle
}

func read(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile(captures + name + ".json")
	if os.IsNotExist(err) && name == "editor" {
		b, err = os.ReadFile("testdata/editor.json")
	}
	if os.IsNotExist(err) {
		t.Skip("Run node go/cmd/ui-composer/oracle.mjs from the repository root")
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func scene(t *testing.T, w *Widget) *ui.Scene {
	env, err := style.Load(rootDir + "dist/ui/assets")
	if err != nil {
		t.Fatal(err)
	}
	env.Width, env.Height = 800, 600
	root := parity.Build(env, false)
	root.Capture = w.Capture
	root.Walk(func(n *node) {
		if n.Cls == "dock" {
			n.Kids = nil
			n.Add(w.Tree())
		}
	})
	s := &ui.Scene{Env: env, Zoom: 2}
	s.Update(root)
	t.Cleanup(s.Close)
	return s
}

func frame(t *testing.T, s *ui.Scene) term.Frame {
	f, _, _, err := s.Frame(1600, 1200, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestChromiumEditor(t *testing.T) {
	var trace []struct {
		Action                     struct{ Type, Cmd, Key, Ime, Insert string }
		Value                      string
		Start, End, Height, Scroll int
	}
	read(t, "editor", &trace)
	w := New(state.NewChat(nil), nil)
	s := scene(t, w)
	frame(t, s)
	for i, step := range trace {
		a := step.Action
		switch {
		case a.Type != "":
			for _, r := range a.Type {
				s.Handle(term.KeyEvent{Key: string(r), Text: string(r)})
			}
		case a.Key == "Backspace":
			s.Handle(term.KeyEvent{Key: "backspace"})
		case a.Key != "":
			s.Handle(term.KeyEvent{Key: "enter", Mods: term.Mods{Shift: true}})
		case a.Ime != "":
			w.Compose(a.Ime, false)
		case a.Insert != "":
			if w.ed.composition != nil {
				w.Compose(a.Insert, true)
			} else {
				s.Handle(term.PasteEvent{Text: a.Insert})
			}
		default:
			key := map[string]term.KeyEvent{
				"moveToBeginningOfDocument":       {Key: "up", Mods: term.Mods{Super: true}},
				"moveWordRightAndModifySelection": {Key: "right", Mods: term.Mods{Shift: true, Alt: true}},
				"deleteForward":                   {Key: "d", Mods: term.Mods{Ctrl: true}},
				"moveToEndOfDocument":             {Key: "down", Mods: term.Mods{Super: true}},
				"moveToLeftEndOfLine":             {Key: "a", Mods: term.Mods{Ctrl: true}},
				"deleteToEndOfLine":               {Key: "k", Mods: term.Mods{Ctrl: true}},
				"selectAll":                       {Key: "a", Mods: term.Mods{Super: true}},
				"moveWordLeft":                    {Key: "left", Mods: term.Mods{Alt: true}},
				"moveRightAndModifySelection":     {Key: "right", Mods: term.Mods{Shift: true}},
				"moveToRightEndOfLine":            {Key: "e", Mods: term.Mods{Ctrl: true}},
				"deleteWordBackward":              {Key: "w", Mods: term.Mods{Ctrl: true}},
				"undo":                            {Key: "z", Mods: term.Mods{Super: true}},
				"redo":                            {Key: "z", Mods: term.Mods{Super: true, Shift: true}},
			}[a.Cmd]
			s.Handle(key)
		}
		frame(t, s)
		e := &w.ed
		lo, hi := e.selection()
		offset := func(pos int) int { return len(utf16.Encode([]rune(e.value[:pos]))) }
		h := int(math.Round(e.node.H / 2))
		scroll := int(math.Round((e.node.H + e.maxScroll(e.node)) / 2))
		if e.value != step.Value || offset(lo) != step.Start || offset(hi) != step.End || h != step.Height || scroll != step.Scroll {
			t.Errorf("step %d got %.25q %d:%d %d/%d want %.25q %d:%d %d/%d", i, e.value, offset(lo), offset(hi), h, scroll, step.Value, step.Start, step.End, step.Height, step.Scroll)
		}
	}
}

func TestComposerParity(t *testing.T) {
	files, _ := filepath.Glob(captures + "*.json")
	if len(files) == 0 {
		t.Skip("Generate captures with go/cmd/ui-composer/oracle.mjs")
	}
	for _, path := range files {
		name := strings.TrimSuffix(filepath.Base(path), ".json")
		if name == "editor" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			var dump struct {
				ScrollHeight int
				Root         *oracle
				Dark         bool
				Viewport     struct{ Width, Height int }
				Messages     []json.RawMessage
				Steps        []struct {
					Run                int64
					Type, Press, Click string
					Paste              *p.PromptImage
				}
			}
			read(t, name, &dump)
			c := state.NewChat(nil)
			now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).UnixMilli() + 400
			for _, step := range dump.Steps {
				now += step.Run + 400
			}
			c.Now = func() int64 { return now }
			w := New(c, nil)
			for _, step := range dump.Steps {
				if strings.HasPrefix(step.Type, "/") {
					c.Composer.Edit(c.State, step.Type)
				}
			}
			for _, raw := range dump.Messages {
				m, err := p.DecodeMainMessage(raw)
				if err != nil {
					t.Fatal(err)
				}
				c.Apply(m)
			}
			for _, step := range dump.Steps {
				if step.Paste != nil {
					w.PasteImages([]p.PromptImage{*step.Paste})
				}
				if step.Type != "" {
					c.Composer.Edit(c.State, step.Type)
				}
				if step.Press != "" {
					c.Handle(state.Key{Key: step.Press})
				}
				if strings.HasPrefix(name, "chip-") && step.Click != "" {
					id := strings.TrimPrefix(name, "chip-")
					if id == "settings" || id == "context" {
						id = "@" + id
					}
					c.Popover = id
				}
			}
			s := scene(t, w)
			width := dump.Viewport.Width
			if width == 0 {
				width = 800
			}
			s.Env.Dark = dump.Dark
			if strings.HasPrefix(name, "side-panel-") && name != "side-panel-toggle" {
				tab := "activity"
				if strings.Contains(name, "-pr") {
					tab = "pr"
				}
				panel, overlay := state.PanelWidth(tab, 0, width)
				if !overlay {
					s.Root.Walk(func(n *node) {
						if n.Cls == "app" {
							p := el("div", "side-panel")
							p.Inline = attrs{"--panel-width": fmt.Sprint(panel) + "px"}
							n.Add(p)
						}
					})
				}
			}
			var wrap *node
			s.Root.Walk(func(n *node) {
				if n.Cls == "column" && dump.ScrollHeight > 0 {
					// Stand in for the timeline, preserving its scroll range.
					n.Kids = nil
					n.Inline = attrs{"height": fmt.Sprint(dump.ScrollHeight) + "px"}
				}
				if n.Cls == "composer-wrap" {
					wrap = n
				}
				if n.Key == "popover-"+c.Popover {
					n.Kids[0].Hover = true
				}
			})
			w.ed.hidden = true
			f, _, _, err := s.Frame(width*2, 1200, time.Unix(0, 0))
			if err != nil {
				t.Fatal(err)
			}
			boxes, lines, bad, wrong := 0, 0, 0, 0
			var areas []image.Rectangle
			var check func(*node, *oracle)
			check = func(n *node, o *oracle) {
				if n.IsText {
					lines++
					var rects [][4]float64
					for _, f := range n.Frags {
						add := func(width float64) { rects = append(rects, [4]float64{f.X / 2, f.Y / 2, width / 2, f.H / 2}) }
						if f.UnclippedW > 0 {
							add(f.UnclippedW)
							add(f.PrefixW)
						} else {
							add(f.W)
						}
					}
					mismatch := n.Text != o.Text || !slices.Equal(rects, o.Lines)
					if mismatch {
						wrong++
						if wrong <= 3 {
							t.Logf("text %.32q %v want %.32q %v", n.Text, n.Frags, o.Text, o.Lines)
						}
					}
					return
				}
				boxes++
				got := [4]float64{n.X / 2, n.Y / 2, n.W / 2, n.H / 2}
				if got != o.Box || strings.TrimSpace(n.Cls) != o.Cls || n.Tag != o.Tag {
					bad++
					if bad <= 4 {
						t.Logf("%s.%s %v want %s.%s %v", n.Tag, n.Cls, got, o.Tag, o.Cls, o.Box)
					}
				}
				if n == wrap || strings.HasPrefix(n.Cls, "popover ") || strings.HasPrefix(n.Cls, "command-menu") {
					for _, r := range [][4]float64{got, o.Box} {
						areas = append(areas, image.Rect(int(math.Round(2*r[0])), int(math.Round(2*r[1])), int(math.Round(2*(r[0]+r[2]))), int(math.Round(2*(r[1]+r[3])))))
					}
				}
				if n.Tag == "svg" || n.Tag == "textarea" {
					return
				}
				var kids []*node
				for _, k := range n.Children() {
					if k.Tag == "anon" {
						k = k.Kids[0]
					}
					if !k.IsText || strings.TrimSpace(k.Text) != "" {
						kids = append(kids, k)
					}
				}
				if len(kids) != len(o.Children) {
					t.Errorf("%s.%s children %d want %d", n.Tag, n.Cls, len(kids), len(o.Children))
					return
				}
				for i, k := range kids {
					check(k, o.Children[i])
				}
			}
			check(wrap, dump.Root)
			if bad+wrong > 0 {
				t.Errorf("layout differs in %d boxes, %d text nodes", bad, wrong)
			}
			canvas, err := paint.Metal(width*2, paint.TileHeight(1200))
			if err != nil {
				t.Fatal(err)
			}
			defer canvas.Close()
			bare := image.NewNRGBA(image.Rect(0, 0, width*2, 1200))
			var tiles paint.TileCache
			tiles.Raster(canvas, s.Root, 1200, true, func(y, end, origin int) {
				tile := canvas.Image()
				copy(bare.Pix[y*bare.Stride:end*bare.Stride], tile.Pix[(y-origin)*tile.Stride:])
			})
			var inkBoxes []image.Rectangle
			mark := func(x, y, w, h float64) {
				inkBoxes = append(inkBoxes, image.Rect(int(math.Floor(x)), int(math.Floor(y)), int(math.Ceil(x+w)), int(math.Ceil(y+h))))
			}
			wrap.Walk(func(n *node) {
				if n.Editor != nil {
					mark(n.X, n.Y, n.W, n.H)
				}
				for _, g := range n.Frags {
					mark(g.X, g.Y, g.W, g.H)
				}
			})
			refFile, err := os.Open(captures + name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			defer refFile.Close()
			ref, err := png.Decode(refFile)
			if err != nil {
				t.Fatal(err)
			}
			got := image.NewNRGBA(bare.Bounds())
			for i := 0; i < len(f.Pix); i += 4 {
				got.Pix[i], got.Pix[i+1], got.Pix[i+2], got.Pix[i+3] = f.Pix[i+2], f.Pix[i+1], f.Pix[i], f.Pix[i+3]
			}
			// These short menus require a separate raster grid. Sample the
			// shadow across the layer tile seam, away from text and corners.
			if name == "slash-menu-filtered" || name == "agent-menu-loading" {
				for y := 1032; y < 1096; y++ {
					r, _, _, _ := ref.At(400, y).RGBA()
					if value := got.NRGBAAt(400, y).R; value != uint8(r>>8) {
						t.Errorf("shadow at (400,%d): got %d, want %d", y, value, r>>8)
						break
					}
				}
			}
			var pixels [2]int
			var high [2]int
			for y := range 1200 {
				for x := range width * 2 {
					inside := false
					for _, a := range areas {
						if image.Pt(x, y).In(a) {
							inside = true
							break
						}
					}
					if !inside {
						continue
					}
					col := got.NRGBAAt(x, y)
					r, g, b, _ := ref.At(x, y).RGBA()
					if col.R == byte(r>>8) && col.G == byte(g>>8) && col.B == byte(b>>8) {
						continue
					}
					ink := 0
					for j := y - 1; j <= y+1; j++ {
						for i := x - 1; i <= x+1; i++ {
							if got.NRGBAAt(i, j) != bare.NRGBAAt(i, j) {
								ink = 1
							}
						}
					}
					if ink == 1 {
						ink = 0
						for _, r := range inkBoxes {
							if image.Pt(x, y).In(r) {
								ink = 1
								break
							}
						}
					}
					pixels[ink]++
					if math.Abs(float64(col.R)-float64(r>>8)) > 3 || math.Abs(float64(col.G)-float64(g>>8)) > 3 || math.Abs(float64(col.B)-float64(b>>8)) > 3 {
						high[ink]++
					}
				}
			}
			t.Logf("RESULT %s boxes %d/%d lines %d/%d text %d other %d high %v", name, bad, boxes, wrong, lines, pixels[1], pixels[0], high)
		})
	}
}

// Chromium 158 at 320 CSS px and 2x, from oracle.mjs slash-menu-narrow.
// Keep this check runnable without the optional local screenshots.
func TestNarrowSlashMenu(t *testing.T) {
	c := state.NewChat(nil)
	w := New(c, nil)
	defer w.Close()
	c.Composer.Edit(c.State, "/")
	s := scene(t, w)
	if _, _, _, err := s.Frame(640, 1200, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	// The command keeps its natural width. A long description gets the
	// remaining space and a single ellipsized text fragment.
	want := map[string]struct{ nameWidth, detailWidth, prefix float64 }{
		"/patches": {63.359375, 175.140625, 162.2421875},
		"/restart": {63.359375, 175.140625, 160.8125},
		"/tiles":   {47.5234375, 190.9765625, 171.09375},
	}
	s.Root.Walk(func(n *node) {
		if !n.IsText {
			return
		}
		row, ok := want[n.Text]
		if !ok {
			return
		}
		delete(want, n.Text)
		name := n.Parent
		detail := name.Parent.Kids[1]
		if name.W/2 != row.nameWidth || detail.W/2 != row.detailWidth || (detail.X-name.X-name.W)/2 != 7.5 {
			t.Errorf("%s name width %g, description width %g, gap %g", n.Text, name.W/2, detail.W/2, (detail.X-name.X-name.W)/2)
		}
		frags := detail.Kids[0].Frags
		if len(frags) != 1 || frags[0].PrefixW/2 != row.prefix || !strings.HasSuffix(frags[0].Text, "…") || frags[0].W > detail.W {
			t.Errorf("%s description fragments %+v", n.Text, frags)
		}
	})
	if len(want) > 0 {
		t.Errorf("missing commands %v", want)
	}
}
