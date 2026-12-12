//go:build darwin && skia

package celebration

import (
	"math"
	"strconv"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

type shape = paint.Shape
type matrix = *[6]float64

func fixed(v float64) string        { return strconv.FormatFloat(v, 'f', 2, 64) }
func n(v float64) float64           { a, _ := strconv.ParseFloat(fixed(v), 64); return a }
func translate(x, y float64) matrix { return paint.Mat(1, 0, 0, 1, n(x), n(y)) }
func rotate(d, x, y float64) matrix { return paint.Rotate(n(d), x, y) }
func scale(s, x, y float64) matrix  { s = n(s); return paint.Mat(s, 0, 0, s, x*(1-s), y*(1-s)) }
func group(m matrix, kids ...*shape) *shape {
	g := &shape{Kind: "g", Transform: m}
	for _, k := range kids {
		if k != nil {
			g.Kids = append(g.Kids, k)
		}
	}
	return g
}
func fade(s *shape, a float64) *shape {
	if n(a) <= 0 {
		return nil
	}
	s.Opacity = n(a)
	return s
}

// Build matching presentation nodes for the native stylesheet. Geometry
// stays on the shape and follows the same order as Dinosaur.tsx.
type drawing struct{ classes map[*shape]string }

func (d *drawing) add(cls string, s *shape) *shape {
	if d.classes == nil {
		d.classes = map[*shape]string{}
	}
	d.classes[s] = cls
	s.UseStyle = true
	return s
}
func (d *drawing) oval(cls string, x, y, rx, ry float64) *shape {
	return d.add(cls, &shape{Kind: "ellipse", Cx: x, Cy: y, Rx: rx, Ry: ry})
}
func (d *drawing) path(cls, data string) *shape {
	return d.add(cls, &shape{Kind: "path", D: data, Join: 1})
}
func (d *drawing) rect(cls string, x, y, w, h, r float64) *shape {
	return d.add(cls, &shape{Kind: "rect", X: x, Y: y, W: w, H: h, Rx: r})
}
func (d *drawing) svg(cls string, box [4]float64, root *shape) *ui.Node {
	var tree func(*shape) *ui.Node
	tree = func(s *shape) *ui.Node {
		node := ui.El(s.Kind, d.classes[s])
		if s.DashOffset != 0 || len(s.Dash) != 0 {
			node.Cls = "crack"
			node.Inline = map[string]string{"stroke-dasharray": "none"}
		}
		for _, k := range s.Kids {
			node.Add(tree(k))
		}
		return node
	}
	svg := tree(root)
	svg.Tag, svg.Cls = "svg", "dino "+cls
	svg.Replaced, svg.Aspect = true, box[2]/box[3]
	svg.Attr = map[string]string{"aria-hidden": "true"}
	svg.Content = &paint.SVG{ViewBox: box, Root: root}
	return svg
}
func (d *drawing) puff(x, y, r, a float64) *shape {
	return fade(d.oval("dust", n(x), n(y), n(r), n(r)), a)
}
func (d *drawing) dust(p, pace float64) *shape {
	g := group(nil)
	if pace <= .5 {
		return g
	}
	for i, x := range []float64{38, 34.3} {
		age := math.Mod(math.Mod(p+float64(i)*math.Pi-1.5*math.Pi, tau)+tau, tau) / tau / .5
		if age >= 1 {
			continue
		}
		g.Kids = append(g.Kids, group(nil, d.puff(x-2-age*5, 35.6-age*1.8, .7+age*1.8, .55*(1-age)), d.puff(x+1+age*2, 35.9-age, .5+age*1.2, .45*(1-age))))
	}
	return g
}
func leg(p, pace, x, y, tuck float64, kids ...*shape) *shape {
	return group(translate(0, -max(0, -math.Cos(p))*2.4*pace), group(rotate(26*pace*math.Sin(p)+tuck, x, y), kids...))
}
func (d *drawing) rex(a pose, hat *shape) *shape {
	p, pace := a.stride, a.pace
	head := 3 * pace * math.Sin(2*p-.6)
	jaw := 8 * pace * max(0, math.Sin(2*p+1))
	arm := 25 * math.Sin(2*p)
	tail := 7 * pace * math.Sin(p)
	var maw, eye *shape
	if a.party {
		head += -10*a.roar + 2*a.roar*math.Sin(a.wave)
		jaw += a.roar * (18 + 5*math.Sin(a.wave*1.2))
		arm = arm*(1-a.roar) + a.roar*(-20+40*math.Sin(a.wave))
		tail += 12 * a.roar * math.Sin(a.wave/1.5)
		maw = fade(d.path("maw", "M42 13.6H54L51.5 18.6L44.5 18.2Z"), a.roar)
	} else {
		head -= 6 * a.crouch
		tail -= 10 * a.crouch
	}
	if a.roar > .5 {
		eye = d.path("grin", "M45.6 8.9Q47.5 6 49.4 8.9")
	} else {
		white, r := n(2.1+.8*a.young), n(1.15+.45*a.young)
		ry := r
		if a.blink {
			ry = .12
		}
		eye = group(nil, d.oval("white", 47.5, 8, white, white), d.oval("ink", 48.2, 8.1, r, ry))
	}
	face := group(rotate(head, 42, 13), maw,
		group(rotate(jaw, 42, 14), d.path("shade", "M41.5 13.5H53.5C55 13.5 55.4 16.2 53.6 16.8L44.5 17.6C41 17.6 39.6 14.2 41.5 13.5Z")),
		d.path("white", "M45 14.2l.7 1.2l.7 -1.2ZM49.4 14.2l.7 1.2l.7 -1.2Z"),
		d.path("skin", "M37 11.5C37 6 41.5 3 48 3C54.5 3 57.8 5.6 57.8 9.6C57.8 12.8 55.6 14.5 52.5 14.5H43.5C39.5 14.5 37 14 37 11.5Z"),
		fade(d.oval("blush", 50.8, 11.6, 1.9, 1), .5), eye, d.oval("ink", 56, 7.2, .45, .45), hat)
	torso := group(translate(0, pace*(.5-1.1*math.Abs(math.Cos(p)))+1.6*a.crouch),
		group(rotate(tail, 27, 21), d.path("skin", "M27 16.5C19 17 9.5 21 3 26.5C10 26 18 26.5 27 26.5Z")),
		group(rotate(-25, 32, 21.5), d.oval("skin", 32, 21.5, 9.5, 8.2)), d.oval("belly", 35.2, 24, 4.6, 5),
		group(rotate(arm, 38.6, 21.4), d.path("arm", "M38.6 21.4l3 1.6l.9 -1.3")), face)
	return group(nil, group(scale(1-.35*a.air, 32, 37.3), d.shadow()), d.dust(p, pace),
		group(translate(0, -a.lift),
			leg(p+math.Pi, pace, 29.5, 24, -16*a.air, d.rect("shade", 26.5, 23, 6, 12, 3), d.oval("shade", 31, 35.2, 4.2, 1.9)),
			torso,
			leg(p, pace, 33.2, 25, 14*a.air, d.rect("skin", 30, 24, 6.4, 11.5, 3.2), d.oval("skin", 34.8, 35.3, 4.4, 2))))
}
func (d *drawing) shadow() *shape { return fade(d.oval("shadow", 32, 37.3, 12, 1.5), .12) }
func Standing() *ui.Node {
	var d drawing
	return d.svg("standing-dino", [4]float64{1, 1, 59, 39}, d.rex(pose{}, nil))
}
