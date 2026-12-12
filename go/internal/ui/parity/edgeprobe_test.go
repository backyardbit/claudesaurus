//go:build darwin && skia && native

package parity

import (
	"image"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
)

// Chromium 158.0.8127.18, 800x600 CSS pixels at 2x. The black-on-white
// samples below measure coverage, including both sides of a tile seam.
// All boxes are absolutely positioned with border-box sizing.
func TestEdgeCoverage(t *testing.T) {
	old := layout.Zoom
	layout.Zoom = 2
	defer func() { layout.Zoom = old }()
	root := &layout.Node{Tag: "div", W: 1600, H: 1200, S: layout.Style{Opacity: 1}}
	box := func(x, y, w, h, r float64) *layout.Node {
		n := &layout.Node{Tag: "div", X: x * 2, Y: y * 2, W: w * 2, H: h * 2, S: layout.Style{Opacity: 1, Background: css.Black, Radius: r}}
		root.Add(n)
		return n
	}
	box(628.5, 24, 52.75, 22.25, 13.25).S.Opacity = .4
	box(12.5, 150.25, 52.75, 22.25, 6.25)
	icon := box(188.5, 150.25, 14, 14, 0)
	icon.S.Background = css.Transparent
	g := &paint.Shape{Kind: "g"}
	for _, d := range []string{"m5 12 7-7 7 7", "M12 19V5"} {
		g.Kids = append(g.Kids, &paint.Shape{Kind: "path", D: d, Stroke: &css.Black, StrokeWidth: 2, Cap: 1, Join: 1})
	}
	icon.Content = &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: g}
	queue := box(22.5, 241, 755, 33.5, 10)
	queue.S.Border = [4]float64{1, 1, 1, 1}
	queue.S.BorderColor = css.Black
	queue.S.Dashed = true
	queue.S.Background = css.Transparent
	// box-shadow: 0 8px 28px color-mix(in oklab, black 16%, transparent)
	shadow := []layout.Shadow{{Y: 8, Blur: 28, Color: css.Black.WithAlpha(.16)}}
	box(22.5, 356, 755, 42, 12).S.Shadows = shadow
	menu := box(22.5, 540, 755, 26, 12)
	menu.S.Shadows = shadow
	menu.S.Position = layout.Absolute
	menu.S.ZIndex = 2
	menu.S.Overflow = true
	menu.Content = paint.Layer(func(*layout.Node) bool { return true })

	img := image.NewNRGBA(image.Rect(0, 0, 1600, 1200))
	c, err := paint.Metal(1600, paint.TileHeight(1200))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var tc paint.TileCache
	tc.Raster(c, root, 1200, false, func(y, end, origin int) {
		tile := c.Image()
		copy(img.Pix[y*img.Stride:end*img.Stride], tile.Pix[(y-origin)*img.Stride:])
	})
	row := func(x, y int, samples ...uint8) {
		t.Helper()
		for i, want := range samples {
			got := img.NRGBAAt(x+i, y)
			if got.R != want || got.G != want || got.B != want || got.A != 255 {
				t.Errorf("(%d,%d) = %v, want opaque gray %d", x+i, y, got, want)
			}
		}
	}
	row(1272, 48, 255, 235, 210, 190, 174, 162, 155, 153)
	row(25, 304, 255, 255, 255, 186, 9, 0)
	for _, y := range []int{318, 319} {
		row(388, y, 255, 212, 0, 0, 212, 255)
	}
	row(53, 485, 255, 191, 0, 0, 96, 195, 255)
	row(35, 745, 245, 245, 244, 244, 243, 243, 243, 242, 242, 242, 0)
	row(44, 1115, 244, 243, 52, 0)
}
