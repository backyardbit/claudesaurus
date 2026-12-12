//go:build darwin && skia

package layout

import "testing"

func TestFragmentAddsSiblings(t *testing.T) {
	a, b := El("button", ""), El("aside", "")
	root := El("div", "", Fragment(a, Fragment(b)))
	if len(root.Kids) != 2 || root.Kids[0] != a || root.Kids[1] != b || a.Parent != root || b.Parent != root {
		t.Fatal("expected direct sibling controls")
	}
}
