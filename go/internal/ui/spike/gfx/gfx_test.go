//go:build skia && darwin

package gfx

import (
	"os"
	"testing"
)

func TestSmoke(t *testing.T) {
	for _, b := range []Backend{CPU, Metal} {
		s, err := NewSurface(64, 64, b)
		if err != nil {
			t.Fatal(err)
		}
		s.Clear(Color{1, 1, 1, 1})
		s.FillRRect(Rect{8, 8, 40, 40}, Uniform(10), Color{1, 0, 0, 1}, true)
		img := s.Image()
		if img.Pix[(30*64+30)*4] != 255 || img.Pix[(30*64+30)*4+1] != 0 {
			t.Fatalf("backend %d: centre %v", b, img.Pix[(30*64+30)*4:(30*64+30)*4+4])
		}
		s.Close()
	}
	data, err := os.ReadFile("../../../../../dist/ui/assets/inter-latin-wght-normal-Dx4kXJAl.woff2")
	if err != nil {
		t.Skip(err)
	}
	f, err := LoadFont(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("axes %s; width(Opus 5.5 @24) = %v; metrics %+v", f.Axes(), f.Width(24, 400, "Opus 5.5", ""), f.Metrics(24, 400))
}
