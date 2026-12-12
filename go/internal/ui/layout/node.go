//go:build skia && darwin

package layout

import (
	"math"
	"strings"
)

// Node is an element or a text run in the retained tree.
type Node struct {
	collapsedTop, collapsedBottom                   float64 // margins passed through a single block child
	Before, After                                   *Node
	Tag, Cls, Key                                   string
	Attr, Inline, Vars, Computed                    map[string]string
	Hover, Active, Focus, FocusVisible, FocusWithin bool
	ScrollX, ScrollY, MaxScrollX, MaxScrollY        float64
	// ScrollTargetY retains an explicit request beyond the current range.
	// An asynchronously growing preview can honor it up to that target.
	ScrollTargetY    float64
	Handler, Capture func(*Event)
	// BeforeScroll may adjust scroll offsets after ranges resolve, before paint.
	BeforeScroll func(*Node)
	Editor       Editor
	S            Style
	Kids         []*Node
	Parent       *Node

	IsText bool
	Text   string

	// Replaced content (an <svg>, a <textarea>): its natural size in CSS px and aspect ratio
	// (width / height, 0 = none). Content is what paint draws inside it.
	Replaced bool
	IW, IH   float64
	Aspect   float64
	Content  any

	// Results, in device px. X, Y is the border box's absolute origin.
	X, Y, W, H float64
	Slices     []InlineRect // line boxes relative to the union, for box-decoration-break: slice
	Frags      []Frag       // a text node's line fragments, absolute

	rx, ry   float64 // origin relative to relTo's border box
	relTo    *Node
	baseline float64 // first baseline below the border box's top; -1 if none
	laid     bool
}

type InlineRect struct{ X, Y, W, H float64 }

// Frag is a piece of a text node on one line.
type Frag struct {
	X, Y, W, H           float64 // the text's content area (ascent + descent), as Range.getClientRects
	Baseline             float64
	LineTop              float64 // the line box's top; text paints at the snapped line top plus its baseline offset
	Text                 string
	SelectedX, SelectedW float64
	UnclippedW, PrefixW  float64 // Range rects for an ellipsized run, excluding the ellipsis
}

// Fragment lets a single-node slot contribute sibling elements. Add
// splices its children into the parent before style matching or layout.
func Fragment(kids ...*Node) *Node { return &Node{Tag: "#fragment", Kids: kids} }

func (n *Node) Add(kids ...*Node) *Node {
	for _, k := range kids {
		if k.Tag == "#fragment" {
			n.Add(k.Kids...)
			continue
		}
		k.Parent = n
		n.Kids = append(n.Kids, k)
	}
	return n
}

// Walk visits the tree in document order.
func (n *Node) Walk(f func(*Node)) {
	f(n)
	for _, k := range n.Kids {
		k.Walk(f)
	}
}

// ScaleTransform returns the positive uniform paint scale and pivot, in device pixels.
func (n *Node) ScaleTransform() (scale, x, y float64) {
	scale = n.S.Scale
	if scale <= 0 {
		scale = 1
	}
	return scale, n.X + n.S.Origin[0].resolve(n.W, n.W/2), n.Y + n.S.Origin[1].resolve(n.H, n.H/2)
}

func (n *Node) inFlow() bool { return n.S.Position != Absolute && n.S.Display != None }

func (n *Node) isInlineLevel() bool {
	if n.IsText {
		return true
	}
	switch n.S.Display {
	case Inline, InlineBlock, InlineFlex, InlineGrid:
		return true
	}
	return false
}

func (n *Node) isAtomicInline() bool {
	return !n.IsText && (n.S.Display != Inline || n.Replaced)
}

func (n *Node) hasInlineContent() bool {
	for _, k := range n.Kids {
		if k.inFlow() && k.isInlineLevel() {
			return true
		}
	}
	return false
}

func (n *Node) isFlex() bool {
	return n.S.Display == Flex || n.S.Display == InlineFlex || n.S.Display == InlineGrid
}

func (n *Node) pad() (t, r, b, l float64) {
	s := &n.S
	return D(s.Padding[0]) + D(s.Border[0]), D(s.Padding[1]) + D(s.Border[1]),
		D(s.Padding[2]) + D(s.Border[2]), D(s.Padding[3]) + D(s.Border[3])
}

func (n *Node) padX() float64 { _, r, _, l := n.pad(); return r + l }

func (n *Node) padY() float64 { t, _, b, _ := n.pad(); return t + b }

// margins in device px; auto margins are 0 here.
func (n *Node) margins(cbW float64) (t, r, b, l float64) {
	m := n.S.Margin
	return m[0].resolve(cbW, 0), m[1].resolve(cbW, 0), m[2].resolve(cbW, 0), m[3].resolve(cbW, 0)
}

func clampLen(v float64, min, max Len, base float64) float64 {
	if !max.Auto() {
		v = math.Min(v, max.resolve(base, math.Inf(1)))
	}
	if !min.Auto() {
		v = math.Max(v, min.resolve(base, 0))
	}
	return v
}

// collapse applies white-space: normal collapsing within one text node.
func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if r == ' ' || r == '\n' || r == '\t' {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}

// Children returns the DOM children, excluding generated boxes.
func (n *Node) Children() []*Node {
	kids := n.Kids
	if len(kids) > 0 && kids[0] == n.Before {
		kids = kids[1:]
	}
	if len(kids) > 0 && kids[len(kids)-1] == n.After {
		kids = kids[:len(kids)-1]
	}
	return kids
}
