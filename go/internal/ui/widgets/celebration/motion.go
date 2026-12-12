// Package celebration implements the Working and Celebration animation clocks.
// The page drives Frame with elapsed seconds, once per 30 Hz timer tick.
package celebration

import (
	"math"
	"math/rand/v2"
)

const tau = 2 * math.Pi

func span(t, a, b float64) float64 { return max(0, min(1, (t-a)/(b-a))) }
func ease(x float64) float64 {
	if x < .5 {
		return 2 * x * x
	}
	return 1 - 2*(1-x)*(1-x)
}
func overshoot(x float64) float64 { x--; return 1 + 2.9*x*x*x + 1.9*x*x }

type Stage struct{ Ground, Left, Right, Width, Height float64 }
type bit struct {
	x, y, vx, vy, w, h, spin, spinSpeed, flip, flipSpeed float64
	color                                                int
	round                                                bool
}
type Party struct {
	Stage  Stage
	PR     *int
	Still  bool
	Random func() float64
	last   float64
	volley int
	bits   []bit
}

func (p *Party) launch(count int) {
	random := p.Random
	if random == nil {
		random = rand.Float64
	}
	s := p.Stage
	speed := math.Sqrt(2 * .22 * s.Ground * .6)
	for j, x := range []float64{s.Left + 24, s.Right - 24} {
		aim := -math.Pi/2 + .45 - float64(j)*.9
		for i := range count {
			angle := aim + (random()-.5)*.75
			v := speed * (.55 + random()*.6)
			p.bits = append(p.bits, bit{x, s.Ground, math.Cos(angle) * v, math.Sin(angle) * v, 6 + random()*4, 3.5 + random()*3, random() * tau, (random() - .5) * .3, random() * tau, .1 + random()*.2, i % 6, random() < .2})
		}
	}
	p.volley++
}

func (p *Party) advance(t float64) bool {
	if p.Still {
		return t >= 3
	}
	if p.volley == 0 && t >= 1.7 {
		p.launch(55)
	}
	if p.volley == 1 && t >= 1.7+.6 {
		p.launch(40)
	}
	steps := (t - p.last) * 60
	p.last = t
	flying := p.bits[:0]
	for _, b := range p.bits {
		if b.y > p.Stage.Height+20 {
			continue
		}
		b.vx *= math.Pow(.985, steps)
		b.vy = min(b.vy+.22*steps, 3.4)
		b.x += (b.vx + math.Sin(b.flip)*.6) * steps
		b.y += b.vy * steps
		b.spin += b.spinSpeed * steps
		b.flip += b.flipSpeed * steps
		flying = append(flying, b)
	}
	p.bits = flying
	return t >= 4.4 && len(flying) == 0
}

type pose struct {
	stride, pace, crouch, air, roar, wave, young float64
	blink, party                                 bool
	x, opacity, lift, bubble, wobble             float64
}

func (p *Party) at(t float64) pose {
	if p.Still {
		t = 2
	}
	s := p.Stage
	middle := (s.Left+s.Right)/2 - 85
	from, to := max(-190, middle-640), min(s.Width+20, middle+900)
	a := pose{x: middle, party: true, wave: t * tau * 4.5, blink: math.Mod(t, 2.9) < .14}
	steps := 3.
	if t < 1.5 {
		a.x = from + (middle-from)*(1-math.Pow(1-t/1.5, 2))
		a.pace = 1 - ease(span(t, 1.1, 1.5))
	} else if t >= 3.2 {
		a.x = middle + (to-middle)*math.Pow(span(t, 3.2, 4.3), 2)
		a.pace = 1.3 * ease(span(t, 3.2, 3.4))
		steps = 3.6
	}
	a.stride = t * tau * steps
	a.crouch = math.Sin(math.Pi * span(t, 1.55, 1.7))
	if !p.Still && t >= 1.7 && t < 2.9 {
		hop := math.Mod((t-1.7)/.6, 1)
		a.air = math.Sin(hop * math.Pi)
		a.wobble = -12 * math.Sin(hop*tau)
		a.crouch += .8 * max(0, 1-min(hop, 1-hop)/.1)
	}
	a.lift = 13 * a.air
	a.opacity = min(span(t, 0, .15), 1-span(t, 4.25, 4.4))
	a.roar = ease(span(t, 1.6, 1.75)) - ease(span(t, 2.95, 3.15))
	a.bubble = ease(span(t, 1.75, 1.9)) * (1 - ease(span(t, 3, 3.2)))
	if p.Still {
		a.roar, a.bubble = 1, 1
	}
	return a
}
