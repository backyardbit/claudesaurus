//go:build darwin && skia

package htmlblock

import "github.com/backyardbit/claudesaurus/go/internal/ui"

// Visible tests the viewport and every overflow ancestor in device space.
func Visible(n *ui.Node) bool {
	l, t, r, b := n.X, n.Y, n.X+n.W, n.Y+n.H
	for p := n.Parent; p != nil; p = p.Parent {
		if p.S.Overflow || p.Parent == nil {
			l = max(l, p.X)
			r = min(r, p.X+p.W)
			t = max(t, p.Y)
			b = min(b, p.Y+p.H)
		}
	}
	return l < r && t < b
}
