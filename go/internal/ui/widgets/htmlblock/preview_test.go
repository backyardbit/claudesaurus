//go:build darwin && skia && cef

package htmlblock

import (
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
)

func TestResumeClampedScrollAfterResize(t *testing.T) {
	for _, tc := range []struct{ target, back, want float64 }{
		{250, 0, 250},  // finite request, only the missing part
		{990, 0, 256},  // scroll into view beyond the bottom
		{990, 10, 230}, // a newer upward wheel event wins
		{240, 0, 240},  // no pending request
	} {
		parent := ui.El("div", "scroller")
		parent.S.ScrollY = true
		parent.MaxScrollY = 240
		parent.ScrollBy(0, tc.target)
		parent.ScrollBy(0, 0) // range validation must retain the target
		s := slot{bottom: 240, lastHeight: 48}
		n := ui.El("iframe", "html-frame")
		n.Parent = parent
		n.H = 64
		parent.ScrollBy(0, -tc.back)
		s.keepBottom(n)
		s.keepBottom(n)
		if parent.ScrollY != tc.want {
			t.Errorf("target %g back %g: got %g want %g", tc.target, tc.back, parent.ScrollY, tc.want)
		}
	}
}

func TestIntrinsicSVGUsesNativeLineBox(t *testing.T) {
	m := Manager{}
	defer m.Close()
	n := m.Preview("diagram", "svg", `<svg width="220" height="60"/>`)
	if n.Cls != "svg-preview" || len(n.Kids) != 1 || n.Kids[0].Tag != "img" || n.Kids[0].IW != 220 || n.Kids[0].IH != 60 {
		t.Fatal("missing intrinsic image")
	}
}
