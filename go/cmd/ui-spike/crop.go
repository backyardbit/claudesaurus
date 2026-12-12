//go:build skia && darwin

package main

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
)

// cropCompare writes golden | ours | per-pixel |Δ| (amplified) side by side for a device-px
// region, scaled up, to inspect edges.
func cropCompare(name, golden, out string, x, y, w, h, scale int) {
	gold := readPNG(filepath.Join(golden, name+".png"))
	got := readPNG(filepath.Join(out, name+".png"))
	img := image.NewNRGBA(image.Rect(0, 0, (3*w+2)*scale, h*scale))
	for yy := 0; yy < h; yy++ {
		for xx := 0; xx < w; xx++ {
			p, q := rgb(gold, x+xx, y+yy), rgb(got, x+xx, y+yy)
			d := 0
			for i := 0; i < 3; i++ {
				d = max(d, abs(p[i]-q[i]))
			}
			cells := []color.NRGBA{
				{uint8(p[0]), uint8(p[1]), uint8(p[2]), 255},
				{uint8(q[0]), uint8(q[1]), uint8(q[2]), 255},
				{uint8(255 - min(255, d*8)), uint8(255 - min(255, d*8)), 255, 255},
			}
			for c, col := range cells {
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						img.Set((c*(w+1)+xx)*scale+sx, yy*scale+sy, col)
					}
				}
			}
		}
	}
	file := filepath.Join(out, fmt.Sprintf("%s.crop-%d-%d.png", name, x, y))
	writePNG(file, img)
	fmt.Println(file)
}

// dumpPixels prints golden and ours for a row of pixels.
func dumpPixels(name, golden, out string, x, y, n int) {
	gold := readPNG(filepath.Join(golden, name+".png"))
	got := readPNG(filepath.Join(out, name+".png"))
	for i := 0; i < n; i++ {
		fmt.Printf("(%d,%d) golden %v ours %v\n", x+i, y, rgb(gold, x+i, y), rgb(got, x+i, y))
	}
}

func dumpColumn(name, golden, out string, x, y, n int) {
	gold := readPNG(filepath.Join(golden, name+".png"))
	got := readPNG(filepath.Join(out, name+".png"))
	for i := 0; i < n; i++ {
		fmt.Printf("(%d,%d) golden %v ours %v\n", x, y+i, rgb(gold, x, y+i), rgb(got, x, y+i))
	}
}
