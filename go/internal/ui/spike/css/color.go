// Package css holds the CSS values the spike computes as Blink does: colours (sRGB, OKLab,
// color-mix) and lengths in LayoutUnits.
package css

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Color is a resolved CSS colour: sRGB components 0..1 (possibly out of gamut after a mix) and
// alpha, unpremultiplied, kept as float64 until paint.
type Color struct{ R, G, B, A float64 }

func RGB(r, g, b uint8) Color { return Color{float64(r) / 255, float64(g) / 255, float64(b) / 255, 1} }

func Hex(s string) Color {
	s = strings.TrimPrefix(s, "#")
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil || len(s) != 6 {
		panic(fmt.Sprintf("css: bad colour %q", s))
	}
	return RGB(uint8(v>>16), uint8(v>>8), uint8(v))
}

var (
	Black       = Color{0, 0, 0, 1}
	White       = Color{1, 1, 1, 1}
	Transparent = Color{0, 0, 0, 0}
)

func (c Color) WithAlpha(a float64) Color { c.A = a; return c }

func toLinear(c float64) float64 {
	a := math.Abs(c)
	if a <= 0.04045 {
		return c / 12.92
	}
	return math.Copysign(math.Pow((a+0.055)/1.055, 2.4), c)
}

func fromLinear(c float64) float64 {
	a := math.Abs(c)
	if a <= 0.0031308 {
		return c * 12.92
	}
	return math.Copysign(1.055*math.Pow(a, 1/2.4)-0.055, c)
}

// OKLab is a colour in Björn Ottosson's OKLab space.
type OKLab struct{ L, A, B, Alpha float64 }

// Compose Chromium ui/gfx/color_conversions.cc's XYZ D65 to LMS matrix
// with inverse(skcms_AdaptToXYZD50(.3127, .3290)) and SkNamedGamut::kSRGB.
// The ICC fixed-point gamut changes edge blends even for identical solid bytes.
// Color uses the inverse of this product.
func (c Color) OKLab() OKLab {
	r, g, b := toLinear(c.R), toLinear(c.G), toLinear(c.B)
	l := math.Cbrt(0.4122550786*r + 0.5363613963*g + 0.0514320284*b)
	m := math.Cbrt(0.2119122446*r + 0.6806758642*g + 0.1073749810*b)
	s := math.Cbrt(0.0882978886*r + 0.2817014456*g + 0.6298922300*b)
	return OKLab{
		0.2104542553*l + 0.7936177850*m - 0.0040720468*s,
		1.9779984951*l - 2.4285922050*m + 0.4505937099*s,
		0.0259040371*l + 0.7827717662*m - 0.8086757660*s,
		c.A,
	}
}

func (o OKLab) Color() Color {
	l := o.L + 0.3963377774*o.A + 0.2158037573*o.B
	m := o.L - 0.1055613458*o.A - 0.0638541728*o.B
	s := o.L - 0.0894841775*o.A - 1.2914855480*o.B
	l, m, s = l*l*l, m*m*m, s*s*s
	return Color{
		fromLinear(+4.0765490532*l - 3.3078615665*m + 0.2310179174*s),
		fromLinear(-1.2684810162*l + 2.6099312305*m - 0.3413294554*s),
		fromLinear(-0.0041558417*l - 0.7035238743*m + 1.7078391314*s),
		o.Alpha,
	}
}

// OKLCH builds a colour from oklch(l c h).
func OKLCH(l, c, h, alpha float64) Color {
	rad := h * math.Pi / 180
	return OKLab{l, c * math.Cos(rad), c * math.Sin(rad), alpha}.Color()
}

// Mix is color-mix(in oklab, a p, b): premultiplied interpolation, as CSS Color 5 specifies.
// A transparent operand (the CSS keyword) has no hue, so only its alpha takes part.
func Mix(a Color, p float64, b Color) Color {
	x, y := a.OKLab(), b.OKLab()
	q := 1 - p
	alpha := x.Alpha*p + y.Alpha*q
	if alpha == 0 {
		return Transparent
	}
	mix := func(u, v float64) float64 { return (u*x.Alpha*p + v*y.Alpha*q) / alpha }
	if a.A == 0 {
		return b.WithAlpha(alpha)
	}
	if b.A == 0 {
		return a.WithAlpha(alpha)
	}
	return OKLab{mix(x.L, y.L), mix(x.A, y.A), mix(x.B, y.B), alpha}.Color()
}

// Float32 is the colour as Skia takes it.
func (c Color) Float32() [4]float32 {
	clamp := func(v float64) float32 { return float32(math.Max(0, math.Min(1, v))) }
	return [4]float32{clamp(c.R), clamp(c.G), clamp(c.B), clamp(c.A)}
}

func (c Color) String() string {
	o := c.OKLab()
	return fmt.Sprintf("oklab(%.6g %.6g %.6g / %.3g) rgb(%.2f %.2f %.2f)", o.L, o.A, o.B, c.A, c.R*255, c.G*255, c.B*255)
}
