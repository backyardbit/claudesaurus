// Package katex builds TeX boxes in device pixels. The metrics and symbols
// are KaTeX 0.16.47's fontMetricsData and math-mode defineSymbol entries.
// See LICENSE. Layout follows KaTeX's HTML builders and TeXbook Appendix G.
package katex

import (
	_ "embed"
	"encoding/json"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed metrics.json
var metricsData []byte

//go:embed symbols.json
var symbolData []byte

//go:embed paths.json
var pathData []byte
var paths map[int]string

var metrics map[string]map[int][5]float64
var symbols map[string][3]string

func init() {
	if err := json.Unmarshal(pathData, &paths); err != nil {
		panic(err)
	}
	if err := json.Unmarshal(metricsData, &metrics); err != nil {
		panic(err)
	}
	if err := json.Unmarshal(symbolData, &symbols); err != nil {
		panic(err)
	}
}

type Mark struct {
	ViewHeight       float64
	Font, Text, Path string
	Nested           bool    // inside a KaTeX vertical list
	X, Y, Size       float64 // baseline position relative to the formula's baseline
	Width, Height    float64 // for rules
}

type Box struct {
	Width, Height, Depth float64
	Marks                []Mark
	class                string
	italic, skew         float64
	limits               bool
}

// Advance supplies the shaped width of a run in the indicated KaTeX font.
type Advance func(font, text string, size float64) float64
type style struct {
	root    float64
	level   int // display, text, script, scriptscript
	cramped bool
	font    string
	advance Advance
}

func (s style) em() float64 { return s.root * [4]float64{1, 1, .7, .5}[s.level] }

func (s style) script(cramped bool) style {
	s.level = min(3, max(2, s.level+1))
	s.cramped = s.cramped || cramped
	return s
}

func (s style) metric(a, b, c float64) float64 { return [4]float64{a, a, b, c}[s.level] * s.em() }

func (s style) rule() float64 { return s.metric(.04, .049, .049) }

func lu(v float64) float64 { return math.Trunc(v*64) / 64 }

func css(em, v float64) float64 { return lu(math.Round(v*1e4) / 1e4 * em) }

func (b *Box) place(a Box, x, y float64) {
	for _, m := range a.Marks {
		m.X += x
		m.Y += y
		b.Marks = append(b.Marks, m)
	}
	b.Width = max(b.Width, x+a.Width)
	b.Height = max(b.Height, a.Height-y)
	b.Depth = max(b.Depth, a.Depth+y)
}

func (b Box) nested() Box {
	for i := range b.Marks {
		b.Marks[i].Nested = true
	}
	return b
}

func (b *Box) line(x, y, w, h float64) {
	b.Marks = append(b.Marks, Mark{X: x, Y: y, Width: w, Height: h})
	b.Height = max(b.Height, -y)
	b.Depth = max(b.Depth, y+h)
	b.Width = max(b.Width, x+w)
}

func (s style) glyph(font, t, class string) Box {
	em := s.em()
	size := math.Floor(em*100+1e-6) / 100
	b := Box{class: class}
	for _, r := range t {
		m := metrics[font][int(r)]
		b.Height = max(b.Height, m[1]*em)
		b.Depth = max(b.Depth, m[0]*em)
		b.italic = css(em, m[2])
		b.skew = m[3] * em
		b.Width += m[4] * em
	}
	if s.advance != nil {
		b.Width = s.advance(font, t, size)
	}
	b.Width = math.Ceil(b.Width*64)/64 + b.italic
	b.Marks = []Mark{{Font: font, Text: t, Size: size}}
	return b
}

func (s style) symbol(token string) Box {
	v, ok := symbols[token]
	if !ok {
		v = [3]string{"main", "ord", token}
		r, _ := utf8.DecodeRuneInString(token)
		if unicode.IsLetter(r) {
			v[1] = "mathord"
		}
	}
	class, t := v[1], v[2]
	font := "Main-Regular"
	if v[0] == "ams" {
		font = "AMS-Regular"
	} else if class == "mathord" {
		font = "Math-Italic"
	}
	if class == "mathord" || class == "textord" {
		class = "ord"
	}
	if class == "op" {
		font = "Size1-Regular"
		if s.level == 0 {
			font = "Size2-Regular"
		}
		b := s.glyph(font, t, class)
		b.limits = !strings.Contains("∫∬∭∮", t)
		shift := (b.Height-b.Depth)/2 - .25*s.em()
		b.Marks[0].Y = lu(shift)
		return b
	}
	if s.font != "" && class == "ord" {
		r, _ := utf8.DecodeRuneInString(t)
		if _, ok := metrics[s.font][int(r)]; ok {
			font = s.font
		}
	}
	return s.glyph(font, t, class)
}

// Rows and columns follow KaTeX spacingData, in mu (1/18 em).
var classes = map[string]int{"ord": 0, "op": 1, "bin": 2, "rel": 3, "open": 4, "close": 5, "punct": 6, "inner": 7}
var glue = [8]string{"03450003", "33050003", "44004004", "55005005", "00000000", "03450003", "33033333", "33453033"}

func (s style) row(parts []Box) Box {
	// KaTeX joins adjacent symbols with matching classes and skew when the left glyph
	// has no italic correction. Shape each resulting run only once.
	runs := parts[:0]
	for i := 0; i < len(parts); {
		a := parts[i]
		j := i + 1
		if a.class == "ord" && len(a.Marks) == 1 && a.Marks[0].Font != "" && !a.Marks[0].Nested && a.italic == 0 {
			var run strings.Builder
			run.WriteString(a.Marks[0].Text)
			for ; j < len(parts); j++ {
				q := parts[j]
				if q.class != "ord" || len(q.Marks) != 1 || parts[j-1].italic != 0 || q.skew != a.skew || q.Marks[0].Nested || q.Marks[0].Font != a.Marks[0].Font || q.Marks[0].Size != a.Marks[0].Size || q.Marks[0].X != 0 || a.Marks[0].X != 0 {
					break
				}
				run.WriteString(q.Marks[0].Text)
			}
			if j > i+1 {
				a = s.glyph(a.Marks[0].Font, run.String(), "ord")
			}
		}
		runs = append(runs, a)
		i = j
	}
	parts = runs
	prev := "open"
	last := -1
	for i := range parts {
		c := parts[i].class
		if c == "space" {
			continue
		}
		if c == "bin" && (prev == "bin" || prev == "op" || prev == "rel" || prev == "open" || prev == "punct") {
			parts[i].class = "ord"
		}
		if prev == "bin" && (c == "rel" || c == "close" || c == "punct") {
			parts[last].class = "ord"
		}
		prev, last = parts[i].class, i
	}
	if prev == "bin" {
		parts[last].class = "ord"
	}
	b := Box{class: "ord"}
	if len(parts) == 1 {
		b.skew = parts[0].skew
	}
	prev = "open"
	for _, a := range parts {
		if a.class == "space" {
			b.Width += a.Width
			continue
		}
		mu := glue[classes[prev]][classes[a.class]] - '0'
		if s.level >= 2 && !(a.class == "op" && mu == 3 && prev != "punct" || prev == "op" && a.class == "ord") {
			mu = 0
		}
		b.Width += css(s.em(), float64(mu)/18*s.metric(1, 1.171, 1.472)/s.em())
		b.place(a, b.Width, 0)
		prev = a.class
	}
	return b
}
