//go:build skia && darwin

// Package gfx is the native paint layer: a thin cgo binding to Skia
// drawing into an offscreen CPU, Ganesh-Metal or Graphite-Dawn-Metal surface.
// Every coordinate is in device pixels.
package gfx

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework CoreText -framework CoreGraphics -framework CoreFoundation -framework Metal -framework Foundation -framework ImageIO -framework ApplicationServices -lc++
#include <stdlib.h>
#include "shim.h"
*/
import "C"

import (
	"errors"
	"image"
	"sync"
	"unsafe"
)

// Backend selects where a Surface rasterizes.
type Backend int

const (
	CPU   Backend = 0
	Metal Backend = 1
)

type Color [4]float32 // unpremultiplied sRGB, 0..1

type Rect [4]float32 // x, y, w, h

// Radii are (rx, ry) for the top-left, top-right, bottom-right and bottom-left corners.
type Radii [8]float32

func Uniform(r float32) Radii { return Radii{r, r, r, r, r, r, r, r} }

type Surface struct {
	backend Backend
	p       *C.nui_surface
	w, h    int
}

func NewSurface(w, h int, backend Backend) (*Surface, error) {
	p := C.nui_surface_new(C.int(w), C.int(h), C.int(backend))
	if p == nil {
		return nil, errors.New("gfx: cannot make surface")
	}
	return &Surface{p: p, w: w, h: h, backend: backend}, nil
}

func (s *Surface) Backend() Backend { return s.backend }

func (s *Surface) Close() { C.nui_surface_free(s.p) }

// SetFloatColors makes translucent fills reach the GPU as float uniforms rather than 8-bit
// vertex colours, as Graphite does. Off by default: in Ganesh it also turns off the analytic
// blur and oval ops.
func SetFloatColors(on bool) { C.nui_set_float_colors(b2i(on)) }

func (s *Surface) Image() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, s.w, s.h))
	if C.nui_surface_read(s.p, unsafe.Pointer(&img.Pix[0]), 0, C.int(s.h), 0) == 0 {
		panic("Skia surface readback failed")
	}
	return img
}

// ReadBGRA copies consecutive full-width rows directly into a terminal frame.
func (s *Surface) ReadBGRA(dst []byte, first int) {
	stride := s.w * 4
	rows := len(dst) / stride
	if rows == 0 || rows*stride != len(dst) || first < 0 || first > s.h-rows {
		panic("invalid Skia readback bounds")
	}
	if C.nui_surface_read(s.p, unsafe.Pointer(&dst[0]), C.int(first), C.int(rows), 1) == 0 {
		panic("Skia surface readback failed")
	}
}

func cf(c *Color) *C.float {
	if c == nil {
		return nil
	}
	return (*C.float)(unsafe.Pointer(&c[0]))
}

func cr(r *Rect) *C.float { return (*C.float)(unsafe.Pointer(&r[0])) }

func crr(r *Radii) *C.float { return (*C.float)(unsafe.Pointer(&r[0])) }

func b2i(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

func (s *Surface) Clear(c Color) { C.nui_clear(s.p, cf(&c)) }

func (s *Surface) Save() { C.nui_save(s.p) }

func (s *Surface) Restore() { C.nui_restore(s.p) }

func (s *Surface) SaveLayerAlpha(alpha float32) { C.nui_save_layer_alpha(s.p, C.float(alpha)) }

func (s *Surface) Concat(m [6]float32) { C.nui_concat(s.p, (*C.float)(unsafe.Pointer(&m[0]))) }

func (s *Surface) ClipRect(r Rect, aa bool) { C.nui_clip_rect(s.p, cr(&r), b2i(aa)) }

func (s *Surface) ClipRRect(r Rect, radii Radii, aa, difference bool) {
	C.nui_clip_rrect(s.p, cr(&r), crr(&radii), b2i(aa), b2i(difference))
}

func (s *Surface) StepGradient(r Rect, a, b Color, cut float32) {
	C.nui_step_gradient(s.p, cr(&r), cf(&a), cf(&b), C.float(cut))
}
func (s *Surface) FillRRect(r Rect, radii Radii, c Color, aa bool) {
	C.nui_fill_rrect(s.p, cr(&r), crr(&radii), cf(&c), b2i(aa))
}

func (s *Surface) FillDRRect(outer Rect, oradii Radii, inner Rect, iradii Radii, c Color, aa bool) {
	C.nui_fill_drrect(s.p, cr(&outer), crr(&oradii), cr(&inner), crr(&iradii), cf(&c), b2i(aa))
}

func (s *Surface) BlurRRect(r Rect, radii Radii, c Color, sigma float32) {
	C.nui_blur_rrect(s.p, cr(&r), crr(&radii), cf(&c), C.float(sigma))
}

// Stroke describes an SVG stroke. Width 0 means none.
type Stroke struct {
	Color      Color
	Width      float32
	Cap, Join  int // cap: 0 butt 1 round 2 square; join: 0 miter 1 round 2 bevel
	Miter      float32
	Dash       []float32
	DashOffset float32
}

func dashPtr(d []float32) *C.float {
	if len(d) == 0 {
		return nil
	}
	return (*C.float)(unsafe.Pointer(&d[0]))
}

func (s *Surface) ClipPath(d string) {
	cd := C.CString(d)
	defer C.free(unsafe.Pointer(cd))
	C.nui_clip_path(s.p, cd)
}

func (s *Surface) Path(d string, fill *Color, st *Stroke) {
	cd := C.CString(d)
	defer C.free(unsafe.Pointer(cd))
	var sc *Color
	var w, miter, off float32
	var capv, join int
	var dash []float32
	if st != nil {
		sc, w, capv, join, miter, dash, off = &st.Color, st.Width, st.Cap, st.Join, st.Miter, st.Dash, st.DashOffset
	}
	if miter == 0 {
		miter = 4
	}
	C.nui_path(s.p, cd, cf(fill), cf(sc), C.float(w), C.int(capv), C.int(join), C.float(miter), dashPtr(dash), C.int(len(dash)), C.float(off), 1)
}

// CircleLength measures the local path as Blink does for SVG pathLength.
func CircleLength(cx, cy, radius float64) float64 {
	return float64(C.nui_circle_length(C.float(cx), C.float(cy), C.float(radius)))
}

func (s *Surface) Oval(cx, cy, rx, ry float32, fill *Color, st *Stroke) {
	var sc *Color
	var w float32
	var capv int
	var dash []float32
	if st != nil {
		sc, w, capv, dash = &st.Color, st.Width, st.Cap, st.Dash
	}
	C.nui_oval(s.p, C.float(cx), C.float(cy), C.float(rx), C.float(ry), cf(fill), cf(sc), C.float(w), C.int(capv), dashPtr(dash), C.int(len(dash)), 1)
}

func (s *Surface) SVG(doc string, r Rect) bool {
	cd := C.CString(doc)
	defer C.free(unsafe.Pointer(cd))
	return C.nui_svg(s.p, cd, C.size_t(len(doc)), cr(&r)) != 0
}

// Font is a loaded typeface.
type Font int

func LoadFont(data []byte) (Font, error) {
	id := C.nui_font_load(unsafe.Pointer(&data[0]), C.size_t(len(data)))
	if id < 0 {
		return 0, errors.New("gfx: cannot load font")
	}
	return Font(id), nil
}

func (f Font) Axes() string {
	buf := make([]byte, 512)
	C.nui_font_axes(C.int(f), (*C.char)(unsafe.Pointer(&buf[0])), C.int(len(buf)))
	return C.GoString((*C.char)(unsafe.Pointer(&buf[0])))
}

type Metrics struct{ Ascent, Descent, LineGap, XHeight, CapHeight float32 }

func (f Font) Metrics(size, wght float32) Metrics {
	var m C.nui_metrics
	C.nui_font_metrics(C.int(f), C.float(size), C.float(wght), &m)
	return Metrics{float32(m.ascent), float32(m.descent), float32(m.line_gap), float32(m.x_height), float32(m.cap_height)}
}

func cstr(s string) (*C.char, func()) {
	if s == "" {
		return nil, func() {}
	}
	c := C.CString(s)
	return c, func() { C.free(unsafe.Pointer(c)) }
}

// Segments returns UTF-8 slices ending at ICU soft line or grapheme boundaries.
func Segments(text string, graphemes bool) []string {
	if text == "" {
		return nil
	}
	ct, free := cstr(text)
	defer free()
	bounds := make([]C.int, len(text)+1)
	n := int(C.nui_breaks(ct, C.int(len(text)), b2i(graphemes), &bounds[0]))
	out := make([]string, 0, n)
	start := 0
	for _, v := range bounds[:n] {
		out = append(out, text[start:int(v)])
		start = int(v)
	}
	if start < len(text) {
		out = append(out, text[start:])
	}
	return out
}

type widthKey struct {
	font           Font
	size, weight   float32
	text, features string
}

var widths = map[widthKey]float32{}
var widthMu sync.Mutex

func (f Font) Width(size, wght float32, text, features string) float32 {
	if text == "" {
		return 0
	}
	key := widthKey{f, size, wght, text, features}
	widthMu.Lock()
	w, ok := widths[key]
	widthMu.Unlock()
	if ok {
		return w
	}
	ct, freeT := cstr(text)
	defer freeT()
	cfeat, freeF := cstr(features)
	defer freeF()
	w = float32(C.nui_text_width(C.int(f), C.float(size), C.float(wght), ct, C.size_t(len(text)), cfeat))
	if len(text) <= 1024 {
		widthMu.Lock()
		if len(widths) >= 4096 {
			clear(widths)
		}
		widths[key] = w
		widthMu.Unlock()
	}
	return w
}

// TextStyle is how glyphs are rasterized.
type TextStyle struct {
	LetterSpacing float32
	Edging        int // 0 alias, 1 antialias, 2 LCD
	Subpixel      bool
	Hinting       int // SkFontHinting: 0 none, 1 slight, 2 normal, 3 full
}

func (s *Surface) Text(f Font, size, wght float32, text, features string, x, baseline float32, c Color, ts TextStyle) {
	ct, freeT := cstr(text)
	defer freeT()
	cfeat, freeF := cstr(features)
	defer freeF()
	C.nui_text(s.p, C.int(f), C.float(size), C.float(wght), ct, C.size_t(len(text)), cfeat, C.float(x), C.float(baseline), cf(&c), C.int(ts.Edging), b2i(ts.Subpixel), C.int(ts.Hinting), C.float(ts.LetterSpacing))
}

// SetImage replaces the surface's pixels.
func (s *Surface) SetImage(img *image.NRGBA) { C.nui_surface_write(s.p, unsafe.Pointer(&img.Pix[0])) }

// BlendText draws text into opaque pixels as Chromium's macOS raster does: each glyph's
// grayscale coverage blended on its own, in 8-bit sRGB, rounding once per glyph.
func BlendText(img *image.NRGBA, f Font, size, wght float32, text, features string, x, baseline float32, c Color, letterSpacing float32, clip image.Rectangle) {
	ct, freeT := cstr(text)
	defer freeT()
	cfeat, freeF := cstr(features)
	defer freeF()
	b := img.Bounds()
	C.nui_text_blend((*C.uchar)(&img.Pix[0]), C.int(b.Dx()), C.int(b.Dy()), C.int(f), C.float(size), C.float(wght),
		ct, C.size_t(len(text)), cfeat, C.float(x), C.float(baseline), cf(&c), C.float(letterSpacing), C.int(clip.Min.X), C.int(clip.Min.Y), C.int(clip.Max.X), C.int(clip.Max.Y))
}

// Bitmap scales an RGBA image into the current layer, respecting clips.
func (s *Surface) Bitmap(img *image.NRGBA, r Rect) {
	if !img.Rect.Empty() {
		C.nui_bitmap(s.p, unsafe.Pointer(&img.Pix[0]), C.int(img.Rect.Dx()), C.int(img.Rect.Dy()), C.int(img.Stride), cr(&r))
	}
}

// BGRA draws a premultiplied frame through the current transform and clip.
func (s *Surface) BGRA(pix []byte, w, h int, dst Rect) {
	if w <= 0 || h <= 0 || len(pix)/4/w < h {
		return
	}
	C.nui_bgra(s.p, unsafe.Pointer(&pix[0]), C.int(w), C.int(h), cr(&dst))
}

// DrawTile composites an independently rasterized strip at document y,
// excluding overlapping texels at the strip boundaries.
func (s *Surface) DrawTile(tile *Surface, y, inset int) {
	C.nui_draw_tile(s.p, tile.p, C.int(y), C.int(inset))
}
