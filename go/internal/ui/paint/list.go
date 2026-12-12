//go:build darwin && skia

package paint

import (
	"image"
	"slices"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
)

// Record what actually reached the canvas, including custom Content and
// selection. Comparing values also catches edits made in place on retained
// nodes. Each command owns its inputs until the next frame.
type command interface{ draw(Canvas) }

type list struct {
	Canvas
	ops         []command
	top, bottom float32
	transformed bool
	stack       []bool
	direct      bool
}

func (l *list) add(op command) {
	if l.direct {
		op.draw(l.Canvas)
		return
	}
	l.ops = append(l.ops, op)
}
func (l *list) replay() {
	for _, op := range l.ops {
		op.draw(l.Canvas)
	}
}

// Widgets that access pixels need the preceding draws immediately. Bypass
// caching for that tile, including the next frame if the widget disappears.
func (l *list) flush() {
	if !l.direct {
		l.replay()
		l.direct = true
	}
}
func (l *list) Image() *image.NRGBA       { l.flush(); return l.Canvas.Image() }
func (l *list) SetImage(img *image.NRGBA) { l.flush(); l.Canvas.SetImage(img) }

type clearOp gfx.Color

func (o clearOp) draw(c Canvas)   { c.Clear(gfx.Color(o)) }
func (l *list) Clear(c gfx.Color) { l.add(clearOp(c)) }

type saveOp struct {
	layer bool
	alpha float32
}

func (o saveOp) draw(c Canvas) {
	if o.layer {
		c.SaveLayerAlpha(o.alpha)
	} else {
		c.Save()
	}
}
func (l *list) Save() { l.stack = append(l.stack, l.transformed); l.add(saveOp{}) }
func (l *list) SaveLayerAlpha(a float32) {
	l.stack = append(l.stack, l.transformed)
	l.add(saveOp{true, a})
}

type restoreOp struct{}

func (restoreOp) draw(c Canvas) { c.Restore() }
func (l *list) Restore() {
	i := len(l.stack) - 1
	l.transformed = l.stack[i]
	l.stack = l.stack[:i]
	// Chromium folds a layer containing one simple draw into that draw's
	// paint. An intermediate 8-bit surface would quantize edge coverage twice.
	if n := len(l.ops); !l.direct && n >= 2 {
		if save, ok := l.ops[n-2].(saveOp); ok && save.layer && save.alpha < 1 {
			if fill, ok := l.ops[n-1].(fillOp); ok {
				fill.color[3] *= save.alpha
				l.ops[n-2] = fill
				l.ops = l.ops[:n-1]
				return
			}
		}
	}
	l.add(restoreOp{})
}

type matrix [6]float32

func (m matrix) draw(c Canvas)      { c.Concat(m) }
func (l *list) Concat(m [6]float32) { l.transformed = true; l.add(matrix(m)) }

type clipOp struct {
	r        gfx.Rect
	rad      gfx.Radii
	aa, diff bool
}

func (o clipOp) draw(c Canvas)                                     { c.ClipRRect(o.r, o.rad, o.aa, o.diff) }
func (l *list) ClipRRect(r gfx.Rect, rad gfx.Radii, aa, diff bool) { l.add(clipOp{r, rad, aa, diff}) }

// Cull only ordinary device-space draws. Leave arbitrary paths and
// transformed geometry to Skia, whose bounds include joins and effects.
func (l *list) visible(y, h, pad float32) bool {
	return l.transformed || y+h+pad >= l.top && y-pad <= l.bottom
}

type gradientOp struct {
	r          gfx.Rect
	start, end gfx.Color
	cut        float32
}

func (o gradientOp) draw(c Canvas) { c.StepGradient(o.r, o.start, o.end, o.cut) }
func (l *list) StepGradient(r gfx.Rect, start, end gfx.Color, cut float32) {
	if l.visible(r[1], r[3], 1) {
		l.add(gradientOp{r, start, end, cut})
	}
}

type fillOp struct {
	r     gfx.Rect
	rad   gfx.Radii
	color gfx.Color
	aa    bool
}

func (o fillOp) draw(c Canvas) { c.FillRRect(o.r, o.rad, o.color, o.aa) }
func (l *list) FillRRect(r gfx.Rect, rad gfx.Radii, c gfx.Color, aa bool) {
	if l.visible(r[1], r[3], 1) {
		l.add(fillOp{r, rad, c, aa})
	}
}

type borderOp struct {
	outer gfx.Rect
	rad   gfx.Radii
	inner gfx.Rect
	in    gfx.Radii
	color gfx.Color
	aa    bool
}

func (o borderOp) draw(c Canvas) { c.FillDRRect(o.outer, o.rad, o.inner, o.in, o.color, o.aa) }
func (l *list) FillDRRect(r gfx.Rect, rad gfx.Radii, i gfx.Rect, in gfx.Radii, c gfx.Color, aa bool) {
	if l.visible(r[1], r[3], 1) {
		l.add(borderOp{r, rad, i, in, c, aa})
	}
}

type blurOp struct {
	r     gfx.Rect
	rad   gfx.Radii
	color gfx.Color
	sigma float32
}

func (o blurOp) draw(c Canvas) { c.BlurRRect(o.r, o.rad, o.color, o.sigma) }
func (l *list) BlurRRect(r gfx.Rect, rad gfx.Radii, c gfx.Color, sigma float32) {
	if l.visible(r[1], r[3], 4*sigma+2) {
		l.add(blurOp{r, rad, c, sigma})
	}
}

type textOp struct {
	f              gfx.Font
	size, weight   float32
	text, features string
	x, y           float32
	color          gfx.Color
	style          gfx.TextStyle
}

func (o textOp) draw(c Canvas) {
	c.Text(o.f, o.size, o.weight, o.text, o.features, o.x, o.y, o.color, o.style)
}
func (l *list) Text(f gfx.Font, size, weight float32, text, features string, x, y float32, c gfx.Color, s gfx.TextStyle) {
	if l.visible(y, 0, 2*size+2) {
		l.add(textOp{f, size, weight, text, features, x, y, c, s})
	}
}

type shapeOp struct {
	oval   bool
	rect   gfx.Rect
	path   string
	fill   *gfx.Color
	stroke *gfx.Stroke
}

func (o shapeOp) draw(c Canvas) {
	if o.oval {
		r := o.rect
		c.Oval(r[0], r[1], r[2], r[3], o.fill, o.stroke)
	} else {
		c.Path(o.path, o.fill, o.stroke)
	}
}
func (l *list) shape(o shapeOp, fill *gfx.Color, stroke *gfx.Stroke) {
	if fill != nil {
		v := *fill
		o.fill = &v
	}
	if stroke != nil {
		v := *stroke
		v.Dash = slices.Clone(v.Dash)
		o.stroke = &v
	}
	l.add(o)
}
func (l *list) Oval(x, y, rx, ry float32, f *gfx.Color, s *gfx.Stroke) {
	l.shape(shapeOp{oval: true, rect: gfx.Rect{x, y, rx, ry}}, f, s)
}
func (l *list) Path(path string, f *gfx.Color, s *gfx.Stroke) { l.shape(shapeOp{path: path}, f, s) }

// Keep immutable widget images in the display list. Identity is enough for
// bitmaps because widgets replace the image on change.
type bitmapOp struct {
	img *image.NRGBA
	r   gfx.Rect
}

func (o bitmapOp) draw(c Canvas) {
	if b, ok := c.(interface{ Bitmap(*image.NRGBA, gfx.Rect) }); ok {
		b.Bitmap(o.img, o.r)
	}
}
func (l *list) Bitmap(img *image.NRGBA, r gfx.Rect) {
	if l.visible(r[1], r[3], 1) {
		l.add(bitmapOp{img, r})
	}
}

type svgOp struct {
	doc string
	r   gfx.Rect
}

func (o svgOp) draw(c Canvas) {
	if b, ok := c.(interface{ SVG(string, gfx.Rect) bool }); ok {
		b.SVG(o.doc, o.r)
	}
}
func (l *list) SVG(doc string, r gfx.Rect) bool {
	if l.visible(r[1], r[3], 1) {
		l.add(svgOp{doc, r})
	}
	return true
}

// Keep SVG clips in order with the surrounding save/restore on tile replay.
type pathClip string

func (o pathClip) draw(c Canvas)  { c.ClipPath(string(o)) }
func (l *list) ClipPath(d string) { l.add(pathClip(d)) }

// A live frame is borrowed until BGRA returns. Replay the preceding draws
// before the producer can recycle it, and leave unrelated tiles cached.
func (l *list) BGRA(pix []byte, w, h int, dst gfx.Rect) {
	if l.visible(dst[1], dst[3], 1) {
		l.flush()
		l.Canvas.BGRA(pix, w, h, dst)
	}
}
