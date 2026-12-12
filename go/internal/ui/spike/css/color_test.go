package css

import (
	"math"
	"testing"
)

// The computed values Chromium reports for the theme's mixes (oracle dump of welcome-light).
func TestMixMatchesBlink(t *testing.T) {
	fg, bg := Hex("#1f2328"), Hex("#fafafa")
	cases := []struct {
		name    string
		got     Color
		l, a, b float64
	}{
		{"--well", Mix(fg, 0.05, bg), 0.948553, -0.000109858, -0.000515759},
		{"--line", Mix(fg, 0.17, bg), 0.860846, -0.000480948, -0.00180093},
		{"--faint", Mix(fg, 0.40, bg), 0.692741, -0.0011922, -0.00426418},
		{"--muted", Mix(fg, 0.62, bg), 0.531945, -0.00187253, -0.00662032},
		{"--mine", Mix(Hex("#d97757"), 0.24, bg), 0.910056, 0.0245282, 0.0196756},
	}
	for _, c := range cases {
		o := c.got.OKLab()
		if math.Abs(o.L-c.l) > 1e-6 || math.Abs(o.A-c.a) > 1e-6 || math.Abs(o.B-c.b) > 1e-6 {
			t.Errorf("%s = %v, Blink says oklab(%g %g %g)", c.name, o, c.l, c.a, c.b)
		}
	}
}

func TestTransparentDiffTint(t *testing.T) {
	green := Hex("#1a7f37")
	for _, c := range []Color{Mix(green, .14, Transparent), Mix(Transparent, .86, green)} {
		if c.WithAlpha(1) != green || math.Abs(c.A-.14) > 1e-8 {
			t.Fatalf("tint lost chroma: %v", c)
		}
	}
}

// Effort stops mix --well with transparent. Premultiplication leaves
// the opaque input's channels unchanged in either order.
func TestMixTransparent(t *testing.T) {
	well := Mix(Hex("#1f2328"), 0.05, Hex("#fafafa"))
	for _, got := range []Color{Mix(well, .8, Transparent), Mix(Transparent, .2, well)} {
		if math.Abs(got.R-well.R) > 1e-6 || math.Abs(got.G-well.G) > 1e-6 || math.Abs(got.B-well.B) > 1e-6 || got.A != .8 {
			t.Errorf("got %v, want %v", got, well.WithAlpha(.8))
		}
	}
}
func TestTransparentMixPreservesTint(t *testing.T) {
	yellow := Hex("#9a6700")
	for _, got := range []Color{Mix(yellow, .08, Transparent), Mix(Transparent, .92, yellow)} {
		if got.WithAlpha(1) != yellow || math.Abs(got.A-.08) > 1e-10 {
			t.Errorf("unexpected swarm tint %v", got)
		}
	}
}
