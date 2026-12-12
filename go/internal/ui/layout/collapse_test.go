//go:build darwin && skia

package layout

import "testing"

func TestParagraphMarginThroughBlock(t *testing.T) {
	for _, clip := range []bool{false, true} {
		label := El("div", "")
		label.S.Height = P(15)
		label.S.Margin[2] = P(3)
		p := El("p", "")
		p.S.Height = P(20)
		p.S.Margin[0] = P(10)
		p.S.Margin[2] = P(10)
		wrapper := El("div", "", p)
		wrapper.S.Overflow = clip
		root := El("div", "", label, wrapper)
		root.layout(D(200), -1, D(200), -1)
		want := D(25)
		if clip {
			want = D(28)
		}
		if wrapper.ry+p.ry != want || root.H != want+D(30) {
			t.Fatalf("clip %v, paragraph y=%v height=%v", clip, wrapper.ry+p.ry, root.H)
		}
	}
}
