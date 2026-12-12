package celebration

import (
	"math"
	"testing"
)

func TestParty(t *testing.T) {
	p := Party{Stage: Stage{480, 20, 780, 800, 600}, Random: func() float64 { return .5 }}
	if a := p.at(2); a.x != 315 || a.roar != 1 || a.bubble != 1 || math.Abs(a.lift-13) > 1e-8 {
		t.Fatal(a)
	}
	for i := 0; i <= 300; i++ {
		done := p.advance(float64(i) / 30)
		if i == 51 && len(p.bits) != 110 || i == 69 && len(p.bits) != 190 {
			t.Fatal(i, len(p.bits))
		}
		if done {
			if i < 132 {
				t.Fatal(i)
			}
			return
		}
	}
	t.Fatal("confetti never cleared")
}
func TestStill(t *testing.T) {
	p := Party{Still: true}
	if p.advance(2) || !p.advance(3) || p.at(2).lift != 0 || len(p.bits) != 0 {
		t.Fatal("reduced motion")
	}
}

func TestConfettiTerminalVelocity(t *testing.T) {
	p := Party{bits: []bit{{vy: 3.3}}, Stage: Stage{Height: 600}}
	p.advance(1. / 30)
	if p.bits[0].vy != 3.4 || p.bits[0].y != 6.8 {
		t.Fatal(p.bits[0])
	}
}
