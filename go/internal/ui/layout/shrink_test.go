//go:build darwin && skia

package layout

import "testing"

func TestShrinkInnerBases(t *testing.T) {
	items := []*flexItem{}
	for i, width := range []float64{42, 278.25} {
		n := El("div", "")
		n.S.Padding[1], n.S.Padding[3] = 7.5, 7.5
		n.S.Shrink = 1
		limit := D([]float64{180, 240}[i])
		items = append(items, &flexItem{n: n, base: D(width), maxMain: limit, hyp: min(limit, D(width))})
	}
	shrinkItems(items, D(217.1875)-D(282), false)
	for i, w := range []float64{32.4140625, 184.7734375} {
		if items[i].main != LURound(w*Zoom) {
			t.Errorf("item %d width %v want %v", i, items[i].main, LURound(w*Zoom))
		}
	}
}
