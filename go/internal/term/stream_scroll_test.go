package term

import (
	"testing"
	"time"
)

// A growing answer scrolls past a fixed working indicator. The page reports
// only changed pixels, so the unchanged indicator is a hole in the damage.
func TestStreamingScrollPreservesStationaryIndicator(t *testing.T) {
	terminal, ft := openFake(t, Options{})
	defer ft.close()
	defer terminal.Close()
	surface := terminal.NewSurface(SurfaceOptions{MaxFPS: 1000})
	doc := pattern(240, 900, 5)
	for y := 0; y < 900; y += 37 {
		paint(doc, Rect{10, y, 200, 3}, y)
	}
	frame := func(top int) Frame {
		f := scrolled(doc, top, 300)
		paint(f, Rect{0, 180, 240, 16}, 33)
		return f
	}
	surface.Present(frame(100))
	surface.Flush(time.Second)
	for _, top := range []int{140, 100} {
		f := frame(top)
		surface.Present(f, Rect{0, 0, 240, 180}, Rect{0, 196, 240, 104})
		surface.Flush(time.Second)
		ft.settle(terminal)
		checkShown(t, ft, f, 0, 0)
	}
}
