//go:build darwin && skia && native

package main

import (
	"fmt"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
)

type oracle struct {
	Tag, Cls string
	Box      [4]float64
	Children []oracle
}
type geometry struct {
	tag string
	box [4]float64
}

func compare(file, dir string) {
	path := strings.TrimSuffix(file, ".json")
	name := strings.TrimSuffix(filepath.Base(path), ".png")
	f, e := os.Open(path)
	must(e)
	defer f.Close()
	ref, e := png.Decode(f)
	must(e)
	w, h := ref.Bounds().Dx(), ref.Bounds().Dy()
	frame, root := render(name, w, h)
	got := rgba(frame)
	if dir != "" {
		out, e := os.Create(filepath.Join(dir, name+".png.native.png"))
		must(e)
		must(png.Encode(out, got))
		must(out.Close())
	}
	var dump struct{ Root oracle }
	read(file, &dump)
	// Count exact, non-empty tag and rectangle matches without assuming a
	// common wrapper structure. Every oracle box can match at most once.
	expected := map[geometry]int{}
	total, matched := 0, 0
	var visit func(oracle)
	visit = func(o oracle) {
		if o.Tag != "" && o.Box[2]*o.Box[3] > 0 {
			total++
			expected[geometry{o.Tag, o.Box}]++
		}
		if o.Tag != "svg" {
			for _, k := range o.Children {
				visit(k)
			}
		}
	}
	visit(dump.Root)
	mask := image.NewAlpha(got.Bounds())
	mark := func(x, y, w, h float64) {
		rect := image.Rect(int(math.Floor(x)), int(math.Floor(y)), int(math.Ceil(x+w)), int(math.Ceil(y+h))).Intersect(got.Bounds())
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			for x := rect.Min.X; x < rect.Max.X; x++ {
				mask.Pix[y*mask.Stride+x] = 1
			}
		}
	}
	root.Walk(func(n *ui.Node) {
		k := geometry{n.Tag, [4]float64{n.X / 2, n.Y / 2, n.W / 2, n.H / 2}}
		if expected[k] > 0 {
			expected[k]--
			matched++
		}
		for _, r := range n.Frags {
			mark(r.X, r.Y, r.W, r.H)
		}
		if _, ok := n.Content.(*paint.Placeholder); ok {
			mark(n.X, n.Y, n.W, n.H)
		}
	})
	// Follow internal/ui/parity's tiled bare pass and one-pixel ink neighborhood.
	surface, e := paint.Metal(w, paint.TileHeight(h))
	must(e)
	defer surface.Close()
	bare := image.NewNRGBA(got.Bounds())
	var tiles paint.TileCache
	tiles.Raster(surface, root, h, true, func(y, end, origin int) {
		tile := surface.Image()
		copy(bare.Pix[y*bare.Stride:end*bare.Stride], tile.Pix[(y-origin)*tile.Stride:])
	})
	text, other := 0, 0
	for y := range h {
		for x := range w {
			c := got.NRGBAAt(x, y)
			r, g, b, _ := ref.At(x, y).RGBA()
			if c.R == byte(r>>8) && c.G == byte(g>>8) && c.B == byte(b>>8) {
				continue
			}
			ink := false
			if mask.Pix[y*w+x] != 0 {
				for j := y - 1; j <= y+1; j++ {
					for i := x - 1; i <= x+1; i++ {
						if got.NRGBAAt(i, j) != bare.NRGBAAt(i, j) {
							ink = true
						}
					}
				}
			}
			if ink {
				text++
			} else {
				other++
			}
		}
	}
	fmt.Printf("%s %d/%d %d %d\n", name, matched, total, text, other)
}
