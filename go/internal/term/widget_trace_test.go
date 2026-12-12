package term

import (
	"compress/gzip"
	"io"
	"os"
	"testing"
	"time"
)

// Eleven 640x384 BGRA frames from ui-tools -trace in a detached Rex pane.
// The known-good tiled run was decoded at each synchronized update with
// kittysim. Each frame is XORed with its predecessor for compression.
// Damage is the original Scene convention of up to 64 changed rows per rect.
func TestWidgetTraceAuto(t *testing.T) {
	steps := []struct {
		name   string
		damage []Rect
	}{
		{"folded", nil},
		{"unfold turn", []Rect{{45, 196, 591, 31}, {624, 342, 12, 7}}},
		{"show run", []Rect{{45, 196, 195, 10}, {624, 221, 12, 64}, {624, 285, 12, 10}, {624, 343, 12, 8}}},
		{"open successful command", []Rect{{624, 289, 12, 14}, {624, 345, 12, 6}}},
		{"open failed command", []Rect{{624, 297, 12, 14}, {624, 345, 12, 7}}},
		{"open edit", []Rect{{624, 305, 12, 13}, {624, 346, 12, 6}}},
		{"permission", []Rect{{45, 0, 550, 21}, {46, 32, 494, 64}, {49, 96, 485, 13}, {47, 125, 442, 29}, {45, 165, 356, 40}, {48, 236, 588, 64}, {216, 300, 420, 64}, {249, 364, 331, 3}}},
		{"allow", []Rect{{45, 0, 550, 64}, {45, 64, 550, 64}, {45, 128, 550, 18}, {66, 183, 570, 59}, {624, 257, 12, 30}}},
		{"question", []Rect{{74, 0, 492, 46}, {74, 54, 492, 64}, {45, 118, 550, 64}, {45, 182, 591, 64}, {45, 246, 591, 64}, {216, 310, 420, 57}}},
		{"select choice", []Rect{{74, 0, 492, 39}, {75, 54, 72, 34}, {74, 96, 492, 64}, {74, 160, 492, 19}, {45, 184, 591, 64}, {45, 248, 550, 35}, {624, 343, 12, 10}}},
		{"custom answer", []Rect{{74, 109, 492, 64}, {77, 173, 486, 6}}},
	}
	file, err := os.Open("testdata/widgets.xor.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	z, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	ft := newFakeTerminal(t, 80, 24, 8, 16)
	defer ft.close()
	term, err := Open(Options{In: ft.slave, Out: ft.slave, KeepSignals: true})
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	s := term.NewSurface(SurfaceOptions{Strategy: StrategyAuto, Quiet: QuietNone, MaxFPS: 1000})
	if s.Stats().Strategy != StrategyFrameEdits || !term.caps.Compose {
		t.Fatal("expected frame edits with compose")
	}
	f := Frame{Width: 640, Height: 384, Pix: make([]byte, 640*384*4)}
	delta := make([]byte, len(f.Pix))
	for i, step := range steps {
		if _, err := io.ReadFull(z, delta); err != nil {
			t.Fatal(err)
		}
		for j, b := range delta {
			f.Pix[j] ^= b
		}
		t.Logf("present %d (%s)", i+1, step.name)
		s.Present(f, step.damage...)
		if !s.Flush(3 * time.Second) {
			t.Fatal("present timeout")
		}
		ft.settle(term)
		checkShown(t, ft, f, 0, 0)
	}
	if _, err := z.Read(delta); err != io.EOF {
		t.Fatalf("expected end of trace, got %v", err)
	}
	if stats := s.Stats(); stats.Scrolls < 2 || stats.Errors != 0 {
		t.Fatalf("unexpected trace statistics: %+v", stats)
	}
}
