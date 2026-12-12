//go:build skia && darwin

package layout

import (
	"math"
)

// Intrinsic lets inline content measure itself after the cascade. Sizes are
// CSS pixels, including the distance from the top to the first baseline.
type Intrinsic interface {
	Measure(*Style) (width, height, baseline float64)
}

// Layout lays the tree out in a viewport of w x h CSS px, then resolves absolute positions.
func Layout(root *Node, w, h float64) {
	LayoutWithGutter(root, w, h, 0)
}

// LayoutWithGutter reserves space only for overflowing vertical scrollports.
func LayoutWithGutter(root *Node, w, h, gutter float64) {
	MeasureWithGutter(root, w, h, gutter)
	ResolveScroll(root)
}

// MeasureWithGutter leaves scroll offsets untouched until container sizes settle.
func MeasureWithGutter(root *Node, w, h, gutter float64) {
	place(root, w, h)
	if gutter > 0 {
		root.ranges(false)
		var changed []*Node
		root.Walk(func(n *Node) {
			if n.MaxScrollY > 0 && n.S.ScrollY && n.Computed["scrollbar-width"] != "none" {
				n.S.Padding[1] += gutter
				changed = append(changed, n)
			}
		})
		if len(changed) > 0 {
			place(root, w, h)
			root.ranges(false)
		}
		// Narrowing the column for a vertical scrollbar can make an
		// otherwise fitting pre overflow. Reserve its horizontal track in
		// the auto height before committing the parent's scroll range.
		var horizontal []*Node
		root.Walk(func(n *Node) {
			if n.MaxScrollX > 0 && n.S.ScrollX && n.Computed["scrollbar-width"] != "none" {
				n.S.Padding[2] += gutter
				horizontal = append(horizontal, n)
			}
		})
		if len(horizontal) > 0 {
			place(root, w, h)
			for _, n := range horizontal {
				n.S.Padding[2] -= gutter
			}
		}
		for _, n := range changed {
			n.S.Padding[1] -= gutter
		}
	}
}

// ResolveScroll runs the scroll callbacks once, against the final layout.
func ResolveScroll(root *Node) {
	root.ranges(true)
	root.offset(0, 0)
}

func place(root *Node, w, h float64) {
	root.Walk(func(n *Node) {
		n.X, n.Y = 0, 0
		n.laid = false
		n.baseline = -1
		n.Frags = nil
		n.rx, n.ry, n.W, n.H = 0, 0, 0, 0
		n.relTo = nil
		if c, ok := n.Content.(Intrinsic); ok && n.Replaced {
			var base float64
			n.IW, n.IH, base = c.Measure(&n.S)
			n.baseline = D(base)
		}
		n.Slices = nil
	})
	vw, vh := LU(w*Zoom), LU(h*Zoom)
	root.layout(vw, vh, vw, vh)
	root.relTo = nil
	finish(root, 0, 0)
	var abs []*Node
	// A display:none subtree has no boxes, including positioned descendants.
	var collect func(*Node)
	collect = func(n *Node) {
		if n.S.Display == None {
			return
		}
		if n != root && n.S.Position == Absolute {
			abs = append(abs, n)
		}
		for _, k := range n.Kids {
			collect(k)
		}
	}
	collect(root)
	for _, n := range abs {
		layoutAbsolute(n)
	}
}

func finish(n *Node, ox, oy float64) {
	if n.S.Display == None {
		return
	}
	n.X, n.Y = ox+n.rx, oy+n.ry
	for i := range n.Frags {
		n.Frags[i].X += ox
		n.Frags[i].Y += oy
		n.Frags[i].Baseline += oy
		n.Frags[i].LineTop += oy
	}
	for _, k := range n.Kids {
		if k.S.Position == Absolute && !k.IsText {
			continue
		}
		if k.relTo != nil && k.relTo != n {
			// An inline box: placed relative to its formatting context's root.
			finish(k, k.relTo.X, k.relTo.Y)
			continue
		}
		finish(k, n.X, n.Y)
	}
}

// ---- Intrinsic sizes (border-box widths, device px) ----

func (n *Node) maxContent() float64 { return n.intrinsic(false) }

func (n *Node) minContent() float64 { return n.intrinsic(true) }

func (n *Node) intrinsic(min bool) float64 {
	if n.IsText {
		t := collapse(n.Text)
		if min {
			best := 0.0
			for _, w := range splitWords(t) {
				best = math.Max(best, LUCeil(n.S.TextWidth(w)))
			}
			return best
		}
		return LUCeil(n.S.TextWidth(trimSpaces(t)))
	}
	if n.S.Width.U == Px {
		return D(n.S.Width.V)
	}
	if n.Replaced {
		return n.replacedWidth(-1)
	}
	var content float64
	switch {
	case n.isFlex() && !n.S.Column:
		gap := D(n.S.Gap)
		count := 0
		for _, k := range n.Kids {
			if !k.inFlow() {
				continue
			}
			_, r, _, l := k.margins(-1)
			v := k.intrinsic(min)
			if !k.S.MinWidth.Auto() {
				v = math.Max(v, k.S.MinWidth.resolve(-1, 0))
			}
			content += v + r + l
			count++
		}
		if count > 1 {
			content += gap * float64(count-1)
		}
	case n.hasInlineContent():
		content = n.inlineIntrinsic(min)
	default:
		for _, k := range n.Kids {
			if !k.inFlow() {
				continue
			}
			_, r, _, l := k.margins(-1)
			content = math.Max(content, k.intrinsic(min)+r+l)
		}
	}
	v := content + n.padX()
	if !n.S.MinWidth.Auto() && n.S.MinWidth.U == Px {
		v = math.Max(v, D(n.S.MinWidth.V))
	}
	return v
}

func (n *Node) replacedWidth(cbW float64) float64 {
	if !n.S.Width.Auto() {
		return n.S.Width.resolve(cbW, 0)
	}
	if !n.S.Height.Auto() && n.Aspect > 0 {
		return LU(max(0, n.S.Height.resolve(-1, 0)-n.padY())*n.Aspect) + n.padX()
	}
	w := D(n.IW)
	if cbW >= 0 {
		w = clampLen(w, n.S.MinWidth, n.S.MaxWidth, cbW)
	}
	return w
}

func (n *Node) replacedHeight(w float64) float64 {
	if !n.S.Height.Auto() {
		return n.S.Height.resolve(-1, 0)
	}
	if n.Aspect > 0 && (!n.S.Width.Auto() || w != D(n.IW)) {
		return LU(w / n.Aspect)
	}
	return D(n.IH)
}

// shrinkToFit is min(max(min-content, available), max-content).
func (n *Node) shrinkToFit(avail float64) float64 {
	return math.Min(math.Max(n.minContent(), avail), n.maxContent())
}

// ---- Layout ----

// layout sizes n to border-box width w (and height h, or -1 for auto) and places its content.
// cbW and cbH are its containing block's content size, for percentages (-1 = indefinite).
func (n *Node) layout(w, h, cbW, cbH float64) {
	n.collapsedTop, n.collapsedBottom = 0, 0
	n.laid = true
	if n.Replaced {
		n.W = w
		if h < 0 {
			h = clampLen(n.replacedHeight(w), n.S.MinHeight, n.S.MaxHeight, cbH)
		}
		n.H = h
		return
	}
	if h < 0 && !n.S.Height.Auto() {
		h = n.S.Height.resolve(cbH, -1)
	}
	n.W = w
	pt, _, pb, _ := n.pad()
	cw := w - n.padX()
	ch := -1.0
	if h >= 0 {
		ch = h - n.padY()
	}
	var contentH float64
	if n.Editor != nil && h < 0 {
		// A multiline control only knows its intrinsic height after flex sizing.
		if editor, ok := n.Editor.(interface{ AutoHeight(*Node, float64) float64 }); ok {
			h = clampLen(editor.AutoHeight(n, cw), n.S.MinHeight, n.S.MaxHeight, cbH)
			n.H = h
			return
		}
	}
	switch {
	case n.Tag == "table":
		contentH = n.layoutTable(cw)
	case n.S.Display == Grid:
		contentH = n.layoutGrid(cw)
	case n.isFlex():
		contentH = n.layoutFlex(cw, ch, cbH)
	case n.hasInlineContent():
		contentH = n.layoutInline(cw)
	default:
		contentH = n.layoutBlockFlow(cw, ch)
	}
	if h < 0 {
		h = contentH + pt + pb
		h = clampLen(h, n.S.MinHeight, n.S.MaxHeight, cbH)
	}
	n.H = h
}

func (n *Node) layoutBlockFlow(cw, ch float64) float64 {
	pt, _, _, pl := n.pad()
	y := 0.0
	prevMB := 0.0
	first := true
	for _, k := range n.Kids {
		if !k.inFlow() {
			continue
		}
		mt, mr, mb, ml := k.margins(cw)
		var w float64
		switch {
		case k.Replaced:
			w = k.replacedWidth(cw)
		case !k.S.Width.Auto():
			w = clampLen(k.S.Width.resolve(cw, 0), k.S.MinWidth, k.S.MaxWidth, cw)
		default:
			w = clampLen(cw-ml-mr, k.S.MinWidth, k.S.MaxWidth, cw)
		}
		if k.S.Margin[1].Auto() && k.S.Margin[3].Auto() {
			ml = LU((cw - w) / 2)
		} else if k.S.Margin[3].Auto() {
			ml = cw - w - mr
		}
		k.relTo = n
		k.layout(w, -1, cw, ch)
		// An unbordered, auto-height block around a single paragraph
		// passes its vertical margins through to adjacent siblings.
		if len(k.Kids) == 1 && k.S.Display == Block && !k.S.Overflow && k.padY() == 0 &&
			k.S.Height.Auto() && k.S.MinHeight.Auto() && k.S.MaxHeight.Auto() && mt >= 0 && mb >= 0 {
			child := k.Kids[0]
			if child.S.Display == Block && child.inFlow() && !child.IsText && child.relTo == k {
				top, _, bottom, _ := child.margins(w - k.padX())
				// The child may itself wrap an unbordered block. Use the
				// margins that actually positioned it, not just its CSS.
				if child.collapsedTop > 0 {
					top = child.collapsedTop
				}
				if child.collapsedBottom > 0 {
					bottom = child.collapsedBottom
				}
				if top >= 0 && bottom >= 0 && child.ry == top && k.H == top+child.H+bottom {
					mt, mb = math.Max(mt, top), math.Max(mb, bottom)
					k.collapsedTop, k.collapsedBottom = mt, mb
					child.ry = 0
					k.H = child.H
					if k.baseline >= 0 {
						k.baseline -= top
					}
				}
			}
		}
		if first {
			y += mt
		} else {
			y += math.Max(prevMB, mt)
		}
		k.rx, k.ry = pl+ml, pt+y
		if n.baseline < 0 && k.baseline >= 0 {
			n.baseline = k.ry + k.baseline
		}
		y += k.H
		prevMB = mb
		first = false
	}
	return y + prevMB
}

// flexItems wraps loose text children in anonymous blocks, as CSS does for flex containers.
func (n *Node) flexItems() []*Node {
	var items []*Node
	for i, k := range n.Kids {
		if !k.inFlow() {
			continue
		}
		if k.Computed["display"] == "contents" {
			items = append(items, k.flexItems()...)
			continue
		}
		if k.IsText {
			if trimSpaces(collapse(k.Text)) == "" {
				continue
			}
			anon := &Node{Tag: "anon", S: n.S.Inherit(), Parent: n}
			anon.Kids = []*Node{k}
			k.Parent = anon
			n.Kids[i] = anon
			k = anon
		}
		items = append(items, k)
	}
	return items
}

// Flex shrinking distributes negative space from the unclamped bases
// in proportion to inner sizes. A min/max violation freezes only items
// on the side of the net violation (CSS Flexbox section 9.7).
func shrinkItems(items []*flexItem, free float64, column bool) {
	var active []*flexItem
	for _, f := range items {
		if f.n.S.Shrink > 0 && f.base > f.minMain {
			free += f.hyp - f.base
			pad := f.n.padX()
			if column {
				pad = f.n.padY()
			}
			f.scale = f.n.S.Shrink * max(0, f.base-pad)
			active = append(active, f)
		}
	}
	for len(active) > 0 {
		scaled := 0.
		for _, f := range active {
			scaled += f.scale
		}
		if scaled == 0 {
			return
		}
		net := 0.
		for _, f := range active {
			target := f.base + LURound(free*f.scale/scaled)
			f.main = max(f.minMain, min(target, f.maxMain))
			f.violation = f.main - target
			net += f.violation
		}
		if net == 0 {
			return
		}
		next := active[:0]
		for _, f := range active {
			if net*f.violation > 0 {
				free += f.base - f.main
			} else {
				next = append(next, f)
			}
		}
		active = next
	}
}

func (n *Node) layoutFlex(cw, ch, cbH float64) float64 {
	pt, _, _, pl := n.pad()
	items := n.flexItems()
	column := n.S.Column
	gap := D(n.S.Gap)
	if column {
		gap = D(n.S.RowGap)
	}
	center := n.S.Display == InlineGrid
	fi := make([]*flexItem, len(items))
	sum := 0.0
	for i, k := range items {
		mt, mr, mb, ml := k.margins(cw)
		f := &flexItem{n: k}
		if column {
			f.mStart, f.mEnd, f.autoStart, f.autoEnd = mt, mb, k.S.Margin[0].Auto(), k.S.Margin[2].Auto()
			f.cStart, f.cEnd, f.cAuto = ml, mr, k.S.Margin[1].Auto() && k.S.Margin[3].Auto()
		} else {
			f.mStart, f.mEnd, f.autoStart, f.autoEnd = ml, mr, k.S.Margin[3].Auto(), k.S.Margin[1].Auto()
			f.cStart, f.cEnd, f.cAuto = mt, mb, k.S.Margin[0].Auto() && k.S.Margin[2].Auto()
		}
		mainAvail := cw
		if column {
			mainAvail = ch
		}
		switch {
		case !k.S.Basis.Auto() && (k.S.Basis.U == Px || mainAvail >= 0):
			f.base = k.S.Basis.resolve(mainAvail, 0)
		case column && !k.S.Height.Auto() && (k.S.Height.U == Px || ch >= 0):
			f.base = k.S.Height.resolve(ch, 0)
		case !column && !k.S.Width.Auto():
			f.base = k.S.Width.resolve(cw, 0)
		case column:
			// Content height at the item's cross size.
			k.layout(f.crossSizeFor(k, cw), -1, cw, -1)
			f.base = k.H
		default:
			if k.Replaced {
				f.base = k.replacedWidth(cw)
			} else {
				f.base = k.maxContent()
			}
		}
		minL, maxL := k.S.MinWidth, k.S.MaxWidth
		if column {
			minL, maxL = k.S.MinHeight, k.S.MaxHeight
		}
		f.maxMain = math.Inf(1)
		if !maxL.Auto() {
			f.maxMain = maxL.resolve(mainAvail, math.Inf(1))
		}
		switch {
		case !minL.Auto():
			f.minMain = minL.resolve(mainAvail, 0)
		case k.S.Overflow:
			f.minMain = 0
		case column:
			if !k.laid {
				k.layout(f.crossSizeFor(k, cw), -1, cw, -1)
			}
			f.minMain = math.Min(k.H, f.base)
			if k.S.Basis.Auto() && k.S.Height.Auto() {
				f.minMain = k.H
			}
		default:
			if k.Replaced {
				f.minMain = math.Min(f.base, k.replacedWidth(cw))
			} else {
				f.minMain = math.Min(k.minContent(), math.Max(f.base, k.minContent()))
				if !k.S.Width.Auto() {
					f.minMain = math.Min(f.minMain, k.S.Width.resolve(cw, 0))
				}
			}
		}
		f.hyp = math.Max(f.minMain, math.Min(f.maxMain, f.base))
		sum += f.hyp + f.mStart + f.mEnd
		fi[i] = f
	}
	if n.S.Wrap && !column && len(fi) > 1 {
		start, used, y := 0, 0., 0.
		line := func(end int) {
			kids, wrap := n.Kids, n.S.Wrap
			n.Kids, n.S.Wrap = items[start:end], false
			height := n.layoutFlex(cw, -1, cbH)
			for _, k := range n.Kids {
				k.ry += y
			}
			n.Kids, n.S.Wrap = kids, wrap
			start, used, y = end, 0, y+height+D(n.S.RowGap)
		}
		for j, f := range fi {
			w := f.hyp + f.mStart + f.mEnd
			if j > start && used+gap+w > cw {
				line(j)
			}
			if j > start {
				used += gap
			}
			used += w
		}
		if start > 0 {
			line(len(fi))
			return y - D(n.S.RowGap)
		}
	}
	if len(fi) > 1 {
		sum += gap * float64(len(fi)-1)
	}
	mainSize := cw
	if column {
		mainSize = ch
		if ch < 0 {
			mainSize = clampLen(sum+n.padY(), n.S.MinHeight, n.S.MaxHeight, cbH) - n.padY()
		}
	}
	free := mainSize - sum
	for _, f := range fi {
		f.main = f.hyp
	}
	if free > 0 {
		grow := 0.0
		for _, f := range fi {
			grow += f.n.S.Grow
		}
		if grow > 0 {
			left := free
			for _, f := range fi {
				if f.n.S.Grow == 0 {
					continue
				}
				share := LU(free * f.n.S.Grow / grow)
				f.main = math.Min(f.maxMain, f.hyp+share)
				left -= f.main - f.hyp
			}
			free = left
		}
	} else if free < 0 {
		shrinkItems(fi, free, column)
		free = 0
	}
	// Auto margins on the main axis take the free space; then justify-content.
	autos := 0
	for _, f := range fi {
		if f.autoStart {
			autos++
		}
		if f.autoEnd {
			autos++
		}
	}
	offset, between := 0.0, 0.0
	if autos > 0 && free > 0 {
		each := LU(free / float64(autos))
		rem := free - each*float64(autos)
		for _, f := range fi {
			if f.autoStart {
				f.mStart = each + rem
				rem = 0
			}
			if f.autoEnd {
				f.mEnd = each + rem
				rem = 0
			}
		}
		free = 0
	}
	if center {
		offset = LU(free / 2)
	} else if free > 0 {
		switch n.S.Justify {
		case JustifyCenter:
			offset = LU(free / 2)
		case JustifyEnd:
			offset = free
		case JustifySpaceBetween:
			if len(fi) > 1 {
				between = LU(free / float64(len(fi)-1))
			}
		}
	}
	// Cross sizes.
	crossAvail := ch
	if column {
		crossAvail = cw
	}
	align := func(k *Node) Align {
		if center {
			return AlignCenter
		}
		a := k.S.AlignSelf
		if a == AlignNormal {
			a = n.S.AlignItems
		}
		if a == AlignNormal {
			a = AlignStretch
		}
		return a
	}
	for _, f := range fi {
		k := f.n
		stretch := align(k) == AlignStretch && !f.cAuto
		if column {
			w := f.crossSizeFor(k, cw)
			if !stretch && k.S.Width.Auto() && !k.Replaced {
				w = clampLen(k.shrinkToFit(cw-f.cStart-f.cEnd), k.S.MinWidth, k.S.MaxWidth, cw)
			}
			k.layout(w, f.main, cw, mainSize)
			f.cross = k.W
		} else {
			hh := -1.0
			if !k.S.Height.Auto() {
				hh = k.S.Height.resolve(ch, -1)
			} else if stretch && ch >= 0 {
				hh = ch - f.cStart - f.cEnd
			}
			k.layout(f.main, hh, cw, ch)
			f.cross = k.H
		}
	}
	lineCross := crossAvail
	if lineCross < 0 {
		lineCross = 0
		for _, f := range fi {
			lineCross = math.Max(lineCross, f.cross+f.cStart+f.cEnd)
		}
		// A single auto-height flex line is constrained before cross-axis
		// alignment. Otherwise min-height leaves centered children at the top.
		if !column {
			lineCross = max(0, clampLen(lineCross+n.padY(), n.S.MinHeight, n.S.MaxHeight, cbH)-n.padY())
			for _, f := range fi {
				k := f.n
				if align(k) == AlignStretch && !f.cAuto && k.S.Height.Auto() && f.cross+f.cStart+f.cEnd < lineCross {
					k.layout(f.main, lineCross-f.cStart-f.cEnd, cw, -1)
					f.cross = k.H
				}
			}
		}
	}
	maxBase := 0.0
	for _, f := range fi {
		if !column && align(f.n) == AlignBaseline {
			maxBase = math.Max(maxBase, f.cStart+itemBaseline(f.n))
		}
	}
	pos := offset
	for i, f := range fi {
		k := f.n
		pos += f.mStart
		var c float64
		free := lineCross - f.cross - f.cStart - f.cEnd
		switch {
		case f.cAuto:
			c = f.cStart + math.Max(0, LU(free/2))
		case align(k) == AlignCenter:
			c = f.cStart + LU(free/2)
		case align(k) == AlignEnd:
			c = f.cStart + free
		case align(k) == AlignBaseline && !column:
			c = maxBase - itemBaseline(k)
		default:
			c = f.cStart
		}
		k.relTo = n
		if column {
			k.rx, k.ry = pl+c, pt+pos
		} else {
			k.rx, k.ry = pl+pos, pt+c
		}
		if n.baseline < 0 && k.baseline >= 0 {
			n.baseline = k.ry + k.baseline
		}
		pos += f.main + f.mEnd
		if i < len(fi)-1 {
			pos += gap + between
		}
	}
	if column {
		return mainSize
	}
	return lineCross
}

func itemBaseline(k *Node) float64 {
	if k.baseline >= 0 {
		return k.baseline
	}
	return k.H
}

// crossSizeFor gives a column item's width: its width, or the container's content width.
type flexItem struct {
	n                  *Node
	base, hyp, main    float64
	scale, violation   float64
	minMain, maxMain   float64
	mStart, mEnd       float64 // main-axis margins
	autoStart, autoEnd bool
	cStart, cEnd       float64 // cross-axis margins
	cAuto              bool
	cross              float64
}

func (f *flexItem) crossSizeFor(k *Node, cw float64) float64 {
	if k.Replaced {
		return k.replacedWidth(cw)
	}
	if !k.S.Width.Auto() {
		return k.S.Width.resolve(cw, 0)
	}
	if f.cAuto {
		return clampLen(k.shrinkToFit(cw), k.S.MinWidth, k.S.MaxWidth, cw)
	}
	return cw - f.cStart - f.cEnd
}

func layoutAbsolute(n *Node) {
	cb := n.Parent
	for cb.Parent != nil && (n.S.Fixed || cb.S.Position == Static) {
		cb = cb.Parent
	}
	_, r, _, l := cb.pad()
	cbW := cb.W - l - r + D(cb.S.Padding[1]) + D(cb.S.Padding[3]) // padding box
	cbH := cb.H - D(cb.S.Border[0]) - D(cb.S.Border[2])
	left := n.S.Left.resolve(cbW, math.NaN())
	right := n.S.Right.resolve(cbW, math.NaN())
	avail := cbW
	if !math.IsNaN(left) {
		avail -= left
	}
	if !math.IsNaN(right) {
		avail -= right
	}
	w := n.S.Width.resolve(cbW, -1)
	if w < 0 {
		if !math.IsNaN(left) && !math.IsNaN(right) {
			w = avail
		} else {
			w = n.shrinkToFit(avail)
		}
	}
	w = clampLen(w, n.S.MinWidth, n.S.MaxWidth, cbW)
	height := -1.
	if n.S.Height.Auto() && !n.S.Top.Auto() && !n.S.Bottom.Auto() {
		height = max(0, cbH-n.S.Top.resolve(cbH, 0)-n.S.Bottom.resolve(cbH, 0))
	}
	n.layout(w, height, cbW, cbH)
	n.H = clampLen(n.H, n.S.MinHeight, n.S.MaxHeight, cbH)
	ox := cb.X + D(cb.S.Border[3])
	oy := cb.Y + D(cb.S.Border[0])
	var x, y float64
	if !math.IsNaN(left) {
		x = left
	} else if !math.IsNaN(right) {
		x = cbW - right - n.W
	}
	top := n.S.Top.resolve(cbH, math.NaN())
	bottom := n.S.Bottom.resolve(cbH, math.NaN())
	if !math.IsNaN(top) {
		y = top
	} else if !math.IsNaN(bottom) {
		y = cbH - bottom - n.H
	}
	y -= D(n.S.BottomPlus)
	n.relTo = nil
	n.rx, n.ry = x, y
	finish(n, ox, oy)
}
