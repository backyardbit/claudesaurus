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

func TestHiddenPositionedDescendantsHaveNoBox(t *testing.T) {
	child := El("hr", "")
	child.S.Position = Absolute
	child.S.Width = P(10)
	child.S.Height = P(50)
	child.S.TranslateX = P(4)
	hidden := El("aside", "", child)
	root := El("div", "", hidden)
	LayoutWithGutter(root, 200, 100, 0)
	if child.W == 0 {
		t.Fatal("expected visible resizer")
	}
	hidden.S.Display = None
	LayoutWithGutter(root, 200, 100, 0)
	if child.X != 0 || child.Y != 0 || child.W != 0 || child.H != 0 {
		t.Fatal("hidden resizer retained a box")
	}
}
