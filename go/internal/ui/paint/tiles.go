//go:build darwin && skia

package paint

import (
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
	if _, ok := a.(shapeOp); ok {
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
