//go:build skia && darwin

// Package layout is the native layout engine: the subset of CSS the chat's welcome screen and
// composer use (block flow with margin collapsing, single-line flexbox, inline formatting with
// baselines, absolute positioning), computed as Blink computes it: at device scale, in
// LayoutUnits of 1/64 px, with Blink's rounding at each step.
package layout

import (
	"math"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
)

// Zoom is the device scale factor. Blink lays out in device pixels (zoom for DSF), so every CSS
// length is multiplied by it before it becomes a LayoutUnit.
var Zoom = 2.0

// LU snaps to a LayoutUnit (1/64 px), truncating toward zero as LayoutUnit(float) does.
func LU(v float64) float64 { return math.Trunc(v*64) / 64 }

// LUCeil snaps up, as LayoutUnit::FromFloatCeil does (text widths).
func LUCeil(v float64) float64 { return math.Ceil(v*64-1e-6) / 64 }

// LURound snaps to the nearest LayoutUnit.
func LURound(v float64) float64 { return math.Round(v*64) / 64 }

// D converts a CSS length to device pixels in LayoutUnits.
func D(cssPx float64) float64 { return LU(cssPx * Zoom) }

type Unit int

const (
	Auto Unit = iota
	Px
	Pct
)

// Len is a CSS length or percentage, or auto. V is in CSS px for Px.
type Len struct {
	U         Unit
	V, Offset float64
}

func P(v float64) Len { return Len{U: Px, V: v} }

func Pc(v float64) Len { return Len{U: Pct, V: v} }

func (l Len) Auto() bool { return l.U == Auto }

// resolve gives the length in device px against a percentage base (device px), or def for auto
// (and for a percentage of an indefinite base, signalled by base < 0).
func (l Len) resolve(base, def float64) float64 {
	switch l.U {
	case Px:
		return D(l.V)
	case Pct:
		if base < 0 {
			return def
		}
		return LU(base*l.V/100 + l.Offset*Zoom)
	}
	return def
}

type Display int

const (
	Block Display = iota
	Inline
	InlineBlock
	Flex
	InlineFlex
	Grid
	InlineGrid // only as a single centred cell (place-items: center)
	None
)

type Position int

const (
	Static Position = iota
	Relative
	Absolute
)

type Align int

const (
	AlignNormal Align = iota // stretch for align-items, auto for align-self
	AlignStart
	AlignCenter
	AlignEnd
	AlignBaseline
	AlignStretch
)

type Justify int

const (
	JustifyStart Justify = iota
	JustifyCenter
	JustifyEnd
	JustifySpaceBetween
)

type TextAlign int

const (
	TextStart TextAlign = iota
	TextCenter
	TextRight
)

// Face is a font family: the typeface the spike loads for it.
type Face struct {
	Name string
	Font gfx.Font
}

// Shadow is one box-shadow, in CSS px.
type Shadow struct {
	Inset              bool
	X, Y, Blur, Spread float64
	Color              css.Color
}

// Gradient is the chat progress indicator's two coincident color stops.
type Gradient struct {
	Start, End css.Color
	Fraction   float64
}

// Style is a computed style. Lengths are CSS px; layout converts them.
type Style struct {
	Fixed, Dashed                                 bool
	Gradient                                      *Gradient
	Decoration                                    string
	Display                                       Display
	Cursor, UserSelect, PointerEvents, Visibility string
	ScrollX, ScrollY, Pre, Anywhere               bool
	TranslateX, TranslateY                        Len
	Placeholder, Selection, Thumb                 css.Color
	Position                                      Position
	ZIndex                                        int
	Top                                           Len
	Right                                         Len
	Bottom                                        Len
	// BottomPlus is added to Bottom, for bottom: calc(100% + x).
	BottomPlus float64
	Left       Len

	Width, Height, MinWidth, MaxWidth, MinHeight, MaxHeight Len
	Margin                                                  [4]Len // top right bottom left
	Padding                                                 [4]float64
	Border                                                  [4]float64

	BorderColor     css.Color
	LeftBorderColor *css.Color
	Background      css.Color
	Radius          float64 // CSS px; RadiusPct makes it a percentage of the box
	RadiusPct       bool
	Shadows         []Shadow
	Opacity         float64
	StrokeWidth     float64
	Stroke, Fill    *css.Color
	RoundCap        bool
	Dash            [2]float64
	Scale           float64 // Zero means no scale transform.
	Origin          [2]Len
	SkewDeg         [2]float64
	RotateDeg       float64 // transform: rotate(), about the box's centre

	Tracks, Clamp               int
	IconTrack, RowGap           float64
	Subtitle, Ellipsis          bool
	OutlineWidth, OutlineOffset float64
	OutlineColor                css.Color
	Column                      bool
	Wrap                        bool
	AlignItems                  Align
	AlignSelf                   Align
	Justify                     Justify
	Gap                         float64
	Grow                        float64
	Shrink                      float64
	Basis                       Len

	Overflow bool // overflow other than visible: no automatic minimum size, clips

	// Inherited.
	Face          *Face
	FontSize      float64
	Weight        float64
	LineHeight    float64 // multiplier of the font size
	LetterSpacing float64 // CSS px
	Color         css.Color
	TextAlign     TextAlign
	NoWrap        bool
	Balance       bool
	Features      string
}

// Inherit gives a child's starting style: inherited properties kept, the rest initial.
func (s Style) Inherit() Style {
	return Style{
		StrokeWidth:   s.StrokeWidth,
		Stroke:        s.Stroke,
		Fill:          s.Fill,
		RoundCap:      s.RoundCap,
		Display:       Block,
		Decoration:    s.Decoration,
		Cursor:        s.Cursor,
		UserSelect:    s.UserSelect,
		PointerEvents: s.PointerEvents,
		Visibility:    s.Visibility,
		Pre:           s.Pre,
		Anywhere:      s.Anywhere,
		Selection:     s.Selection,
		Margin:        [4]Len{P(0), P(0), P(0), P(0)},
		Opacity:       1,
		Shrink:        1,
		Face:          s.Face,
		FontSize:      s.FontSize,
		Weight:        s.Weight,
		LineHeight:    s.LineHeight,
		LetterSpacing: s.LetterSpacing,
		Color:         s.Color,
		TextAlign:     s.TextAlign,
		NoWrap:        s.NoWrap,
		Balance:       s.Balance,
		Features:      s.Features,
		BorderColor:   s.Color,
	}
}

func (s *Style) SetMargin(top, right, bottom, left Len) { s.Margin = [4]Len{top, right, bottom, left} }

func (s *Style) SetPadding(top, right, bottom, left float64) {
	s.Padding = [4]float64{top, right, bottom, left}
}

func (s *Style) SetBorder(w float64, c css.Color) {
	s.Border = [4]float64{w, w, w, w}
	s.BorderColor = c
	s.LeftBorderColor = nil
}

// Device-px font size and line height, as Blink computes them.
func (s *Style) fontPx() float64 { return s.FontSize * Zoom }

// linePx is a unitless line-height's used value. Blink multiplies the font size, already a
// rounded LayoutUnit, and truncates: 13.2px * 1.55 at 2x is 40.921875, not 40.90625.
func (s *Style) linePx() float64 { return LU(LURound(s.FontSize*Zoom) * s.LineHeight) }

func (s *Style) letterPx() float64 { return s.LetterSpacing * Zoom }

// FontMetrics are a font's ascent and descent at a device size, rounded to whole pixels as
// Blink's SimpleFontData does.
func (s *Style) FontMetrics() (ascent, descent float64) {
	m := s.Face.Font.Metrics(float32(s.fontPx()), float32(s.Weight))
	return math.Round(float64(m.Ascent)), math.Round(float64(m.Descent))
}

func (s *Style) TextWidth(text string) float64 {
	// Measure with the same hundredth-pixel font cache key as paint.
	size := math.Floor(s.fontPx()*100+1e-6) / 100
	w := float64(s.Face.Font.Width(float32(size), float32(s.Weight), text, s.Features))
	// SkShaper accumulates fixed-point advances. Avoid rounding up an
	// extra layout unit when the sum is within four float32 ULPs.
	ulp := float64(math.Nextafter32(float32(w), math.MaxFloat32) - float32(w))
	if snapped := LURound(w); math.Abs(w-snapped) <= min(1.0/16384, 4*ulp) {
		w = snapped
	}
	if s.LetterSpacing != 0 {
		w += s.letterPx() * float64(len([]rune(text)))
	}
	return w
}
