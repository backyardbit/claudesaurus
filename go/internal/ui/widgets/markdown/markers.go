//go:build darwin && skia

package markdown

import (
	"math"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

type listMarker string

func (m listMarker) Paint(c paint.Canvas, n *ui.Node) {
	z := layout.Zoom
	s := &n.S
	size := s.FontSize * z
	a, d := s.FontMetrics()
	base := math.Round(n.Y) + a + math.Floor((layout.LU(size*s.LineHeight)-a-d)/2)
	col := gfx.Color(s.Color.Float32())
	if m == "•" || m == "◦" || m == "▪" {
		r := math.Round(a / 5)
		x, y := float32(n.X-size*.7), float32(math.Round(base-a*.3))
		if m == "▪" {
			side := float32(2 * r)
			c.FillRRect(gfx.Rect{x - side/2, y - side/2, side, side}, gfx.Radii{}, col, false)
		} else if m == "•" {
			r = math.Floor(a / 5)
			c.Oval(x, y, float32(r), float32(r), &col, nil)
		} else {
			c.Oval(x, y, float32(r-z/2), float32(r-z/2), nil, &gfx.Stroke{Width: 1, Color: col})
		}
		return
	}
	sCopy := *s
	s = &sCopy
	s.Features += ",tnum"
	t := string(m) + " "
	c.Text(s.Face.Font, float32(size), float32(s.Weight), t, s.Features, float32(n.X-layout.LUCeil(s.TextWidth(t))), float32(base), col, gfx.TextStyle{Edging: 1, Subpixel: true})
}

type checkbox bool

func (b checkbox) Paint(c paint.Canvas, n *ui.Node) {
	x, y, w, h := paint.SnapRect(n.X, n.Y, n.W, n.H)
	c.Concat([6]float32{float32(w / 13), 0, 0, float32(h / 13), float32(x), float32(y)})
	gray := func(v float32) gfx.Color { return gfx.Color{v, v, v, 1} }

	if b {
		c.FillRRect(gfx.Rect{0, 0, 13, 13}, gfx.Uniform(2), gray(208./255), true)
		c.Path("M2.6 6.5L5.2 9.1L10.4 2.6", nil, &gfx.Stroke{Width: 2.08, Color: gray(236. / 255), Miter: 4})
		return
	}
	c.FillRRect(gfx.Rect{0, 0, 13, 13}, gfx.Uniform(2), gray(247./255), true)
	c.FillDRRect(gfx.Rect{0, 0, 13, 13}, gfx.Uniform(2.5), gfx.Rect{1, 1, 11, 11}, gfx.Uniform(1.5), gray(208./255), true)
}
