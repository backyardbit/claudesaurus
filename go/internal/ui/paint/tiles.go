//go:build darwin && skia

package paint

import (
	"math"
	"reflect"
	"slices"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
)

// TileHeight follows cc/layers/tile_size_calculator.cc for a viewport layer.
func TileHeight(h int) int { return (h/4 + 2 + 31) &^ 31 }

// TileCache uses a single scratch surface and retains the pixels of each
// strip in the previous immutable frame. Reset on resize or backend changes.
type TileCache struct{ previous [][]command }

func same(a, b command) bool {
	switch a.(type) {
	case shapeOp, layerOp:
		return reflect.DeepEqual(a, b)
	}
	return a == b
}

// Raster calls write only for changed strips. origin includes the one
// overlapping texel on each side, while [y,end) partitions the output.
func (t *TileCache) Raster(c Canvas, root *layout.Node, h int, bare bool, write func(y, end, origin int)) {
	height := TileHeight(h)
	for i, y := 0, 0; y < h; i++ {
		origin := max(y-1, 0)
		end := min(h, origin+height-1)
		if i == len(t.previous) {
			t.previous = append(t.previous, nil)
		}
		old := t.previous[i]
		l := list{Canvas: c, top: float32(origin), bottom: float32(origin + height), ops: make([]command, 0, len(old))}
		l.Clear(gfx.Color{1, 1, 1, 1})
		l.Save()
		l.add(matrix{1, 0, 0, 1, 0, -float32(origin)})
		Paint(&l, root, Options{Text: gfx.TextStyle{Edging: 1, Subpixel: true}, BleedShrink: true, NoText: bare})
		l.Restore()
		if l.direct || !slices.EqualFunc(old, l.ops, same) {
			if !l.direct {
				l.replay()
				t.previous[i] = l.ops
			} else {
				t.previous[i] = nil
			}
			write(y, end, origin)
		}
		y = end
	}
}

// A promoted shadow is blurred in the layer's own tile grid. The clip
// determines Graphite's blur sampling, even for pixels far from the seam.
type layerOp struct {
	top, bottom, origin, height, width int
	ops                                []command
}

func (p *painter) overlay(l *list, n *layout.Node, later *[]*layout.Node, siblings ...*layout.Node) {
	// Enclose the visual overflow (three sigmas) in device pixels.
	top, bottom := n.Y, n.Y+n.H
	z := layout.Zoom
	for _, sh := range n.S.Shadows {
		if sh.Inset {
			continue
		}
		pad := (sh.Blur*1.5 + sh.Spread) * z
		top = min(top, n.Y+sh.Y*z-pad)
		bottom = max(bottom, n.Y+n.H+sh.Y*z+pad)
	}
	sub := list{Canvas: l.Canvas, top: float32(top), bottom: float32(bottom)}
	child := *p
	child.s, child.isolated = &sub, n
	child.node(n, later)
	for _, k := range siblings {
		child.node(k, later)
	}
	if top < float64(l.bottom) && bottom > float64(l.top) {
		l.add(layerOp{
			top: max(0, int(math.Floor(top))), bottom: int(math.Ceil(bottom)),
			origin: int(l.top), height: int(l.bottom - l.top), width: p.clip.Max.X, ops: sub.ops,
		})
	}
}

func (o layerOp) draw(c Canvas) {
	var tile *gfx.Surface
	dst, ok := c.(*gfx.Surface)
	if ok {
		tile, _ = gfx.NewSurface(o.width, o.height, dst.Backend())
	}
	if tile == nil {
		c.SaveLayerAlpha(1)
		for _, op := range o.ops {
			op.draw(c)
		}
		c.Restore()
		return
	}
	defer tile.Close()
	for y := o.top; y < o.bottom && y < o.origin+o.height; y += o.height - 2 {
		if y+o.height <= o.origin {
			continue
		}
		tile.Clear(gfx.Color{})
		tile.Save()
		tile.Concat([6]float32{1, 0, 0, 1, 0, -float32(y)})
		for _, op := range o.ops {
			op.draw(tile)
		}
		tile.Restore()
		dst.DrawTile(tile, y, min(1, y-o.top))
	}
}
