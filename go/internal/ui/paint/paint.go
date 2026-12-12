//go:build skia && darwin

// Package paint draws a laid-out tree with Skia, following Blink's painters: box decorations on
// pixel-snapped rects, box shadows as blurred rounded rects clipped out of the box, inline SVG
// snapped to its border box, text at its fragment's baseline.
package paint

import (
	"fmt"
	"image"
	"math"
	"sort"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
)

// Content lets an editor or a replaced widget draw within the current layer.
type Content interface{ Paint(Canvas, *layout.Node) }

// Layer is optional Node.Content for a stacking context promoted by overlap.
// Promoted z-index overlays with clipped overflow are recorded as independent
// strips. Their descendants must use draw commands without pixel readback.
// Even at unit opacity, rasterizing on transparent changes RGB rounding.
type Layer func(*layout.Node) bool

// LayerGroup lets consecutive positioned siblings share a single composited
// surface. The first member (typically a scrim) bounds the whole group.
type LayerGroup struct{ id byte }

// TextContent gives editors the same glyph blending and no-text pass as DOM text.
// Coordinates are device pixels. The clip is the control border box.
type TextContent interface {
	PaintText(Canvas, *layout.Node, func(string, float64, float64, css.Color))
}

// Background is an element's CSS background-image: an SVG drawn with background-size: contain,
// centred.
type Background struct{ SVG *SVG }

// BackgroundRect gives the source SVG destination. Blink uses the snapped contain tile but samples a centred subset the
// size of the unsnapped box. SVGImage::DrawForContainer compensates
// only the source size for rounding the unzoomed SVG viewport.
func BackgroundRect(n *layout.Node) (float64, float64, float64, float64) {
	x, y, w, h := SnapRect(n.X, n.Y, n.W, n.H)
	axis := func(tile, box float64) (float64, float64) {
		if box <= 0 || tile <= 0 {
			return 0, 0
		}
		viewport := tile / layout.Zoom
		scale := tile / box
		return (box - tile) / 2 * scale * viewport / max(1, snap(viewport)), tile * scale
	}
	dx, dw := axis(w, n.W)
	dy, dh := axis(h, n.H)
	return x + dx, y + dy, dw, dh
}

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
	// BlendText draws text on the CPU after each layer's boxes, glyph by glyph, as Chromium's
	// macOS raster does (see gfx.BlendText); otherwise Skia draws it with the boxes.
	BlendText bool
}

type textRun struct {
	face        *layout.Face
	size, wght  float64
	text, feat  string
	x, baseline float64
	color       css.Color
	letter      float64
	clip        image.Rectangle
}

type painter struct {
	isolated *layout.Node
	phaseX   float64
	s        Canvas
	opt      Options
	texts    []textRun
	clip     image.Rectangle
	alpha    float64
}

// fontSize is the device font size after Blink's font cache precision: floored to hundredths.
func fontSize(st *layout.Style) float64 { return math.Floor(st.FontSize*layout.Zoom*100+1e-6) / 100 }

func (p *painter) text(st *layout.Style, text string, x, baseline float64, c css.Color) {
	if p.opt.BlendText {
		c.A *= p.alpha
	}
	if p.opt.NoText || p.clip.Empty() {
		return
	}
	if p.opt.BlendText {
		p.texts = append(p.texts, textRun{st.Face, fontSize(st), st.Weight, text, st.Features, x, baseline, c, st.LetterSpacing * layout.Zoom, p.clip})
		return
	}
	ts := p.opt.Text
	ts.LetterSpacing = float32(st.LetterSpacing * layout.Zoom)
	p.s.Text(st.Face.Font, float32(fontSize(st)), float32(st.Weight), text, st.Features,
		float32(x), float32(baseline), gfx.Color(c.Float32()), ts)
}

// flush blends the layer's text into the surface's pixels.
func (p *painter) flush() {
	if len(p.texts) == 0 {
		return
	}
	img := p.s.Image()
	for _, t := range p.texts {
		gfx.BlendText(img, t.face.Font, float32(t.size), float32(t.wght), t.text, t.feat,
			float32(t.x), float32(t.baseline), gfx.Color(t.color.Float32()), float32(t.letter), t.clip)
	}
	p.s.SetImage(img)
	p.texts = nil
}

// Paint draws the tree. Positioned boxes with a z-index paint after everything else, in z order.
func Paint(s Canvas, root *layout.Node, opt Options) {
	p := &painter{s: s, opt: opt, alpha: 1, clip: image.Rect(0, 0, int(root.W+0.5), int(root.H+0.5))}
	var later []*layout.Node
	p.node(root, &later)
	p.flush()
	for len(later) > 0 {
		sort.SliceStable(later, func(i, j int) bool { return later[i].S.ZIndex < later[j].S.ZIndex })
		n := later[0]
		later = later[1:]
		layer, _ := n.Content.(Layer)
		group, _ := n.Content.(*LayerGroup)
		if l, ok := s.(*list); ok && (group != nil || layer != nil && layer(n)) && n.S.Overflow && !opt.BlendText {
			count := 0
			for group != nil && count < len(later) && later[count].Content == group {
				count++
			}
			siblings := later[:count]
			later = later[count:]
			p.overlay(l, n, &later, siblings...)
		} else {
			p.node(n, &later)
		}
		p.flush()
	}
}

func snap(v float64) float64 { return math.Floor(v + 0.5) }

// SnapRect is Blink's ToPixelSnappedRect.
func SnapRect(x, y, w, h float64) (float64, float64, float64, float64) {
	x0, y0 := snap(x), snap(y)
	return x0, y0, snap(x+w) - x0, snap(y+h) - y0
}

// The scrollbar uses an integer track. Round its proportional thumb length
// before computing the offset, which truncates to a device pixel.
func thumbGeometry(track, scroll, limit, zoom float64) (start, length float64) {
	if limit <= 0 {
		return 0, 0
	}
	length = max(12*zoom, snap(track*track/(track+limit)))
	if length >= track {
		return 0, 0
	}
	return math.Floor((track - length) * (scroll / limit)), length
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
	if n.S.Visibility == "hidden" || n.S.Display == layout.None {
		return
	}
	if n.IsText {
		for _, f := range n.Frags {
			if f.SelectedW > 0 {
				p.s.FillRRect(rect(f.SelectedX, f.Y, f.SelectedW, f.H), gfx.Radii{}, gfx.Color(n.S.Selection.Float32()), false)
			}
			if n.S.Decoration == "underline" || n.S.Decoration == "line-through" {
				thickness := max(1, snap(n.S.FontSize*layout.Zoom/16))
				y := f.Baseline + layout.Zoom
				if n.S.Decoration == "line-through" {
					y = f.Y + f.H/2
					thickness = max(1, snap(n.S.FontSize*layout.Zoom/10))
				}
				p.s.FillRRect(rect(f.X, snap(y), f.W, thickness), gfx.Radii{}, gfx.Color(n.S.Color.Float32()), true)
			}
			// Blink snaps each line's top to a whole pixel; the baseline keeps its offset.
			p.text(&n.S, f.Text, f.X, snap(f.LineTop)+f.Baseline-f.LineTop, n.S.Color)
		}
		return
	}
	s := p.s
	clip, alpha := p.clip, p.alpha
	layer, _ := n.Content.(Layer)
	promoted := layer != nil && (p.isolated == n || layer(n))
	// A floating control can overlap a scroller without an explicit z-index.
	// Preserve its paint order while blurring on its own layer tile grid.
	if l, ok := s.(*list); ok && promoted && p.isolated == nil && n.S.Position == layout.Absolute && n.S.ZIndex == 0 && len(n.S.Shadows) > 0 && !p.opt.BlendText {
		p.overlay(l, n, later)
		return
	}
	p.alpha *= n.S.Opacity
	opened := 0
	if n.S.Opacity < 1 || promoted && p.isolated != n {
		s.SaveLayerAlpha(float32(n.S.Opacity))
		opened++
	}
	phaseX := p.phaseX
	// Layout has already translated the text runs. Snap boxes and SVG origins
	// in the composited layer's local coordinates before translating them.
	if promoted && n.S.TranslateX.U == layout.Pct {
		dx := layout.LU(n.S.TranslateX.V*n.W/100 + n.S.TranslateX.Offset*layout.Zoom)
		p.phaseX += dx - snap(dx)
	}
	if n.S.Scale > 0 && n.S.Scale != 1 {
		scale, ox, oy := n.ScaleTransform()
		// The paint origin snaps independently of the logical DOM rectangle.
		ox += snap(n.X) - n.X
		oy += snap(n.Y) - n.Y
		s.Save()
		s.Concat(f32m([6]float64{scale, 0, 0, scale, ox * (1 - scale), oy * (1 - scale)}))
		opened++
	}
	x, y, w, h := SnapRect(n.X-p.phaseX, n.Y, n.W, n.H)
	x += p.phaseX
	if n.S.RotateDeg != 0 || n.S.SkewDeg != [2]float64{} {
		cx, cy := x+n.W/2, y+n.H/2
		r := n.S.RotateDeg * math.Pi / 180
		c, si := math.Cos(r), math.Sin(r)
		// Compose rotate() skew() about the same transform origin.
		kx, ky := math.Tan(n.S.SkewDeg[0]*math.Pi/180), math.Tan(n.S.SkewDeg[1]*math.Pi/180)
		a, b, d, e := c-si*ky, si+c*ky, c*kx-si, si*kx+c
		s.Save()
		s.Concat(f32m([6]float64{a, b, d, e, cx - a*cx - d*cy, cy - b*cx - e*cy}))
		opened++
	}
	rr := radii(n, w, h)
	bt, br, bb, bl := n.S.Border[0]*layout.Zoom, n.S.Border[1]*layout.Zoom, n.S.Border[2]*layout.Zoom, n.S.Border[3]*layout.Zoom
	if len(n.Slices) < 2 {
		p.decorate(n, x, y, w, h, rr, bt, br, bb, bl)
	} else {
		for i, f := range n.Slices {
			sx, sy, sw, sh := SnapRect(n.X+f.X, n.Y+f.Y, f.W, f.H)
			corners := radii(n, sw, sh)
			left, right := bl, br
			if i != 0 {
				corners[0], corners[3] = [2]float64{}, [2]float64{}
				left = 0
			}
			if i < len(n.Slices)-1 {
				corners[1], corners[2] = [2]float64{}, [2]float64{}
				right = 0
			}
			p.decorate(n, sx, sy, sw, sh, corners, bt, right, bb, left)
		}
	}
	switch c := n.Content.(type) {
	case TextContent:
		s.Save()
		s.ClipRRect(rect(x, y, w, h), gfx.Radii{}, false, false)
		prev := p.clip
		p.clip = p.clip.Intersect(image.Rect(int(x), int(y), int(x+w), int(y+h)))
		c.PaintText(s, n, func(t string, x, y float64, color css.Color) { p.text(&n.S, t, x, y, color) })
		p.clip = prev
		s.Restore()
	case Content:
		s.Save()
		c.Paint(s, n)
		s.Restore()
	case *SVG:
		// SVGRootPainter: snap the origin and preserve the inline viewBox scale.
		drawSVG(s, c, n, x, y, n.W, n.H)
	case *Background:
		sx, sy, sw, sh := BackgroundRect(n)
		s.Save()
		s.ClipRRect(rect(x, y, w, h), gfx.Radii{}, false, false)
		drawSVG(s, c.SVG, nil, sx, sy, sw, sh)
		s.Restore()
	case *Placeholder:
		pt := n.S.Padding[0] * layout.Zoom
		a, d := n.S.FontMetrics()
		lh := layout.LU(layout.LURound(n.S.FontSize*layout.Zoom) * n.S.LineHeight)
		base := snap(n.Y+pt) + math.Floor((lh-(a+d))/2) + a
		p.text(&n.S, c.Text, n.X+n.S.Padding[3]*layout.Zoom, base, c.Color)
	}
	if n.S.Overflow {
		s.Save()
		r, rad := inset(x, y, w, h, rr, bt, br, bb, bl)
		s.ClipRRect(r, rad, true, false)
		p.clip = p.clip.Intersect(image.Rect(int(x+bl), int(y+bt), int(x+w-br), int(y+h-bb)))
		opened++
	}
	for _, k := range n.Kids {
		if !k.IsText && k.S.Position == layout.Absolute && k.S.ZIndex > 0 {
			*later = append(*later, k)
			continue
		}
		p.node(k, later)
	}
	if n.Computed["scrollbar-width"] != "none" && (n.MaxScrollX > 0 || n.MaxScrollY > 0) {
		z := layout.Zoom
		// A composited thumb is rasterized on transparent first. Drawing its
		// antialiased ends directly over the track changes their coverage.
		drawThumb := func(r gfx.Rect) {
			s.SaveLayerAlpha(1)
			s.FillRRect(r, gfx.Uniform(float32(3*z)), gfx.Color(n.S.Thumb.Float32()), true)
			s.Restore()
		}
		if start, length := thumbGeometry(w, n.ScrollX, n.MaxScrollX, z); length > 0 {
			drawThumb(rect(x+start+2*z, y+h-8*z, length-4*z, 6*z))
		}
		if start, length := thumbGeometry(h, n.ScrollY, n.MaxScrollY, z); length > 0 {
			drawThumb(rect(x+w-8*z, y+start+2*z, 6*z, length-4*z))
		}
	}
	p.clip, p.alpha, p.phaseX = clip, alpha, phaseX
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
	// ClipToBorderEdge insets the clip under opaque fills to avoid AA gaps.
	if n.S.Background.A == 1 {
		r, radii := inset(x, y, w, h, rr, 1, 1, 1, 1)
		s.ClipRRect(r, radii, true, true)
	} else {
		s.ClipRRect(rect(x, y, w, h), toRadii(rr), true, true)
	}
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

func (p *painter) decorate(n *layout.Node, x, y, w, h float64, rr [4][2]float64, bt, br, bb, bl float64) {
	s := p.s
	hasBorder := bt+br+bb+bl > 0 && n.S.BorderColor.A > 0

	for i := len(n.S.Shadows) - 1; i >= 0; i-- {
		sh := n.S.Shadows[i]
		if !sh.Inset {
			p.shadow(n, sh, x, y, w, h, rr)
		}
	}
	if g := n.S.Gradient; g != nil {
		s.Save()
		s.ClipRRect(rect(x, y, w, h), toRadii(rr), true, false)
		s.StepGradient(rect(x, y, w, h), gfx.Color(g.Start.Float32()), gfx.Color(g.End.Float32()), float32(max(0, min(1, g.Fraction))))
		s.Restore()
	}
	if n.S.Background.A > 0 {
		// Inline box decorations paint the full background behind the border.
		if p.opt.BleedShrink && n.S.Display != layout.Inline && hasBorder && n.S.BorderColor.A == 1 {
			r, rad := inset(x, y, w, h, rr, bt/2, br/2, bb/2, bl/2)
			s.FillRRect(r, rad, gfx.Color(n.S.Background.Float32()), true)
		} else {
			s.FillRRect(rect(x, y, w, h), toRadii(rr), gfx.Color(n.S.Background.Float32()), true)
		}
	}
	for _, sh := range n.S.Shadows {
		if sh.Inset && sh.X > 0 {
			s.Save()
			s.ClipRRect(rect(x, y, w, h), toRadii(rr), true, false)
			s.FillRRect(rect(x, y, sh.X*layout.Zoom, h), gfx.Radii{}, gfx.Color(sh.Color.Float32()), false)
			s.Restore()
		}
	}
	// A collapsed table rule is centered on the row boundary.
	if hasBorder && (n.Tag == "td" || n.Tag == "th") && bt+br+bl == 0 {
		s.FillRRect(rect(x, y+h-bb/2, w, bb), gfx.Radii{}, gfx.Color(n.S.BorderColor.Float32()), false)
	} else if hasBorder && n.S.Dashed {
		width := float32(bt)
		path := fmt.Sprintf("M%g %g h%g v%g h%g Z", x+bt/2, y+bt/2, w-bt, h-bt, bt-w)
		dash, gap := 3*width, 3*width
		if radius := rr[0][0] - bt/2; radius > 0 && bt > 0 {
			// Follow the rounded border centreline. Fit a whole number of
			// dash/gap pairs so the seam closes at the top-left tangent.
			dx, dy := w-bt-2*radius, h-bt-2*radius
			arc := func(dx, dy float64) string { return fmt.Sprintf("a%g %g 0 0 1 %g %g", radius, radius, dx, dy) }
			path = fmt.Sprintf("M%g %gh%g%sv%g%sh%g%sv%g%sZ", x+rr[0][0], y+bt/2, dx, arc(radius, radius), dy, arc(-radius, radius), -dx, arc(-radius, -radius), -dy, arc(radius, -radius))
			length := math.Floor(2*(dx+dy) + gfx.CircleLength(0, 0, radius))
			pairs := max(1, math.Round(length/(5*bt)))
			gap = max(0, float32(length/pairs)-dash)
		}
		s.Save()
		s.ClipRRect(rect(x, y, w, h), toRadii(rr), true, false)
		inner, radii := inset(x, y, w, h, rr, bt, br, bb, bl)
		s.ClipRRect(inner, radii, true, true)
		s.Path(path, nil, &gfx.Stroke{Color: gfx.Color(n.S.BorderColor.Float32()), Width: width * 2, Dash: []float32{dash, gap}})
		s.Restore()
	} else if hasBorder && bt == 0 && bl == 0 && br > 0 && bb > 0 && rr == [4][2]float64{} {
		// A double rounded rect antialiases even coincident edges. Trace
		// only the two visible sides of this rectangular border.
		path := fmt.Sprintf("M%g %g h%g v%g h-%g v-%g h%g Z", x+w-br, y, br, h, w, bb, w-br)
		color := gfx.Color(n.S.BorderColor.Float32())
		s.Path(path, &color, nil)
	} else if hasBorder {
		r, rad := inset(x, y, w, h, rr, bt, br, bb, bl)
		s.FillDRRect(rect(x, y, w, h), toRadii(rr), r, rad, gfx.Color(n.S.BorderColor.Float32()), true)
		if left := n.S.LeftBorderColor; left != nil && bl > 0 {
			// Extend the two corner joins into the clipped-out interior.
			depth := min(w/2, max(bl, rr[0][0], rr[3][0]))
			path := fmt.Sprintf("M%g %g L%g %g L%g %g L%g %g Z", x, y, x+depth, y+depth*bt/bl, x+depth, y+h-depth*bb/bl, x, y+h)
			s.Save()
			s.ClipPath(path)
			s.FillDRRect(rect(x, y, w, h), toRadii(rr), r, rad, gfx.Color(left.Float32()), true)
			s.Restore()
		}
	}
	if n.S.OutlineWidth > 0 {
		d := n.S.OutlineOffset * layout.Zoom
		width := n.S.OutlineWidth * layout.Zoom
		rad := func(v float64) gfx.Radii { return gfx.Uniform(float32(max(0, rr[0][0]+v))) }
		expand := func(v float64) gfx.Rect { return rect(x-v, y-v, w+2*v, h+2*v) }
		s.FillDRRect(expand(d+width), rad(d+width), expand(d), rad(d), gfx.Color(n.S.OutlineColor.Float32()), true)
	}
}
