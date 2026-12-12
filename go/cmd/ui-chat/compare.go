//go:build darwin && skia && native

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
)

type oracle struct {
	stub           bool
	Tag, Cls, Text string
	Box            [4]float64
	Lines          [][4]float64
	Children       []*oracle
}

// The Markdown renderer supplies one measured node for each formula. Match
// the inline slot or the outer display wrapper before stopping at its edge.
func mathSlot(tag, class string) bool {
	return tag == "span" && (class == "katex" || class == "katex-display")
}

type counts struct{ boxes, exact, lines, runs, extra int }

func (c *counts) check(n *ui.Node, o *oracle) {
	if n != nil && n.Tag == "anon" {
		n = n.Kids[0]
	}
	if o.Tag == "" {
		c.lines += len(o.Lines)
		if n != nil && os.Getenv("UI_DIFF") != "" {
			fmt.Println("text", strconv.Quote(n.Text), n.Frags, "expected", strconv.Quote(o.Text), o.Lines)
		}
		if n != nil && n.IsText && n.Text == o.Text && len(n.Frags) == len(o.Lines) {
			for i, f := range n.Frags {
				if [4]float64{f.X / 2, f.Y / 2, f.W / 2, f.H / 2} == o.Lines[i] {
					c.runs++
				} else if os.Getenv("UI_DIFF") != "" {
					fmt.Println("badline", strconv.Quote(n.Text), f, o.Lines[i])
				}
			}
		}
		return
	}
	c.boxes++
	if n != nil && (n.Tag != o.Tag || n.Cls != o.Cls) {
		if os.Getenv("UI_DIFF") != "" {
			fmt.Println("unexpected", n.Tag, n.Cls, "want", o.Tag, o.Cls)
		}
		n = nil
	}
	if n != nil {
		rect := [4]float64{n.X / 2, n.Y / 2, n.W / 2, n.H / 2}
		if rect == o.Box {
			c.exact++
		} else if os.Getenv("UI_DIFF") != "" {
			fmt.Println(n.Tag, n.Cls, rect, o.Box)
		}
	}
	if o.Tag == "svg" || mathSlot(o.Tag, o.Cls) || o.stub {
		return
	}
	var kids []*ui.Node
	if n != nil {
		for _, k := range n.Children() {
			if k.Tag == "anon" {
				// The oracle omits whitespace-only text even when native
				// layout wraps a sequence of text nodes in an anonymous box.
				for _, child := range k.Kids {
					if !child.IsText || strings.TrimSpace(child.Text) != "" {
						kids = append(kids, child)
					}
				}
				continue
			}
			if !k.IsText || strings.TrimSpace(k.Text) != "" {
				kids = append(kids, k)
			}
		}
	}
	for i, child := range o.Children {
		var k *ui.Node
		if i < len(kids) {
			k = kids[i]
		}
		c.check(k, child)
	}
	c.extra += max(0, len(kids)-len(o.Children))
}

func compare(dir string, env style.Env) {
	files, err := filepath.Glob(filepath.Join(dir, "*.png"))
	must(err)
	if len(files) == 0 {
		panic("no oracles")
	}
	for _, file := range files {
		compareOne(file, env)
	}
}

func compareOne(file string, env style.Env) {
	name := strings.TrimSuffix(filepath.Base(file), ".png")
	if filter := os.Getenv("UI_STATE"); filter != "" && filter != name {
		return
	}
	env.Dark = strings.HasSuffix(name, "-dark")
	c := replay(name)
	a := app(c, env)
	var dump struct{ Root *oracle }
	must(json.Unmarshal(read(strings.TrimSuffix(file, ".png")+".json"), &dump))
	var omit []image.Rectangle
	if os.Getenv("UI_ISOLATE") != "" && strings.HasPrefix(name, "markdown-") {
		slots, regions := isolate(dump.Root)
		omit = regions
		a = shell.New(c, slots)
	}
	defer a.Close()
	tree := a.Tree
	root := tree()
	scene := ui.Scene{Root: root, Env: env, Zoom: 2, ScrollbarGutter: 10}
	defer scene.Close()
	frame := func() *image.NRGBA {
		f, _, _, err := scene.Frame(1600, 1200, time.Unix(0, 0))
		must(err)
		got := image.NewNRGBA(image.Rect(0, 0, 1600, 1200))
		for i := 0; i < len(f.Pix); i += 4 {
			got.Pix[i], got.Pix[i+1], got.Pix[i+2], got.Pix[i+3] = f.Pix[i+2], f.Pix[i+1], f.Pix[i], f.Pix[i+3]
		}
		return got
	}
	got := frame()
	if name == "conversation-copied-toast" {
		if b := find(root, "icon-button"); b != nil && b.Handler != nil {
			b.Handler(&ui.Event{Type: "click", Current: b})
		}
		scene.Update(tree())
		got = frame()
	}
	if strings.HasPrefix(name, "markdown-") || name == "conversation-unfolded" || name == "conversation-jump-latest" {
		s := find(root, "scroller")
		top := 0.
		if name == "conversation-jump-latest" {
			top = 400
		}
		if name == "markdown-table-math" {
			top = firstTable(root).Y + math.Round(s.ScrollY)
		}
		if name == "markdown-blocks" || name == "markdown-html-source" {
			var blocks []*ui.Node
			root.Walk(func(n *ui.Node) {
				if n.Cls == "code-block" {
					blocks = append(blocks, n)
				}
			})
			if len(blocks) > 1 {
				top = blocks[1].Kids[1].Y + math.Round(s.ScrollY)
			}
		}
		s.ScrollBy(0, top-s.ScrollY)
		s.Handler(&ui.Event{Type: "scroll", Current: s, Target: s})
		scene.Update(tree())
		got = frame()
	}
	if os.Getenv("UI_DIFF") != "" {
		root.Walk(func(n *ui.Node) {
			if !n.IsText && n.Cls != "" {
				fmt.Println("actual", n.Tag, n.Cls, n.X/2, n.Y/2, n.W/2, n.H/2)
			}
		})
	}
	measure(file, name, root, dump.Root, got, omit)
}
func measure(file, name string, root *ui.Node, expected *oracle, got *image.NRGBA, omit []image.Rectangle) {
	w, h := got.Bounds().Dx(), got.Bounds().Dy()
	var cts counts
	cts.check(root.Kids[0], expected)
	if dir := os.Getenv("UI_PNG"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name+"-got.png"))
		must(err)
		must(png.Encode(f, got))
		must(f.Close())
	}
	surface, err := paint.Metal(w, paint.TileHeight(h))
	must(err)
	defer surface.Close()
	bare := image.NewNRGBA(got.Bounds())
	var tiles paint.TileCache
	tiles.Raster(surface, root, h, true, func(y, end, origin int) {
		tile := surface.Image()
		copy(bare.Pix[y*bare.Stride:end*bare.Stride], tile.Pix[(y-origin)*tile.Stride:])
	})
	mask := image.NewAlpha(got.Bounds())
	mark := func(x, y, w, h float64) {
		rect := image.Rect(int(math.Floor(x)), int(math.Floor(y)), int(math.Ceil(x+w)), int(math.Ceil(y+h))).Intersect(mask.Bounds())
		for j := rect.Min.Y; j < rect.Max.Y; j++ {
			for i := rect.Min.X; i < rect.Max.X; i++ {
				mask.Pix[mask.PixOffset(i, j)] = 255
			}
		}
	}
	root.Walk(func(n *ui.Node) {
		for _, f := range n.Frags {
			mark(f.X, f.Y, f.W, f.H)
		}
		if _, ok := n.Content.(*paint.Placeholder); ok {
			mark(n.X, n.Y, n.W, n.H)
		}
	})
	ref, err := png.Decode(bytes.NewReader(read(file)))
	must(err)
	if got.Bounds() != ref.Bounds() {
		panic("viewport mismatch")
	}
	text, other, strong := 0, 0, 0
	for y := range h {
	pixels:
		for x := range w {
			for _, r := range omit {
				if image.Pt(x, y).In(r) {
					continue pixels
				}
			}
			color := got.NRGBAAt(x, y)
			r, g, b, _ := ref.At(x, y).RGBA()
			if color.R == byte(r>>8) && color.G == byte(g>>8) && color.B == byte(b>>8) {
				continue
			}
			if max(absDiff(color.R, byte(r>>8)), absDiff(color.G, byte(g>>8)), absDiff(color.B, byte(b>>8))) > 3 {
				strong++
			}
			ink := false
			for j := y - 1; j <= y+1; j++ {
				for i := x - 1; i <= x+1; i++ {
					if got.NRGBAAt(i, j) != bare.NRGBAAt(i, j) {
						ink = true
					}
				}
			}
			if ink && mask.AlphaAt(x, y).A > 0 {
				text++
			} else {
				other++
			}
		}
	}
	fmt.Printf("%s %d/%d %d/%d +%d %d %d %d", name, cts.exact, cts.boxes, cts.runs, cts.lines, cts.extra, text, other, strong)
	if os.Getenv("UI_GEOMETRY") == "1" {
		boxes, total, runs, lines := geometryMatches(root, expected)
		fmt.Printf(" %d/%d %d/%d", boxes, total, runs, lines)
	}
	fmt.Println()
}

// geometryMatches supplements the strict tree comparison with ui-viewers'
// nonempty tag/rectangle metric. Each text fragment also needs its full
// parent text and its index to agree. Consume each expected entry once.
func geometryMatches(root *ui.Node, expected *oracle) (boxes, total, runs, lines int) {
	type key struct {
		tag, text string
		index     int
		rect      [4]float64
	}
	remaining := make(map[key]int)
	var visit func(*oracle)
	visit = func(o *oracle) {
		if o.Tag != "" && o.Box[2]*o.Box[3] > 0 {
			total++
			remaining[key{tag: o.Tag, rect: o.Box}]++
		}
		if o.Tag == "" {
			for i, r := range o.Lines {
				lines++
				remaining[key{text: o.Text, index: i, rect: r}]++
			}
		}
		if o.Tag != "svg" && !mathSlot(o.Tag, o.Cls) {
			for _, child := range o.Children {
				visit(child)
			}
		}
	}
	visit(expected)
	var walk func(*ui.Node)
	walk = func(n *ui.Node) {
		if !n.IsText {
			k := key{tag: n.Tag, rect: [4]float64{n.X / 2, n.Y / 2, n.W / 2, n.H / 2}}
			if remaining[k] > 0 {
				remaining[k]--
				boxes++
			}
			if mathSlot(n.Tag, n.Cls) {
				return
			}
			for _, child := range n.Kids {
				walk(child)
			}
			return
		}
		for i, f := range n.Frags {
			k := key{text: n.Text, index: i, rect: [4]float64{f.X / 2, f.Y / 2, f.W / 2, f.H / 2}}
			if remaining[k] > 0 {
				remaining[k]--
				runs++
			}
		}
	}
	walk(root)
	return
}

func firstTable(root *ui.Node) *ui.Node {
	var table *ui.Node
	root.Walk(func(n *ui.Node) {
		if n.Tag == "table" && table == nil {
			table = n
		}
	})
	return table
}

func absDiff(a, b byte) byte { return max(a, b) - min(a, b) }
