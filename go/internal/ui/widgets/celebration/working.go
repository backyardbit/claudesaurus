//go:build darwin && skia

package celebration

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"math"
	"strings"
)

const egg = "M32 5.5C40 5.5 45.5 17 45.5 25.5C45.5 32.5 39.5 37 32 37C24.5 37 18.5 32.5 18.5 25.5C18.5 17 24 5.5 32 5.5Z"

func (d *drawing) shell(top bool) *shape {
	g := group(nil, d.path("shell", egg))
	g.ClipPath = "M0 21L21 21 24 18.3 27 21.6 30 18.3 33 21.6 36 18.3 39 21.6 42 18.3 47 21H64V40H0Z"
	if top {
		g.ClipPath = "M0 0H64V21H47L42 18.3 39 21.6 36 18.3 33 21.6 30 18.3 27 21.6 24 18.3 21 21H0Z"
	}
	for _, p := range [][3]float64{{27, 12, 1.6}, {37.5, 13.5, 1.2}, {24, 28, 1.8}, {39, 30, 1.4}, {33, 25, 1}} {
		g.Kids = append(g.Kids, fade(d.oval("spot", p[0], p[1], p[2], p[2]), .32))
	}
	return g
}
func (d *drawing) egg(u float64) *shape {
	e := u
	var pop matrix
	if u >= 9.75 {
		e = 0
		pop = scale(overshoot(span(u, 9.75, 10.05)), 32, 37)
	}
	es := func(a, b float64) float64 { return span(e, a, b) }
	lid := ease(es(1.45, 1.7))
	look := ease(es(2, 2.2)) - 2*ease(es(2.5, 2.7)) + ease(es(2.95, 3.1))
	fall := es(3.35, 3.7)
	angle := 0.
	if e < 1.4 {
		angle = 7 * math.Sin(e*tau*2.2) * es(0, 1.2)
	}
	var baby, top *shape
	if e < 3.35 {
		top = group(translate(-1.5*lid, -8.5*lid), group(rotate(-20*lid, 32, 14), d.shell(true)))
		white, pupil := 1.9, 1.05
		if e > 2.3 && e < 2.42 {
			white, pupil = .25, .1
		}
		baby = group(nil, group(translate(0, 11*(1-overshoot(es(1.55, 1.95)))), group(rotate(-7*look, 32, 24),
			d.rect("skin", 28.3, 19, 7.4, 12, 3.5), d.oval("skin", 32, 17, 6, 5.3), d.oval("skin", 37.2, 18.6, 4.3, 2.9),
			d.path("mouth", "M34.2 20.4Q37.5 21.4 40.6 19.7"), d.oval("white", 33.5, 15.6, 1.9, white),
			d.oval("ink", n(33.8+.6*look), 15.7, 1.05, pupil), d.oval("ink", 40.2, 17.4, .4, .4))))
		baby.ClipPath = egg + "M0 0H64V21H0Z"
	}
	length := math.Hypot(3.5, 2.7) + 6*math.Hypot(3, 3.3) + math.Hypot(2.6, 2.3)
	crack := d.path("", "M20.5 21L24 18.3L27 21.6L30 18.3L33 21.6L36 18.3L39 21.6L42 18.3L44.6 20.6")
	crack.Dash = []float64{length, length}
	crack.DashOffset = length * n(1-ease(es(1.15, 1.45)))
	bottom := fade(group(translate(0, 4*fall), group(rotate(6*fall, 32, 37), d.shell(false), crack)), 1-fall)
	return group(scale(.8, 32, 37), group(pop, d.shadow(), group(rotate(angle, 32, 37), top, baby, bottom)))
}

func Dinosaur(seconds float64) *ui.Node {
	var d drawing
	u := math.Mod(seconds, 11)
	s := func(a, b float64) float64 { return span(u, a, b) }
	root := group(nil)
	if u < 3.7 || u >= 9.75 {
		root.Kids = append(root.Kids, d.egg(u))
	}
	if h := s(3.3, 3.9); h > 0 && h < 1 {
		for _, p := range [][2]float64{{25, 34}, {32, 31.5}, {39, 34}} {
			root.Kids = append(root.Kids, group(nil, d.puff(p[0]+(p[0]-32)*.3*h, p[1]-2*h, 1.2+3.5*h, .6*(1-h))))
		}
	}
	if u >= 3.35 {
		size := .3 + .15*overshoot(s(3.35, 3.65)) + .2*overshoot(s(5.2, 5.5)) + .2*overshoot(s(6.6, 6.9)) + .15*overshoot(s(8, 8.3))
		x := 8*ease(s(9.2, 9.7)) + 46*math.Pow(s(10.25, 10.95), 2)
		pace := ease(s(3.5, 3.8))
		if u >= 10.15 {
			pace = 1.3 * ease(s(10.15, 10.3))
		} else if u >= 9.6 {
			pace = 1 - ease(s(9.6, 9.8))
		}
		off := ease(s(6.6, 7.2))
		hat := fade(group(translate(-6*off, -10*off+14*off*off), group(rotate(-60*off, 47, 4),
			group(translate(46.5, 5.2), group(rotate(-12, 0, 0), group(scale(.75, 0, 0), group(translate(-32, -20.5), d.shell(true))))))), 1-off)
		a := pose{stride: u * tau * 1.5, pace: pace, crouch: math.Sin(math.Pi * s(9.6, 10.1)), young: max(0, min(1, 1-(size-.45)/.55)), blink: math.Mod(u, 2.9) < .14}
		root.Kids = append(root.Kids, group(translate(x, 0), group(scale(size, 32, 37), d.rex(a, hat))))
	}
	return d.svg("working-dino", [4]float64{0, 0, 64, 40}, root)
}

func Working(v state.ChatView, elapsedMS int64, still bool) *ui.Node {
	if v.Working == "" {
		return nil
	}
	const frame = 1000. / 12
	seconds := math.Floor(float64(max(0, elapsedMS))/frame) * frame / 1000
	if still {
		seconds = 9
	}
	return ui.El("div", "working", Dinosaur(seconds), ui.El("anon", "", ui.Text(strings.TrimSuffix(v.Working, "…")), ui.Text("… ")), ui.El("span", "dim", ui.Text(strings.TrimSuffix(v.Elapsed, " · esc to stop")), ui.Text(" · esc to stop")))
}
