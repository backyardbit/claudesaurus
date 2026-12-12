//go:build skia && darwin

package paint

import (
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
)

type ringRecorder struct {
	Canvas
	outer, inner       gfx.Rect
	outerRad, innerRad gfx.Radii
}

func (c *ringRecorder) FillDRRect(o gfx.Rect, or gfx.Radii, i gfx.Rect, ir gfx.Radii, _ gfx.Color, _ bool) {
	c.outer, c.inner, c.outerRad, c.innerRad = o, i, or, ir
}

func TestStrokeOnlyRect(t *testing.T) {
	c := new(ringRecorder)
	color := css.Hex("#1f2328")
	drawShape(c, &Shape{Kind: "rect", X: 8, Y: 8, W: 14, H: 14, Rx: 2, Ry: 2, Stroke: &color, StrokeWidth: 2}, nil)
	if c.outer != (gfx.Rect{7, 7, 16, 16}) || c.inner != (gfx.Rect{9, 9, 12, 12}) || c.outerRad != gfx.Uniform(3) || c.innerRad != gfx.Uniform(1) {
		t.Fatalf("copy icon stroke = %+v", c)
	}
}
