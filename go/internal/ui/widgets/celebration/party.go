//go:build darwin && skia

package celebration

import (
	"fmt"
	"math"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

type confetti []bit

func (bits confetti) Paint(s paint.Canvas, node *ui.Node) {
	s.SaveLayerAlpha(1)
	defer s.Restore()
	var palette []gfx.Color
	for _, name := range []string{"--accent", "--blue", "--green", "--yellow", "--red"} {
		if v := node.Vars[name]; v != "" {
			palette = append(palette, gfx.Color(style.Color(v).Float32()))
		}
	}
	palette = append(palette, gfx.Color(style.Color("#8250df").Float32()))
	z := float32(layout.Zoom)
	s.Concat([6]float32{z, 0, 0, z, float32(node.X), float32(node.Y)})
	for _, b := range bits {
		sin, cos := math.Sincos(b.spin)
		flip := math.Cos(b.flip)
		s.Save()
		s.Concat([6]float32{float32(cos), float32(sin), float32(-sin * flip), float32(cos * flip), float32(b.x), float32(b.y)})
		color := palette[b.color%len(palette)]
		if b.round {
			r := float32(b.h * .7)
			s.Oval(0, 0, r, r, &color, nil)
		} else {
			w, h := float32(b.w), float32(b.h)
			s.FillRRect(gfx.Rect{-w / 2, -h / 2, w, h}, gfx.Radii{}, color, true)
		}
		s.Restore()
	}
}

// Frame advances confetti by the actual timer delta. Reuse one Party per
// celebration. Once done, the page should call State.EndCelebration.
func (p *Party) Frame(seconds float64) (node *ui.Node, done bool) {
	if p.advance(seconds) {
		return nil, true
	}
	a := p.at(min(seconds, 4.4))
	var d drawing
	cone := group(nil, d.rect("hat", -5, -11, 10, 12, 0), d.rect("hat-stripe", -5, -3.4, 10, 1.6, 0), d.rect("hat-stripe", -5, -7, 10, 1.4, 0))
	cone.ClipPath = "M-4 0H4L0 -10.5Z"
	hat := group(translate(45, 4.3), group(rotate(-14+a.wobble, 0, 0), cone, d.oval("hat-stripe", 0, 0, 4.4, .9), d.oval("hat-pompom", 0, -10.6, 1.5, 1.5)))
	svg := d.svg("party-dino", [4]float64{0, -12, 64, 52}, d.rex(a, hat))
	const unit = 170. / 64
	top := p.Stage.Ground - 49.3*unit + 3
	svg.Inline = map[string]string{"transform": "translate(" + fixed(a.x) + "px, " + fixed(top) + "px)", "opacity": fixed(a.opacity)}
	// The CSS translation applies after the SVG viewport has been
	// snapped. Retain the fractional remainder in viewBox coordinates.
	svg.BeforeScroll = func(node *ui.Node) {
		content := node.Content.(*paint.SVG)
		scale := math.Min(node.W/content.ViewBox[2], node.H/content.ViewBox[3])
		if scale <= 0 {
			return
		}
		remainder := func(px float64) float64 {
			return (px*layout.Zoom - math.Round(layout.D(px))) / scale
		}
		content.Root.Transform = paint.Mat(1, 0, 0, 1, remainder(node.S.TranslateX.V), remainder(node.S.TranslateY.V))
	}
	canvas := ui.El("canvas", "")
	canvas.Inline = map[string]string{"width": fmt.Sprintf("%gpx", p.Stage.Width), "height": fmt.Sprintf("%gpx", p.Stage.Height)}
	canvas.Content = confetti(p.bits)
	node = ui.El("div", "celebration", canvas, svg)
	// The fixed overlay is composited as a unit above the chat.
	node.Content = paint.Layer(func(*ui.Node) bool { return true })
	node.Attr = map[string]string{"aria-hidden": "true"}
	if a.bubble > 0 {
		text := "Merged!"
		if p.PR != nil {
			text = fmt.Sprintf("PR #%d merged!", *p.PR)
		}
		bubble := ui.El("div", "party-bubble", ui.Text(text), ui.Text(" 🎉"))
		bubble.Inline = map[string]string{"left": fmt.Sprintf("%gpx", min(a.x+150, p.Stage.Width-190)), "top": fmt.Sprintf("%gpx", top+(12-a.lift)*unit-40), "opacity": fixed(a.bubble), "transform": "scale(" + fixed(.6+.4*a.bubble) + ")"}
		node.Add(bubble)
	}
	return node, false
}
