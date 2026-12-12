//go:build skia && darwin

// Command text-spike renders the fixture set and fails on any changed pixel.
package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/ui/text"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	if len(os.Args) != 2 {
		panic("usage: text-spike /absolute/path/to/captures")
	}
	dir := os.Args[1]
	data, err := os.ReadFile(dir + "/rows.json")
	check(err)
	var rows []text.Line
	check(json.Unmarshal(data, &rows))
	if len(rows) == 0 {
		panic("no fixtures")
	}
	changed := 0
	for _, zoom := range []float32{1, .466} {
		for _, theme := range []string{"light", "dark"} {
			name := fmt.Sprintf("%s/%v-%s", dir, zoom, theme)
			bg, fg := byte(255), byte(34)
			if theme == "dark" {
				bg, fg = 24, 238
			}
			dst := image.NewRGBA(image.Rect(0, 0, 1600, 1200))
			draw.Draw(dst, dst.Bounds(), image.NewUniform(color.Gray{Y: bg}), image.Point{}, draw.Src)
			for i, row := range rows {
				row.Draw(dst, dir, i, zoom, fg)
			}
			out, err := os.Create(name + "-go.png")
			check(err)
			check(png.Encode(out, dst))
			check(out.Close())
			changed += compare(name, rows, zoom, dst)
		}
	}
	if changed != 0 {
		os.Exit(1)
	}
}

func compare(name string, rows []text.Line, zoom float32, dst *image.RGBA) int {
	f, err := os.Open(name + ".png")
	check(err)
	ref, err := png.Decode(f)
	check(err)
	check(f.Close())
	if ref.Bounds() != dst.Bounds() {
		panic("expected a 1600x1200 reference")
	}
	fmt.Println(name, "fixture / changed pixels / max channel delta")
	total := 0
	for i, row := range rows {
		n, d := 0, 0
		lo, hi := int(float32(i*120)*zoom), int(float32((i+1)*120)*zoom)
		if i == len(rows)-1 {
			hi = dst.Rect.Max.Y
		}
		for y := lo; y < hi; y++ {
			for x := 0; x < dst.Rect.Max.X; x++ {
				r, g, b, a := ref.At(x, y).RGBA()
				c := dst.RGBAAt(x, y)
				delta := 0
				for _, v := range []int{int(r>>8) - int(c.R), int(g>>8) - int(c.G), int(b>>8) - int(c.B), int(a>>8) - int(c.A)} {
					delta = max(delta, v, -v)
				}
				if delta > 0 {
					n++
					d = max(d, delta)
				}
			}
		}
		fmt.Println(row.ID, n, d)
		total += n
	}
	return total
}
