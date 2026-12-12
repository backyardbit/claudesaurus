// Package paint draws a laid-out tree with Skia, following Blink's painters: box decorations on
// pixel-snapped rects, box shadows as blurred rounded rects clipped out of the box, inline SVG
// snapped to its border box, text at its fragment's baseline.
package paint

import (
	"math"
	"sort"

	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/layout"
)

// Background is an element's CSS background-image: an SVG drawn with background-size: contain,
// centred.
type Background struct{ SVG *SVG }

// Placeholder is a textarea's placeholder text, painted in its content box.
type Placeholder struct {
	Text  string
	Color css.Color
}

// Options switch between candidate behaviours, to measure which matches Chromium.
type Options struct {
	Text gfx.TextStyle
	// BleedShrink insets a background under an opaque border by half the border width, as
	// Blink's kBackgroundBleedShrinkBackground does.
	BleedShrink bool
	NoText      bool // skip text, to isolate non-text pixels
}

type painter struct {
	s   *gfx.Surface
	opt Options
}

// Paint draws the tree. Positioned boxes with a z-index paint after everything else, in z order.
func Paint(s *gfx.Surface, root *layout.Node, opt Options) {
	p := &painter{s, opt}
	var later []*layout.Node
	p.node(root, &later)
	sort.SliceStable(later, func(i, j int) bool { return later[i].S.ZIndex < later[j].S.ZIndex })
	for _, n := range later {
		var none []*layout.Node
		p.node(n, &none)
	}
}

func snap(v float64) float64 { return math.Floor(v + 0.5) }

// SnapRect is Blink's ToPixelSnappedRect.
func SnapRect(x, y, w, h float64) (float64, float64, float64, float64) {
	x0, y0 := snap(x), snap(y)
	return x0, y0, snap(x+w) - x0, snap(y+h) - y0
}

func rect(x, y, w, h float64) gfx.Rect {
	return gfx.Rect{float32(x), float32(y), float32(w), float32(h)}
}

// radii gives the box's corner radii in device px for a w x h box, constrained as CSS requires.
func radii(n *layout.Node, w, h float64) [4][2]float64 {
	var rx, ry float64
	if n.S.RadiusPct {
		rx, ry = w*n.S.Radius/100, h*n.S.Radius/100
	} else {
		rx = n.S.Radius * layout.Zoom
		ry = rx
	}
	f := 1.0
	if rx > 0 {
		f = math.Min(f, w/(2*rx))
	}
	if ry > 0 {
		f = math.Min(f, h/(2*ry))
	}
	r := [2]float64{rx * f, ry * f}
	return [4][2]float64{r, r, r, r}
}

func toRadii(r [4][2]float64) gfx.Radii {
	var g gfx.Radii
	for i := 0; i < 4; i++ {
		g[2*i], g[2*i+1] = float32(r[i][0]), float32(r[i][1])
	}
	return g
}

// inset shrinks a rounded rect by per-side widths, reducing each radius by its sides' insets.
func inset(x, y, w, h float64, r [4][2]float64, t, ri, b, l float64) (gfx.Rect, gfx.Radii) {
	in := [4][2]float64{
		{math.Max(0, r[0][0]-l), math.Max(0, r[0][1]-t)},
		{math.Max(0, r[1][0]-ri), math.Max(0, r[1][1]-t)},
		{math.Max(0, r[2][0]-ri), math.Max(0, r[2][1]-b)},
		{math.Max(0, r[3][0]-l), math.Max(0, r[3][1]-b)},
	}
	return rect(x+l, y+t, w-l-ri, h-t-b), toRadii(in)
}

func (p *painter) node(n *layout.Node, later *[]*layout.Node) {
	if n.IsText {
		if p.opt.NoText {
			return
		}
		for _, f := range n.Frags {
			p.s.Text(n.S.Face.Font, float32(n.S.FontSize*layout.Zoom), float32(n.S.Weight), f.Text, n.S.Features,
				float32(f.X), float32(f.Baseline), gfx.Color(n.S.Color.Float32()), p.opt.Text)
		}
		return
	}
	if n.S.Display == layout.None {
		return
	}
	s := p.s
	opened := 0
	if n.S.Opacity < 1 {
		s.SaveLayerAlpha(float32(n.S.Opacity))
		opened++
	}
	if n.S.RotateDeg != 0 {
		cx, cy := n.X+n.W/2, n.Y+n.H/2
		r := n.S.RotateDeg * math.Pi / 180
		c, si := math.Cos(r), math.Sin(r)
		s.Save()
		s.Concat(f32m([6]float64{c, si, -si, c, cx - c*cx + si*cy, cy - si*cx - c*cy}))
		opened++
	}
	x, y, w, h := SnapRect(n.X, n.Y, n.W, n.H)
	if n.S.RotateDeg != 0 {
		// A transformed box keeps its fractional offset in the transform, so its contents
		// are not snapped.
		x, y, w, h = n.X, n.Y, n.W, n.H
	}
	rr := radii(n, w, h)
	bt, br, bb, bl := n.S.Border[0]*layout.Zoom, n.S.Border[1]*layout.Zoom, n.S.Border[2]*layout.Zoom, n.S.Border[3]*layout.Zoom
	hasBorder := bt+br+bb+bl > 0 && n.S.BorderColor.A > 0

	for _, sh := range n.S.Shadows {
		p.shadow(n, sh, x, y, w, h, rr)
	}
	if n.S.Background.A > 0 {
		if p.opt.BleedShrink && hasBorder && n.S.BorderColor.A == 1 {
			r, rad := inset(x, y, w, h, rr, bt/2, br/2, bb/2, bl/2)
			s.FillRRect(r, rad, gfx.Color(n.S.Background.Float32()), true)
		} else {
			s.FillRRect(rect(x, y, w, h), toRadii(rr), gfx.Color(n.S.Background.Float32()), true)
		}
	}
	if hasBorder {
		r, rad := inset(x, y, w, h, rr, bt, br, bb, bl)
		s.FillDRRect(rect(x, y, w, h), toRadii(rr), r, rad, gfx.Color(n.S.BorderColor.Float32()), true)
	}
	switch c := n.Content.(type) {
	case *SVG:
		// SVGRootPainter: the viewport is the pixel-snapped border box.
		drawSVG(s, c, x, y, w, h)
	case *Background:
		drawSVG(s, c.SVG, x, y, w, h)
	case *Placeholder:
		if !p.opt.NoText {
			pt := n.S.Padding[0] * layout.Zoom
			a, d := n.S.FontMetrics()
			lh := layout.LU(n.S.FontSize * n.S.LineHeight * layout.Zoom)
			base := n.Y + pt + math.Floor((lh-(a+d))/2) + a
			s.Text(n.S.Face.Font, float32(n.S.FontSize*layout.Zoom), float32(n.S.Weight), c.Text, n.S.Features,
				float32(n.X+n.S.Padding[3]*layout.Zoom), float32(base), gfx.Color(c.Color.Float32()), p.opt.Text)
		}
	}
	if n.S.Overflow {
		s.Save()
		r, rad := inset(x, y, w, h, rr, bt, br, bb, bl)
		s.ClipRRect(r, rad, true, false)
		opened++
	}
	for _, k := range n.Kids {
		if !k.IsText && k.S.Position == layout.Absolute && k.S.ZIndex > 0 {
			*later = append(*later, k)
			continue
		}
		p.node(k, later)
	}
	for ; opened > 0; opened-- {
		s.Restore()
	}
}

// shadow paints an outer box shadow as Blink's BoxPainterBase does: the shadow's rounded rect
// (the border box, offset and spread), blurred with sigma = blur / 2, clipped out of the border
// box so it never shows under it.
func (p *painter) shadow(n *layout.Node, sh layout.Shadow, x, y, w, h float64, rr [4][2]float64) {
	s := p.s
	z := layout.Zoom
	s.Save()
	s.ClipRRect(rect(x, y, w, h), toRadii(rr), true, true)
	sp := sh.Spread * z
	r := rr
	for i := range r {
		for j := range r[i] {
			if r[i][j] > 0 {
				r[i][j] = math.Max(0, r[i][j]+sp)
			}
		}
	}
	s.BlurRRect(rect(x+sh.X*z-sp, y+sh.Y*z-sp, w+2*sp, h+2*sp), toRadii(r), gfx.Color(sh.Color.Float32()), float32(sh.Blur*z/2))
	s.Restore()
}
