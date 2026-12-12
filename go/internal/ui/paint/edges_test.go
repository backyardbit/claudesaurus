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
