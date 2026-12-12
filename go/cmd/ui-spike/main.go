//go:build skia && darwin

// Command ui-spike renders the native UI spike's golden states with Skia, checks the layout box by
// box against Chromium's (the oracle dump), and diffs the pixels against the goldens, splitting
// the differing pixels into text and non-text.
//
//	go run ./cmd/ui-spike -golden ../.tmp/spike/golden -oracle ../.tmp/spike -out ../.tmp/spike/out
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/screens"
)

func main() {
	// cc/layers/tile_size_calculator.cc uses one quarter of the viewport
	// plus two border texels, rounded up to 32 device pixels.
	const graphite = gfx.GPUName == "graphite"
	defaultHeight := 0
	if graphite {
		defaultHeight = (int(600*layout.Zoom)/4 + 2 + 31) &^ 31
	}
	tileHeight := flag.Int("tile-height", defaultHeight, "tile height including overlap, 0 for one surface")
	golden := flag.String("golden", "../.tmp/spike/golden", "directory of golden PNGs")
	oracle := flag.String("oracle", "../.tmp/spike", "directory of oracle dumps (<state>.json)")
	out := flag.String("out", "../.tmp/spike/out", "output directory")
	assets := flag.String("assets", "../dist/ui/assets", "the built UI's assets (fonts)")
	backend := flag.String("backend", gfx.GPUName, "cpu or "+gfx.GPUName)
	skiaText := flag.Bool("skia-text", graphite, "draw text with Skia on the GPU instead of blending glyphs")
	bleed := flag.Bool("bleed", true, "inset backgrounds under opaque borders (Blink bleed avoidance)")
	only := flag.String("state", "welcome-light,chip-model", "states")
	verbose := flag.Bool("v", false, "print every box")
	ttf := flag.String("ttf", "", "directory with inter.ttf and mono.ttf (woff2 decompressed, as Chromium's OTS gives them); default: the woff2 assets")
	crop := flag.String("crop", "", "x,y,w,h: write a magnified golden|ours|diff crop of the first state and exit")
	row := flag.String("row", "", "x,y,n: print n pixels of a row of the first state and exit")
	col := flag.String("col", "", "x,y,n: print n pixels of a column of the first state and exit")
	flag.Parse()
	if *crop != "" {
		var x, y, w, h int
		fmt.Sscanf(*crop, "%d,%d,%d,%d", &x, &y, &w, &h)
		cropCompare(strings.Split(*only, ",")[0], *golden, *out, x, y, w, h, 8)
		return
	}
	if *col != "" {
		var x, y, n int
		fmt.Sscanf(*col, "%d,%d,%d", &x, &y, &n)
		dumpColumn(strings.Split(*only, ",")[0], *golden, *out, x, y, n)
		return
	}
	if *row != "" {
		var x, y, n int
		fmt.Sscanf(*row, "%d,%d,%d", &x, &y, &n)
		dumpPixels(strings.Split(*only, ",")[0], *golden, *out, x, y, n)
		return
	}

	fonts := screens.Fonts{Sans: loadFace(*assets, "inter-latin-wght-normal-*.woff2", "Inter"),
		Mono: loadFace(*assets, "jetbrains-mono-latin-wght-normal-*.woff2", "JetBrains Mono")}
	if *ttf != "" {
		fonts = screens.Fonts{Sans: loadFace(*ttf, "inter.ttf", "Inter"), Mono: loadFace(*ttf, "mono.ttf", "JetBrains Mono")}
	}
	states := map[string]screens.State{"welcome-light": screens.WelcomeLight, "chip-model": screens.ChipModel}
	be := gfx.Metal
	if *backend == "cpu" {
		be = gfx.CPU
	} else if *backend != gfx.GPUName {
		log.Fatalf("this build supports cpu or %s", gfx.GPUName)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	for _, name := range strings.Split(*only, ",") {
		st, ok := states[name]
		if !ok {
			log.Fatalf("no state %s", name)
		}
		root := screens.Build(screens.Light(), fonts, st)
		layout.Layout(root, 800, 600)
		var oracleRoot *oNode
		if data, err := os.ReadFile(filepath.Join(*oracle, name+".json")); err == nil {
			var d struct{ Root *oNode }
			if err := json.Unmarshal(data, &d); err != nil {
				log.Fatal(err)
			}
			oracleRoot = d.Root
			checkLayout(name, root, oracleRoot, *verbose)
		}
		opts := paint.Options{Text: gfx.TextStyle{Edging: 1, Subpixel: true}, BleedShrink: *bleed, BlendText: !*skiaText}
		img := render(root, be, opts, *tileHeight)
		writePNG(filepath.Join(*out, name+".png"), img)
		opts.NoText = true
		bare := render(root, be, opts, *tileHeight)
		writePNG(filepath.Join(*out, name+".notext.png"), bare)
		gold := readPNG(filepath.Join(*golden, name+".png"))
		diff(name, gold, img, bare, root, oracleRoot, *out)
	}
}

func loadFace(dir, glob, name string) *layout.Face {
	matches, _ := filepath.Glob(filepath.Join(dir, glob))
	if len(matches) == 0 {
		log.Fatalf("no font %s in %s (run pnpm build)", glob, dir)
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		log.Fatal(err)
	}
	f, err := gfx.LoadFont(data)
	if err != nil {
		log.Fatal(err)
	}
	return &layout.Face{Name: name, Font: f}
}

func render(root *layout.Node, be gfx.Backend, opts paint.Options, tileHeight int) *image.NRGBA {
	w, h := int(800*layout.Zoom), int(600*layout.Zoom)
	if tileHeight == 0 {
		return renderTile(root, be, opts, w, h)
	}
	if tileHeight < 3 {
		log.Fatal("tile must be at least 3 px tall")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; {
		opts.OffsetY = max(y-1, 0)
		tile := renderTile(root, be, opts, w, tileHeight)
		end := opts.OffsetY + tileHeight - 1
		draw.Draw(img, image.Rect(0, y, w, end), tile, image.Pt(0, y-opts.OffsetY), draw.Src)
		y = end
	}
	return img
}

func renderTile(root *layout.Node, be gfx.Backend, opts paint.Options, w, h int) *image.NRGBA {
	s, err := gfx.NewSurface(w, h, be)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	s.Clear(gfx.Color{1, 1, 1, 1})
	paint.Paint(s, root, opts)
	return s.Image()
}

// ---- Layout oracle ----

type oNode struct {
	Tag      string
	Cls      string
	Box      [4]float64
	Text     string
	Lines    [][4]float64
	Children []*oNode
}

func flattenOracle(n *oNode, els *[]*oNode, texts *[]*oNode) {
	if n.Text != "" {
		*texts = append(*texts, n)
		return
	}
	*els = append(*els, n)
	for _, c := range n.Children {
		flattenOracle(c, els, texts)
	}
}

func checkLayout(name string, root *layout.Node, o *oNode, verbose bool) {
	var els, texts []*oNode
	flattenOracle(o, &els, &texts)
	z := layout.Zoom
	worst, count, off := 0.0, 0, 0
	j := 0
	root.Walk(func(n *layout.Node) {
		if n.IsText || n.Tag == "anon" {
			return
		}
		k := j
		for k < len(els) && !(els[k].Tag == n.Tag && els[k].Cls == n.Cls) {
			k++
		}
		if k == len(els) {
			fmt.Printf("  %s: <%s .%s> not in oracle\n", name, n.Tag, n.Cls)
			return
		}
		j = k + 1
		e := els[k]
		got := [4]float64{n.X / z, n.Y / z, n.W / z, n.H / z}
		d := 0.0
		for i := range got {
			d = math.Max(d, math.Abs(got[i]-e.Box[i]))
		}
		count++
		worst = math.Max(worst, d)
		if d > 0.001 {
			off++
		}
		if verbose || d > 0.001 {
			fmt.Printf("  %s <%s .%s> got %v want %v (Δ%.4f)\n", name, n.Tag, n.Cls, round(got), round(e.Box), d)
		}
	})
	ti := 0
	tworst, tcount, toff := 0.0, 0, 0
	root.Walk(func(n *layout.Node) {
		if !n.IsText || len(n.Frags) == 0 {
			return
		}
		for ti < len(texts) && strings.TrimSpace(texts[ti].Text) != strings.TrimSpace(n.Text) {
			ti++
		}
		if ti == len(texts) {
			fmt.Printf("  %s: text %q not in oracle\n", name, n.Text)
			ti = 0
			return
		}
		t := texts[ti]
		ti++
		for i, f := range n.Frags {
			if i >= len(t.Lines) {
				break
			}
			got := [4]float64{f.X / z, f.Y / z, f.W / z, f.H / z}
			d := 0.0
			for k := range got {
				d = math.Max(d, math.Abs(got[k]-t.Lines[i][k]))
			}
			tcount++
			tworst = math.Max(tworst, d)
			if d > 0.001 {
				toff++
			}
			if verbose || d > 0.001 {
				fmt.Printf("  %s text %q got %v want %v (Δ%.4f)\n", name, f.Text, round(got), round(t.Lines[i]), d)
			}
		}
	})
	fmt.Printf("%s layout: %d boxes, %d off by > 0.001 CSS px (worst %.4f); %d text fragments, %d off (worst %.4f)\n",
		name, count, off, worst, tcount, toff, tworst)
}

func round(v [4]float64) [4]float64 {
	for i := range v {
		v[i] = math.Round(v[i]*1000) / 1000
	}
	return v
}

// ---- Pixel diff ----

func readPNG(path string) image.Image {
	f, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		log.Fatal(err)
	}
	return img
}

func writePNG(path string, img image.Image) {
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}

func rgb(img image.Image, x, y int) [3]int {
	r, g, b, _ := img.At(x, y).RGBA()
	return [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
}

// diff counts differing pixels, split into text and non-text. A pixel is text if it lies in a
// text line box (the oracle's or ours, grown by 2 device px for overhang) and within 1 px of
// ink our glyphs put down (our render with text differs from it without).
func diff(name string, gold, got, bare image.Image, root *layout.Node, o *oNode, out string) {
	b := gold.Bounds()
	w, h := b.Dx(), b.Dy()
	mask := make([]bool, w*h)
	mark := func(x, y, rw, rh float64) {
		for yy := int(math.Floor(y)) - 2; yy < int(math.Ceil(y+rh))+2; yy++ {
			for xx := int(math.Floor(x)) - 2; xx < int(math.Ceil(x+rw))+2; xx++ {
				if xx >= 0 && yy >= 0 && xx < w && yy < h {
					mask[yy*w+xx] = true
				}
			}
		}
	}
	z := layout.Zoom
	if o != nil {
		var els, texts []*oNode
		flattenOracle(o, &els, &texts)
		for _, t := range texts {
			for _, l := range t.Lines {
				mark(l[0]*z, l[1]*z, l[2]*z, l[3]*z)
			}
		}
	}
	root.Walk(func(n *layout.Node) {
		for _, f := range n.Frags {
			mark(f.X, f.Y, f.W, f.H)
		}
		if _, ok := n.Content.(*paint.Placeholder); ok {
			mark(n.X, n.Y, n.W, n.H)
		}
	})
	ink := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if rgb(got, x, y) != rgb(bare, x, y) {
				for dy := -1; dy <= 1; dy++ {
					for dx := -1; dx <= 1; dx++ {
						if xx, yy := x+dx, y+dy; xx >= 0 && yy >= 0 && xx < w && yy < h {
							ink[yy*w+xx] = true
						}
					}
				}
			}
		}
	}
	for i := range mask {
		mask[i] = mask[i] && ink[i]
	}
	img := image.NewNRGBA(b)
	var text, nontext, maxDelta int
	var hist [5]int // non-text pixels by max channel Δ: 1, 2, 3-4, 5-16, >16
	textOne := 0    // text pixels off by 1
	owners := map[string]int{}
	big := map[string]int{} // owners of non-text pixels off by more than 16
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p, q := rgb(gold, x, y), rgb(got, x, y)
			d := 0
			for i := 0; i < 3; i++ {
				d = max(d, abs(p[i]-q[i]))
			}
			switch {
			case d == 0:
				img.Set(x, y, color.NRGBA{uint8(p[0]/4 + 191), uint8(p[1]/4 + 191), uint8(p[2]/4 + 191), 255})
			case mask[y*w+x]:
				text++
				if d == 1 {
					textOne++
				}
				img.Set(x, y, color.NRGBA{40, 90, 255, 255})
			default:
				nontext++
				maxDelta = max(maxDelta, d)
				switch {
				case d == 1:
					hist[0]++
				case d == 2:
					hist[1]++
				case d <= 4:
					hist[2]++
				case d <= 16:
					hist[3]++
				default:
					hist[4]++
					big[owner(root, float64(x)+0.5, float64(y)+0.5)]++
				}
				img.Set(x, y, color.NRGBA{255, 0, 64, 255})
				owners[owner(root, float64(x)+0.5, float64(y)+0.5)]++
			}
		}
	}
	writePNG(filepath.Join(out, name+".diff.png"), img)
	// Text pixels by run: differing pixels inside each fragment's rect (grown by 2).
	type runDiff struct {
		text string
		n    int
	}
	var runs []runDiff
	root.Walk(func(n *layout.Node) {
		for _, f := range n.Frags {
			c := 0
			for yy := int(f.Y) - 2; yy < int(f.Y+f.H)+2; yy++ {
				for xx := int(f.X) - 2; xx < int(f.X+f.W)+2; xx++ {
					if xx >= 0 && yy >= 0 && xx < w && yy < h && mask[yy*w+xx] && rgb(gold, xx, yy) != rgb(got, xx, yy) {
						c++
					}
				}
			}
			runs = append(runs, runDiff{fmt.Sprintf("%q %gpx w%g", f.Text, n.S.FontSize, n.S.Weight), c})
		}
	})
	same := 0
	for _, r := range runs {
		if r.n == 0 {
			same++
		} else if os.Getenv("SPIKE_TEXT") != "" {
			fmt.Printf("    text run %-50s %d\n", r.text, r.n)
		}
	}
	fmt.Printf("%s text runs: %d of %d pixel-identical\n", name, same, len(runs))
	total := w * h
	fmt.Printf("%s pixels: %d of %d differ (%.5f%%): text %d, non-text %d (max channel Δ %d)\n",
		name, text+nontext, total, 100*float64(text+nontext)/float64(total), text, nontext, maxDelta)
	fmt.Printf("    text pixels off by only 1: %d\n", textOne)
	fmt.Printf("    non-text by Δ: 1: %d, 2: %d, 3-4: %d, 5-16: %d, >16: %d\n", hist[0], hist[1], hist[2], hist[3], hist[4])
	type kv struct {
		k string
		v int
	}
	var list []kv
	for k, v := range owners {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].v > list[j].v })
	for i, e := range list {
		if i == 12 {
			break
		}
		fmt.Printf("    non-text %6d  %s (Δ>16: %d)\n", e.v, e.k, big[e.k])
	}
}

// owner names the last-painted box whose (shadow-grown) rect holds the point.
func owner(root *layout.Node, x, y float64) string {
	best := "page"
	root.Walk(func(n *layout.Node) {
		if n.IsText || n.Tag == "anon" {
			return
		}
		grow := 0.0
		for _, s := range n.S.Shadows {
			grow = math.Max(grow, (s.Blur+math.Abs(s.Y)+s.Spread)*layout.Zoom*1.5)
		}
		if x >= n.X-grow && x < n.X+n.W+grow && y >= n.Y-grow && y < n.Y+n.H+grow {
			if n.Tag == "body" || n.Cls == "" && n.Tag == "div" {
				return
			}
			best = "<" + n.Tag + " ." + n.Cls + ">"
		}
	})
	return best
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
