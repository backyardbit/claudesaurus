//go:build skia && darwin

package layout

import "math"

// Resolve scroll ranges before moving descendants. A nested viewport confines
// its own overflow, so its scrolled content cannot enlarge an outer viewport.
func (n *Node) ranges(commit bool) (right, bottom float64) {
	if n.S.Display == None {
		return
	}
	right, bottom = n.X+n.W, n.Y+n.H
	// Scrollable content includes the trailing padding after the last
	// fragment, even when it extends beyond the border box.
	if n.S.ScrollX {
		right -= D(n.S.Padding[1])
	}
	for _, f := range n.Frags {
		right = max(right, f.X+f.W)
		bottom = max(bottom, f.Y+f.H)
	}
	for _, k := range n.Kids {
		r, b := k.ranges(commit)
		if k.S.Fixed {
			continue
		}
		right = max(right, r)
		bottom = max(bottom, b)
	}
	n.MaxScrollX, n.MaxScrollY = 0, 0
	if n.S.ScrollX {
		right += D(n.S.Padding[1])
		n.MaxScrollX = max(0, math.Round(right)-math.Round(n.X+n.W))
	}
	if n.S.ScrollY {
		n.MaxScrollY = max(0, math.Round(bottom)-math.Round(n.Y+n.H))
	}
	if commit {
		n.ScrollBy(0, 0)
		if n.BeforeScroll != nil {
			n.BeforeScroll(n)
		}
	}
	if n.S.Overflow {
		return n.X + n.W, n.Y + n.H
	}
	return
}

func (n *Node) ScrollBy(dx, dy float64) bool {
	x, y := n.ScrollX, n.ScrollY
	if dy != 0 {
		n.ScrollTargetY = y + dy
	}
	n.ScrollX = max(0, min(n.MaxScrollX, x+dx))
	n.ScrollY = max(0, min(n.MaxScrollY, y+dy))
	return x != n.ScrollX || y != n.ScrollY
}

func (n *Node) ScrollIntoView() {
	top, bottom := n.Y, n.Y+n.H
	for p := n.Parent; p != nil; p = p.Parent {
		if !p.S.ScrollY {
			continue
		}
		before := p.ScrollY
		if top < p.Y {
			p.ScrollBy(0, top-p.Y)
		} else if bottom > p.Y+p.H {
			p.ScrollBy(0, bottom-p.Y-p.H)
		}
		top += before - p.ScrollY
		bottom += before - p.ScrollY
	}
}

func (n *Node) offset(x, y float64) {
	if n.S.Display == None {
		return
	}
	if n.S.Fixed {
		x, y = 0, 0
	}
	x += n.S.TranslateX.resolve(n.W, 0)
	y += n.S.TranslateY.resolve(n.H, 0)
	n.X += x
	n.Y += y
	for i := range n.Frags {
		f := &n.Frags[i]
		f.X += x
		f.Y += y
		f.LineTop += y
		f.Baseline += y
	}
	for _, k := range n.Kids {
		k.offset(x-math.Round(n.ScrollX), y-math.Round(n.ScrollY))
	}
}
