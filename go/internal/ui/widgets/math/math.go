//go:build darwin && skia

// Package math supplies the Markdown renderer's Math callback.
package math

import (
	"math"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/katex"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

var fonts = sync.Map{}

func font(name string) gfx.Font {
	if f, ok := fonts.Load(name); ok {
		return f.(gfx.Font)
	}
	data, err := katex.Fonts.ReadFile("fonts/KaTeX_" + name + ".woff2")
	if err != nil {
		panic(err)
	}
	f, err := gfx.LoadFont(data)
	if err != nil {
		panic(err)
	}
	fonts.Store(name, f)
	return f
}

func advance(face, text string, size float64) float64 {
	return float64(font(face).Width(float32(size), 400, text, ""))
}

type formula struct {
	tex     string
	display bool
	size    float64
	box     katex.Box
}

func Render(tex string, display bool) *ui.Node {
	f := &formula{tex: tex, display: display}
	n := ui.El("span", "katex")
	n.Inline = map[string]string{"display": "inline-block", "font-size": "1.21em"}
	n.Attr = map[string]string{"aria-label": tex}
	n.Content = f
	n.Replaced = true
	if !display {
		return n
	}
	wrapper := ui.El("span", "katex-display", n)
	wrapper.Inline = map[string]string{"display": "block", "text-align": "center", "margin": "1em 0"}
	return wrapper
}

func (f *formula) Measure(st *layout.Style) (float64, float64, float64) {
	z := layout.Zoom
	size := st.FontSize * z
	if f.size != size {
		f.size = size
		b, err := katex.Layout(f.tex, f.display, size, advance)
		if err != nil {
			b = katex.Box{Width: advance("Main-Regular", f.tex, size), Height: .9 * size, Depth: .3 * size, Marks: []katex.Mark{{Text: f.tex, Font: "Main-Regular", Size: size}}}
		}
		f.box = b
	}
	w, h, d := dimensions(f.box, size)
	return w / z, (h + d) / z, h / z
}

func dimensions(b katex.Box, size float64) (w, h, d float64) {
	m := font("Main-Regular").Metrics(float32(size), 400)
	a, desc := math.Round(float64(m.Ascent)), math.Round(float64(m.Descent))
	line := layout.LU(layout.LURound(size) * 1.2)
	h = a + math.Floor((line-a-desc)/2)
	d = max(line-h, layout.LU((math.Round(b.Depth/size*1e4)/1e4)*size+1e-8))
	h = max(h, layout.LU(math.Round((b.Height+b.Depth)/size*1e4)*size/1e4)-layout.LU((math.Round(b.Depth/size*1e4)/1e4)*size+1e-8))
	// Each normal inline creates its own strut. A Math-Italic face
	// contributes more descent than the surrounding Main-Regular face.
	for _, mark := range b.Marks {
		if mark.Font == "" || mark.Nested || math.Abs(size-mark.Size) > .011 {
			continue
		}
		fm := font(mark.Font).Metrics(float32(size), 400)
		asc, desc := math.Round(float64(fm.Ascent)), math.Round(float64(fm.Descent))
		above := asc + math.Floor((line-asc-desc)/2)
		h = max(h, above)
		d = max(d, line-above)
	}
	return b.Width, h, d
}

func (f *formula) Paint(c paint.Canvas, n *ui.Node) {
	_, h, _ := dimensions(f.box, f.size)
	draw(c, f.box, n.X, n.Y+h, gfx.Color(n.S.Color.Float32()))
}

func draw(c paint.Canvas, b katex.Box, x, y float64, color gfx.Color) {
	for _, m := range b.Marks {
		if m.Path != "" {
			c.Save()
			c.ClipRRect(gfx.Rect{float32(x + m.X), float32(y + m.Y), float32(m.Width), float32(m.Height)}, gfx.Radii{}, false, false)
			scale := float32(layout.LU(m.Height) / m.ViewHeight)
			if m.ViewHeight == 714 {
				scale = min(scale, float32(layout.LU(m.Width)/471))
			}
			c.Concat([6]float32{scale, 0, 0, scale, float32(math.Round(x + m.X)), float32(math.Round(y + layout.LU(m.Y)))})
			c.Path(m.Path, &color, nil)
			c.Restore()
			continue
		}
		if m.Font == "" {
			c.FillRRect(gfx.Rect{float32(math.Round(x + m.X)), float32(math.Round(y+m.Y+m.Height) - max(1, math.Floor(m.Height))), float32(math.Round(x+m.X+m.Width) - math.Round(x+m.X)), float32(max(1, math.Floor(m.Height)))}, gfx.Radii{}, color, false)
			continue
		}
		c.Text(font(m.Font), float32(m.Size), 400, m.Text, "", float32(x+m.X), float32(math.Round(y+m.Y)), color, gfx.TextStyle{Edging: 1, Subpixel: true})
	}
}
