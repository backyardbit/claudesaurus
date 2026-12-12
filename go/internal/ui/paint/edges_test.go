//go:build darwin && skia

package paint

import (
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
)

func TestFoldSingleFill(t *testing.T) {
	for _, tt := range []struct {
		alpha      float32
		count, ops int
	}{
		{.4, 1, 1}, {.4, 2, 4}, {1, 1, 3},
	} {
		l := list{bottom: 100}
		l.SaveLayerAlpha(tt.alpha)
		for range tt.count {
			l.FillRRect(gfx.Rect{1, 2, 30, 40}, gfx.Uniform(6), gfx.Color{1, 0, 0, .5}, true)
		}
		l.Restore()
		if len(l.ops) != tt.ops || len(l.stack) != 0 {
			t.Fatalf("%+v got %#v", tt, l.ops)
		}
		if tt.ops == 1 && l.ops[0].(fillOp).color[3] != .2 {
			t.Errorf("folded fill %#v", l.ops[0])
		}
	}
}
func TestThumbGeometry(t *testing.T) {
	for _, tt := range []struct{ track, scroll, limit, start, length float64 }{
		{100, 0, 0, 0, 0},
		{100, 6, 51, 4, 66}, // The ideal offset is 4 after rounding the thumb.
		{100, 7, 51, 4, 66},
		{100, 51, 51, 34, 66},
		{100, 900, 900, 76, 24},
		{12, 20, 20, 0, 0},
	} {
		if x, w := thumbGeometry(tt.track, tt.scroll, tt.limit, 2); x != tt.start || w != tt.length {
			t.Errorf("%+v got %g,%g", tt, x, w)
		}
	}
}
