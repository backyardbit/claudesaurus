//go:build darwin && skia

package style

import (
	"math"
	"strings"
	"time"

	l "github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
)

// Clock is driven by presentation timestamps, including a fixture's fake time.
type Clock struct{ states map[*Node]*motion }

type motion struct {
	target, current l.Style
	transitions     map[string]transition
	born            time.Time
}

type transition struct {
	from     l.Style
	start    time.Time
	duration time.Duration
	curve    string
}

func ease(x float64, curve string) float64 {
	if curve == "linear" || x <= 0 || x >= 1 {
		return x
	}
	a, b, c := .25, .1, .25
	if curve == "ease-out" {
		a, b, c = 0, 0, .58
	}
	bez := func(t, p, q float64) float64 { return 3*t*(1-t)*(1-t)*p + 3*t*t*(1-t)*q + t*t*t }
	lo, hi := 0., 1.
	for range 24 {
		mid := (lo + hi) / 2
		if bez(mid, a, c) < x {
			lo = mid
		} else {
			hi = mid
		}
	}
	return bez((lo+hi)/2, b, 1)
}

func differs(k string, a, b l.Style) bool {
	switch k {
	case "opacity":
		return a.Opacity != b.Opacity
	case "width":
		return a.Width != b.Width
	case "color":
		return a.Color != b.Color
	case "background-color":
		return a.Background != b.Background
	case "stroke-dasharray":
		return a.Dash != b.Dash
	case "transform":
		return a.RotateDeg != b.RotateDeg || a.TranslateX != b.TranslateX || a.TranslateY != b.TranslateY
	}
	return false
}

func blend(s *l.Style, k string, a l.Style, t float64) {
	mix := func(x, y float64) float64 { return x + (y-x)*t }
	length := func(x, y l.Len) l.Len {
		if y.Auto() {
			y.U = x.U
		}
		if x.Auto() || x.U == y.U {
			y.V = mix(x.V, y.V)
			y.Offset = mix(x.Offset, y.Offset)
		}
		return y
	}
	switch k {
	case "opacity":
		s.Opacity = mix(a.Opacity, s.Opacity)
	case "color":
		s.Color = css.Mix(a.Color, 1-t, s.Color)
	case "background-color":
		s.Background = css.Mix(a.Background, 1-t, s.Background)
	case "width":
		s.Width = length(a.Width, s.Width)
	case "stroke-dasharray":
		for i := range s.Dash {
			s.Dash[i] = mix(a.Dash[i], s.Dash[i])
		}
	case "transform":
		s.RotateDeg = mix(a.RotateDeg, s.RotateDeg)
		s.TranslateX = length(a.TranslateX, s.TranslateX)
		s.TranslateY = length(a.TranslateY, s.TranslateY)
	}
}

// Apply recascades targets and returns whether a future frame is needed.
func (c *Clock) Apply(e Env, root *Node, now time.Time) bool {
	active := false
	starts := map[*Node]l.Style{}
	fresh := false
	root.Walk(func(n *Node) {
		if !n.IsText && n.Tag != "anon" && c.states[n] == nil {
			fresh = true
		}
	})
	if fresh {
		e.Starting = true
		e.Apply(root)
		root.Walk(func(n *Node) {
			if c.states[n] == nil {
				starts[n] = n.S
			}
		})
		e.Starting = false
	}
	e.Apply(root)
	next := map[*Node]*motion{}
	root.Walk(func(n *Node) {
		if n.IsText || n.Tag == "anon" {
			n.S = n.Parent.S.Inherit()
			return
		}
		m := c.states[n]
		if m == nil {
			m = &motion{target: starts[n], current: starts[n], born: now}
		}
		next[n] = m
		dest := n.S
		running := map[string]transition{}
		for _, spec := range parts(n.Computed["transition"], ',') {
			fields := strings.Fields(spec)
			if len(fields) < 2 || e.Reduced {
				continue
			}
			key := fields[0]
			tr, ok := m.transitions[key]
			if differs(key, m.target, dest) {
				duration, _ := time.ParseDuration(fields[1])
				delay := time.Duration(0)
				curve := "ease"
				if len(fields) > 2 {
					curve = fields[2]
				}
				if len(fields) > 3 {
					delay, _ = time.ParseDuration(fields[3])
				}
				if d := n.Computed["transition-delay"]; d != "" {
					delay, _ = time.ParseDuration(d)
				}
				tr = transition{m.current, now.Add(delay), duration, curve}
				ok = true
			}
			if !ok || tr.duration <= 0 {
				continue
			}
			t := max(0, float64(now.Sub(tr.start))/float64(tr.duration))
			if t < 1 {
				running[key] = tr
				blend(&n.S, key, tr.from, ease(t, tr.curve))
				active = true
			}
		}
		if a := strings.Fields(n.Computed["animation"]); !e.Reduced && len(a) >= 2 && a[0] == "ghost-pulse" {
			duration, _ := time.ParseDuration(a[1])
			if duration > 0 {
				u := float64(now.Sub(m.born)%duration) / float64(duration)
				for j := 1; j < len(program.Pulse); j++ {
					p, q := program.Pulse[j-1], program.Pulse[j]
					if u >= q[0] {
						continue
					}
					t := math.Floor(p[2]*(u-p[0])/(q[0]-p[0])) / p[2]
					n.S.Opacity = p[1] + (q[1]-p[1])*t
					break
				}
				active = true
			}
		}
		m.target, m.current, m.transitions = dest, n.S, running
	})
	c.states = next
	return active
}
