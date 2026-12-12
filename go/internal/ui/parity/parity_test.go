//go:build skia && native && darwin

package parity

import (
	"encoding/json"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

type oracle struct {
	Tag, Cls, Text string
	Box            [4]float64
	Lines          [][4]float64
	Children       []*oracle
}

type budget struct{ Text, Other, TextDelta, OtherDelta int }

func read(t *testing.T, file string, v any) {
	b, err := os.ReadFile("testdata/" + file + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func TestParity(t *testing.T) {
	if gfx.GPUName != "graphite" {
		t.Skip("Chromium captures require Graphite")
	}
	env, err := style.Load("../../../../dist/ui/assets")
	if err != nil {
		t.Fatal(err)
	}
	env.Width, env.Height = 800, 600
	limits := map[string]budget{}
	read(t, "budget", &limits)
	for _, name := range []string{"welcome-light", "chip-model"} {
		t.Run(name, func(t *testing.T) {
			root := Build(env, name == "chip-model")
			scene := ui.Scene{Root: root, Env: env, Zoom: 2}
			defer scene.Close()
			frame, _, _, err := scene.Frame(1600, 1200, time.Unix(0, 0))
			if err != nil {
				t.Fatal(err)
			}
			got := image.NewNRGBA(image.Rect(0, 0, 1600, 1200))
			for i := 0; i < len(frame.Pix); i += 4 {
				got.Pix[i], got.Pix[i+1], got.Pix[i+2], got.Pix[i+3] = frame.Pix[i+2], frame.Pix[i+1], frame.Pix[i], frame.Pix[i+3]
			}

			var dump struct{ Root *oracle }
			read(t, name, &dump)
			boxes, lines := 0, 0
			var check func(*node, *oracle)
			check = func(n *node, o *oracle) {
				if n.IsText {
					if n.Text != o.Text || len(n.Frags) != len(o.Lines) {
						t.Errorf("text %q %v want %q %v", n.Text, n.Frags, o.Text, o.Lines)
						return
					}
					for i, f := range n.Frags {
						got := [4]float64{f.X / 2, f.Y / 2, f.W / 2, f.H / 2}
						lines++
						if got != o.Lines[i] {
							t.Errorf("%q %v want %v", n.Text, got, o.Lines[i])
						}
					}
					return
				}
				if n.Tag != o.Tag || n.Cls != o.Cls {
					t.Errorf("got %s.%s want %s.%s", n.Tag, n.Cls, o.Tag, o.Cls)
					return
				}
				boxes++
				got := [4]float64{n.X / 2, n.Y / 2, n.W / 2, n.H / 2}
				if got != o.Box {
					t.Errorf("%s.%s %v want %v", n.Tag, n.Cls, got, o.Box)
				}
				if n.Tag == "svg" {
					return
				}
				var kids []*node
				for _, k := range n.Kids {
					if k.Tag == "anon" {
						k = k.Kids[0]
					}
					if !k.IsText || strings.TrimSpace(k.Text) != "" {
						kids = append(kids, k)
					}
				}
				if len(kids) != len(o.Children) {
					t.Errorf("%s child count %d want %d", n.Cls, len(kids), len(o.Children))
					return
				}
				for i, k := range kids {
					check(k, o.Children[i])
				}
			}
			check(root.Kids[0], dump.Root)
			t.Log(boxes, "boxes", lines, "lines")
			s, err := paint.Metal(1600, paint.TileHeight(1200))
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			bare := image.NewNRGBA(got.Bounds())
			var tiles paint.TileCache
			tiles.Raster(s, root, 1200, true, func(y, end, origin int) {
				tile := s.Image()
				copy(bare.Pix[y*bare.Stride:end*bare.Stride], tile.Pix[(y-origin)*tile.Stride:])
			})
			f, err := os.Open("testdata/" + name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			ref, err := png.Decode(f)
			if err != nil {
				t.Fatal(err)
			}
			if got.Bounds() != ref.Bounds() {
				t.Fatal(ref.Bounds())
			}
			// Restrict ink to measured text boxes. Suppressing text can change batching
			// and AA far away from glyphs. Layout above checks line boxes exactly.
			var linesOfText []image.Rectangle
			mark := func(x, y, w, h float64) {
				linesOfText = append(linesOfText, image.Rect(int(math.Floor(x)), int(math.Floor(y)), int(math.Ceil(x+w)), int(math.Ceil(y+h))))
			}
			root.Walk(func(n *node) {
				for _, f := range n.Frags {
					mark(f.X, f.Y, f.W, f.H)
				}
				if _, ok := n.Content.(*paint.Placeholder); ok {
					mark(n.X, n.Y, n.W, n.H)
				}
			})
			var b budget
			for y := range 1200 {
				for x := range 1600 {
					c := got.NRGBAAt(x, y)
					r, g, bl, _ := ref.At(x, y).RGBA()
					d := max(abs(int(c.R)-int(r>>8)), abs(int(c.G)-int(g>>8)), abs(int(c.B)-int(bl>>8)))
					if d == 0 {
						continue
					}
					ink := false
					for j := y - 1; j <= y+1; j++ {
						for i := x - 1; i <= x+1; i++ {
							if got.NRGBAAt(i, j) != bare.NRGBAAt(i, j) {
								ink = true
							}
						}
					}
					inLine := false
					for _, line := range linesOfText {
						if image.Pt(x, y).In(line) {
							inLine = true
							break
						}
					}
					if ink && inLine {
						b.Text++
						b.TextDelta = max(b.TextDelta, d)
					} else {
						b.Other++
						b.OtherDelta = max(b.OtherDelta, d)
					}
				}
			}
			t.Logf("%+v", b)
			limit := limits[name]
			if b.Text > limit.Text || b.Other > limit.Other || b.TextDelta > limit.TextDelta || b.OtherDelta > limit.OtherDelta {
				t.Errorf("budget exceeded %+v", limit)
			}
		})
	}
}

func abs(v int) int { return max(v, -v) }

// Check every available baseline, including reductions made earlier on this branch.
func TestBudgetsNeverIncrease(t *testing.T) {
	var limits map[string]budget
	read(t, "budget", &limits)
	history, err := exec.Command("git", "log", "--format=%H", "--diff-filter=AM", "--", "testdata/budget.json").Output()
	if err != nil {
		t.Log("source archive without git history")
		return
	}
	refs := strings.Fields(string(history))
	if err := exec.Command("git", "cat-file", "-e", "main:go/internal/ui/parity/testdata/budget.json").Run(); err == nil {
		refs = append(refs, "main")
	}
	for _, ref := range refs {
		b, err := exec.Command("git", "show", ref+":go/internal/ui/parity/testdata/budget.json").Output()
		if err != nil {
			t.Fatalf("read budget at %s: %v", ref, err)
		}
		var prior map[string]budget
		if err := json.Unmarshal(b, &prior); err != nil {
			t.Fatal(err)
		}
		for name, p := range prior {
			c, ok := limits[name]
			if !ok || c.Text > p.Text || c.Other > p.Other || c.TextDelta > p.TextDelta || c.OtherDelta > p.OtherDelta {
				t.Errorf("%s: cannot relax %+v to %+v", name, p, c)
			}
		}
	}
}
