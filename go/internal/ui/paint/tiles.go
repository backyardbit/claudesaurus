//go:build darwin && skia

package paint

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"image"
)

func TileHeight(h int) int { return (h/4 + 2 + 31) &^ 31 }

func Tiles(c Canvas, root *layout.Node, w, h int, bare bool) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; {
		origin := max(y-1, 0)
		end := min(h, origin+TileHeight(h)-1)
		c.Clear(gfx.Color{1, 1, 1, 1})
		c.Save()
		c.Concat([6]float32{1, 0, 0, 1, 0, -float32(origin)})
		Paint(c, root, Options{Text: gfx.TextStyle{Edging: 1, Subpixel: true}, BleedShrink: true, NoText: bare})
		c.Restore()
		tile := c.Image()
		copy(out.Pix[y*out.Stride:end*out.Stride], tile.Pix[(y-origin)*tile.Stride:])
		y = end
	}
	return out
}
