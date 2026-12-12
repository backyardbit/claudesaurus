//go:build skia && darwin

package paint

import (
	"math"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
)

// SVG is inline SVG content: a viewBox and a tree of shapes whose presentation (fill, stroke,
// opacity) is already resolved from the stylesheet, as computed style would give it.
type SVG struct {
	ViewBox [4]float64
	Root    *Shape
}

// Shape is an SVG element: g, path, circle, ellipse or rect.
type Shape struct {
	// UseStyle binds presentation attributes to the corresponding retained SVG child.
	UseStyle                      bool
	ClipPath                      string
	DashOffset                    float64
	Kind                          string
	D                             string
	Cx, Cy, R, Rx, Ry, X, Y, W, H float64
	Fill                          *css.Color // nil: none
	Stroke                        *css.Color // nil: none
	StrokeWidth                   float64
	Cap, Join                     int // gfx stroke cap and join
	Dash                          []float64
	PathLength                    float64 // pathLength attribute, 0 = none
	Opacity                       float64 // 0 is treated as 1; use Hidden for none
	Transform                     *[6]float64
	Kids                          []*Shape
}

func Mat(a, b, c, d, e, f float64) *[6]float64 { return &[6]float64{a, b, c, d, e, f} }

// Rotate is SVG's rotate(deg cx cy).
func Rotate(deg, cx, cy float64) *[6]float64 {
	r := deg * math.Pi / 180
	c, s := math.Cos(r), math.Sin(r)
	return Mat(c, s, -s, c, cx-c*cx+s*cy, cy-s*cx-c*cy)
}

func f32m(m [6]float64) [6]float32 {
	return [6]float32{float32(m[0]), float32(m[1]), float32(m[2]), float32(m[3]), float32(m[4]), float32(m[5])}
}

func col(c *css.Color, opacity float64) *gfx.Color {
	if c == nil {
		return nil
	}
	v := c.WithAlpha(c.A * opacity).Float32()
	g := gfx.Color(v)
	return &g
}

// drawSVG paints content into the box at device rect (x, y, w, h), mapping the viewBox with
// preserveAspectRatio xMidYMid meet.
func drawSVG(s Canvas, svg *SVG, node *layout.Node, x, y, w, h float64) {
	vb := svg.ViewBox
	scale := math.Min(w/vb[2], h/vb[3])
	tx := x + (w-vb[2]*scale)/2 - vb[0]*scale
	ty := y + (h-vb[3]*scale)/2 - vb[1]*scale
	s.Save()
	s.Concat(f32m([6]float64{scale, 0, 0, scale, tx, ty}))
	drawShape(s, svg.Root, node)
	s.Restore()
}

func drawShape(s Canvas, sh *Shape, node *layout.Node) {
	if sh.UseStyle && node != nil {
		styled := *sh
		st := node.S
		if st.StrokeWidth > 0 {
			styled.StrokeWidth = st.StrokeWidth
		}
		if st.Stroke != nil {
			styled.Stroke = st.Stroke
		}
		if st.Fill != nil {
			styled.Fill = st.Fill
		}
		if st.RoundCap {
			styled.Cap = 1
		}
		if st.Dash != [2]float64{} {
			styled.Dash = st.Dash[:]
		}
		sh = &styled
	}
	op := sh.Opacity
	if op == 0 {
		op = 1
	}
	if sh.Transform != nil {
		s.Save()
		s.Concat(f32m(*sh.Transform))
		defer s.Restore()
	}
	if sh.ClipPath != "" {
		s.Save()
		s.ClipPath(sh.ClipPath)
		defer s.Restore()
	}
	if sh.Kind == "g" {
		if op < 1 {
			s.SaveLayerAlpha(float32(op))
			defer s.Restore()
		}
		for i, k := range sh.Kids {
			var child *layout.Node
			if node != nil && i < len(node.Kids) {
				child = node.Kids[i]
			}
			drawShape(s, k, child)
		}
		return
	}
	// A lone shape's opacity is folded into its paint, as cc folds a one-draw layer.
	fill := col(sh.Fill, op)
	var st *gfx.Stroke
	if sh.Stroke != nil && sh.StrokeWidth > 0 {
		st = &gfx.Stroke{Color: *col(sh.Stroke, op), Width: float32(sh.StrokeWidth), Cap: sh.Cap, Join: sh.Join}
		if len(sh.Dash) > 0 {
			scale := 1.0
			if sh.PathLength > 0 {
				scale = shapeLength(sh) / sh.PathLength
			}
			st.DashOffset = float32(sh.DashOffset * scale)
			for _, d := range sh.Dash {
				st.Dash = append(st.Dash, float32(d*scale))
			}
		}
	}
	switch sh.Kind {
	case "path":
		s.Path(sh.D, fill, st)
	case "circle":
		s.Oval(float32(sh.Cx), float32(sh.Cy), float32(sh.R), float32(sh.R), fill, st)
	case "ellipse":
		s.Oval(float32(sh.Cx), float32(sh.Cy), float32(sh.Rx), float32(sh.Ry), fill, st)
	case "rect":
		r := gfx.Rect{float32(sh.X), float32(sh.Y), float32(sh.W), float32(sh.H)}
		rx := float32(sh.Rx)
		if fill != nil {
			s.FillRRect(r, gfx.Uniform(rx), *fill, true)
		}
		if st != nil {
			// SVG strokes straddle the rectangle. A centred ring preserves
			// the rounded corners without approximating arcs with SVG paths.
			half := st.Width / 2
			outer := gfx.Rect{r[0] - half, r[1] - half, r[2] + st.Width, r[3] + st.Width}
			inner := gfx.Rect{r[0] + half, r[1] + half, r[2] - st.Width, r[3] - st.Width}
			radius := rx + half
			if rx == 0 && st.Join != 1 {
				radius = 0
			}
			if inner[2] <= 0 || inner[3] <= 0 {
				s.FillRRect(outer, gfx.Uniform(radius), st.Color, true)
			} else {
				s.FillDRRect(outer, gfx.Uniform(radius), inner, gfx.Uniform(max(0, rx-half)), st.Color, true)
			}
		}
	}
}

func shapeLength(sh *Shape) float64 {
	switch sh.Kind {
	case "circle":
		return gfx.CircleLength(sh.Cx, sh.Cy, sh.R)
	}
	return 0
}
