//go:build darwin && skia

package layout

import "testing"

func TestBalancedMeasure(t *testing.T) {
	measure := func(text string) float64 { return float64(len(text)) }
	words := []string{"abc ", "def ", "ghi ", "jkl"}
	if w := balancedWidth(words, 12, measure); w < 7 || w > 7.5 {
		t.Fatalf("two pairs of words need a measure of seven, got %v", w)
	}
	if w := balancedWidth(words, 16, measure); w != 16 {
		t.Fatalf("single line width changed to %v", w)
	}
}
