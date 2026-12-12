//go:build skia && darwin

package layout

import (
	"math"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
)

type itemKind int

const (
	itemText itemKind = iota
	itemOpen
	itemClose
	itemAtomic
	itemBreak
)

// inlineItem is one piece of an inline formatting context, flattened in document order.
type inlineItem struct {
	kind itemKind
	n    *Node
	text string // collapsed text of a text item
}

func (n *Node) inlineItems() []inlineItem {
	var items []inlineItem
	var walk func(p *Node)
	walk = func(p *Node) {
		for _, k := range p.Kids {
			if !k.inFlow() {
				continue
			}
			switch {
			case k.Tag == "br":
				items = append(items, inlineItem{kind: itemBreak, n: k})
			case k.IsText && k.S.Pre:
				for i, part := range strings.Split(k.Text, "\n") {
					if i > 0 {
						items = append(items, inlineItem{kind: itemBreak, n: k})
					}
					part = strings.ReplaceAll(part, "\t", "    ")
					if !k.S.NoWrap && i > 0 {
						rest := strings.TrimLeft(part, " ")
						if rest != part {
							items = append(items, inlineItem{kind: itemText, n: k, text: part[:len(part)-len(rest)]})
							part = rest
						}
					}
					items = append(items, inlineItem{kind: itemText, n: k, text: part})
				}
			case k.IsText:
				items = append(items, inlineItem{kind: itemText, n: k, text: collapse(k.Text)})
			case k.isAtomicInline():
				items = append(items, inlineItem{kind: itemAtomic, n: k})
			default:
				items = append(items, inlineItem{kind: itemOpen, n: k})
				walk(k)
				items = append(items, inlineItem{kind: itemClose, n: k})
			}
		}
	}
	walk(n)
	// Collapse spaces across item boundaries and at the start of the content.
	space := true
	for i := range items {
		switch items[i].kind {
		case itemText:
			t := items[i].text
			if space && !items[i].n.S.Pre {
				t = strings.TrimLeft(t, " ")
			}
			items[i].text = t
			if t != "" {
				space = strings.HasSuffix(t, " ")
			}
		case itemBreak:
			space = true
		case itemAtomic:
			space = false
		}
	}
	return items
}

func splitWords(t string) []string {
	var out []string
	for _, w := range gfx.Segments(t, false) {
		if w = trimSpaces(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

func trimSpaces(t string) string { return strings.Trim(t, " ") }

func edgeStart(k *Node, cbW float64) float64 {
	_, _, _, ml := k.margins(cbW)
	return ml + D(k.S.Border[3]) + D(k.S.Padding[3])
}

func edgeEnd(k *Node, cbW float64) float64 {
	_, mr, _, _ := k.margins(cbW)
	return mr + D(k.S.Border[1]) + D(k.S.Padding[1])
}

// A details disclosure is an inside marker. Its shape and trailing gap
// truncate independently to LayoutUnits and only indent the first line.
func (n *Node) disclosureWidth() float64 {
	if n.Tag == "summary" && n.Parent != nil && n.Parent.Tag == "details" {
		return D(n.S.FontSize*.66) + D(n.S.FontSize*.2)
	}
	return 0
}

func (n *Node) inlineIntrinsic(min bool) float64 {
	items := n.inlineItems()
	// A nowrap run has no soft break opportunities, even around slashes.
	if min && !(len(items) == 1 && items[0].kind == itemText && items[0].n.S.NoWrap) {
		best := 0.0
		for _, it := range items {
			switch it.kind {
			case itemText:
				for _, w := range splitWords(it.text) {
					best = math.Max(best, LUCeil(it.n.S.TextWidth(w)))
				}
			case itemAtomic:
				best = math.Max(best, it.n.minContent())
			}
		}
		return best
	}
	total, longest := n.disclosureWidth(), 0.0
	for i, it := range items {
		if it.kind == itemBreak {
			longest = max(longest, total)
			total = 0
			continue
		}
		switch it.kind {
		case itemText:
			t := it.text
			if lastText(items, i) {
				t = strings.TrimRight(t, " ")
			}
			if t != "" {
				total += LUCeil(it.n.S.TextWidth(t))
			}
		case itemOpen:
			total += edgeStart(it.n, -1)
		case itemClose:
			total += edgeEnd(it.n, -1)
		case itemAtomic:
			_, r, _, l := it.n.margins(-1)
			total += it.n.maxContent() + r + l
		}
	}
	return max(total, longest)
}

func lastText(items []inlineItem, i int) bool {
	for _, it := range items[i+1:] {
		if it.kind == itemText && it.text != "" || it.kind == itemAtomic {
			return false
		}
	}
	return true
}

// lineItem is an item placed on a line.
type lineItem struct {
	inlineItem
	x, w float64
}

// metricsBox is the vertical extent an inline box (or the root's strut) gives a line.
func strut(s *Style) (above, below, ascent, descent float64) {
	a, d := s.FontMetrics()
	lh := s.linePx()
	half := math.Floor((lh - (a + d)) / 2)
	return a + half, lh - (a + half), a, d
}

// For short plain paragraphs, find the narrowest measure preserving
// the natural line count. Alignment still uses the full content box.
func balancedWidth(words []string, width float64, measure func(string) float64) float64 {
	if len(words) < 2 || len(words) > 128 {
		return width
	}
	count := func(limit float64) int {
		lines, run := 1, ""
		for _, word := range words {
			if measure(strings.TrimRight(run+word, " ")) > limit {
				if run == "" || lines == 6 || measure(strings.TrimRight(word, " ")) > limit {
					return 7
				}
				lines++
				run = ""
			}
			run += word
		}
		return lines
	}
	lines := count(width)
	if lines < 2 || lines > 6 {
		return width
	}
	lo, hi := 0., width
	for hi-lo > 0.5 {
		mid := (lo + hi) / 2
		if count(mid) > lines {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi
}

func (n *Node) layoutInline(cw float64) float64 {
	pt, _, _, pl := n.pad()
	items := n.inlineItems()
	for _, it := range items {
		if it.kind == itemText {
			it.n.Frags = nil // a flex item is laid out more than once
		}
	}
	// Break into lines (greedy, at spaces), unless white-space: nowrap.
	var lines [][]lineItem
	var cur []lineItem
	x := n.disclosureWidth()
	for idx, it := range items {
		switch it.kind {
		case itemBreak:
			if it.n.IsText && (!it.n.S.NoWrap || it.n.Parent.Tag == "code" || n.Tag == "pre") {
				cur = append(cur, lineItem{inlineItem{kind: itemText, n: it.n}, x, 0})
			}
			lines = append(lines, cur)
			cur = nil
			x = 0
		case itemText:
			if it.text == "" {
				continue
			}
			// The final word must leave room for the closing padding and
			// borders of the inline boxes that end with it.
			tail := 0.
			for _, next := range items[idx+1:] {
				if next.kind != itemClose {
					break
				}
				tail += edgeEnd(next.n, cw)
			}
			if it.n.S.NoWrap || x+LUCeil(it.n.S.TextWidth(strings.TrimRight(it.text, " ")))+tail <= cw {
				advance := it.n.S.TextWidth(it.text)
				// Snap the accumulated advance of a preformatted run before rounding
				// outwards: sub-millipixel shaping noise can cross a LayoutUnit.
				if it.n.S.Pre && it.n.S.NoWrap {
					advance = math.Round(advance*1024) / 1024
				}
				w := LUCeil(advance)
				cur = append(cur, lineItem{it, x, w})
				x += w
				continue
			}
			// Word by word.
			words := gfx.Segments(it.text, false)
			limit := cw
			if len(items) == 1 && n.S.Balance && !it.n.S.Pre {
				limit = balancedWidth(words, cw, func(text string) float64 { return LUCeil(it.n.S.TextWidth(text)) })
			}
			if it.n.S.Anywhere {
				var segments []string
				for _, word := range words {
					if it.n.S.TextWidth(word) > cw {
						segments = append(segments, gfx.Segments(word, true)...)
					} else {
						segments = append(segments, word)
					}
				}
				words = segments
			}
			seg := ""
			for j, word := range words {
				if word == "" {
					continue
				}
				try := seg + word
				right := x + LUCeil(it.n.S.TextWidth(strings.TrimRight(try, " ")))
				if j == len(words)-1 {
					right += tail
				}
				if right > limit && (seg != "" || len(cur) > 0) {
					if seg != "" {
						w := LUCeil(it.n.S.TextWidth(seg))
						cur = append(cur, lineItem{inlineItem{itemText, it.n, seg}, x, w})
					}
					lines = append(lines, cur)
					cur, x, seg = nil, 0, ""
					try = word
				}
				seg = try
			}
			if seg != "" {
				w := LUCeil(it.n.S.TextWidth(seg))
				cur = append(cur, lineItem{inlineItem{itemText, it.n, seg}, x, w})
				x += w
			}
		case itemOpen:
			// A style boundary is not a break opportunity. Measure the word
			// spanning adjacent boxes before consuming the preceding space.
			if len(cur) > 0 && !it.n.S.NoWrap && strings.HasSuffix(cur[len(cur)-1].text, " ") {
				width := unbrokenWidth(items[idx:], cw)
				if width <= cw && x+width > cw {
					lines = append(lines, cur)
					cur = nil
					x = 0
				}
			}
			w := edgeStart(it.n, cw)
			cur = append(cur, lineItem{it, x, w})
			x += w
		case itemClose:
			w := edgeEnd(it.n, cw)
			cur = append(cur, lineItem{it, x, w})
			x += w
		case itemAtomic:
			k := it.n
			w := k.shrinkToFit(cw)
			if k.Replaced {
				w = k.replacedWidth(cw)
			}
			k.layout(w, -1, cw, -1)
			_, r, _, l := k.margins(cw)
			cur = append(cur, lineItem{it, x, w + l + r})
			x += w + l + r
		}
	}
	// Closing inline boxes after a final preserved newline belong to the
	// preceding line. They must not create an additional empty line.
	if len(cur) > 0 && len(lines) > 0 && cur[0].kind == itemClose {
		last := len(lines) - 1
		for len(cur) > 0 && cur[0].kind == itemClose {
			end := 0.
			if k := len(lines[last]); k > 0 {
				prev := lines[last][k-1]
				end = prev.x + prev.w
			}
			cur[0].x = end
			lines[last] = append(lines[last], cur[0])
			cur = cur[1:]
		}
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}

	clamped := n.S.Clamp > 0 && len(lines) > n.S.Clamp
	if clamped {
		lines = lines[:n.S.Clamp]
	}
	// Track open inlines across line breaks. Each slice shares the line's
	// baseline but retains the inline's own font metrics and padding.
	var open []*Node
	y := 0.0
	for li, line := range lines {
		var fullWidth, visiblePrefix float64
		if len(line) > 0 && (clamped && li == len(lines)-1 || n.S.Ellipsis && line[len(line)-1].x+line[len(line)-1].w > cw) {
			last := &line[len(line)-1]
			if last.kind == itemText {
				parts := gfx.Segments(last.text, true)
				// Blink reserves the separately shaped ellipsis advance. Joining
				// it to the candidate prefix can kern the final glyph into it.
				marker := last.n.S.TextWidth("…")
				lo, hi := min(1, len(parts)), len(parts)
				for lo < hi {
					mid := (lo + hi + 1) / 2
					if last.x+last.n.S.TextWidth(strings.Join(parts[:mid], ""))+marker <= cw {
						lo = mid
					} else {
						hi = mid - 1
					}
				}
				// Blink keeps the full logical line for range measurement and
				// aligns overflowing right-justified text at the start before clipping.
				fullWidth = last.w
				visiblePrefix = LUCeil(last.n.S.TextWidth(strings.Join(parts[:lo], "")))
				last.text = strings.Join(parts[:lo], "") + "…"
				last.w = LUCeil(last.n.S.TextWidth(last.text))
			}
		}
		// Trailing spaces hang: drop them from the last text on the line.
		width := 0.0
		for i := len(line) - 1; i >= 0; i-- {
			if line[i].kind == itemText {
				if line[i].n.S.Pre {
					break
				}
				t := strings.TrimRight(line[i].text, " ")
				if t != line[i].text {
					line[i].text = t
					line[i].w = LUCeil(line[i].n.S.TextWidth(t))
				}
				break
			}
		}
		for _, it := range line {
			width = math.Max(width, it.x+it.w)
		}
		offset := 0.0
		switch n.S.TextAlign {
		case TextCenter:
			offset = LU((cw - width) / 2)
		case TextRight:
			offset = cw - width
			if fullWidth > 0 {
				offset = 0
			}
		}
		if offset < 0 && n.S.TextAlign != TextRight {
			offset = 0
		}
		// Vertical metrics: the root's strut, each inline box, each atomic inline.
		above, below, _, _ := strut(&n.S)
		for _, k := range open {
			a, b, _, _ := strut(&k.S)
			above, below = max(above, a), max(below, b)
		}
		for _, it := range line {
			switch it.kind {
			case itemOpen:
				a, b, _, _ := strut(&it.n.S)
				above, below = math.Max(above, a), math.Max(below, b)
			case itemAtomic:
				mt, _, mb, _ := it.n.margins(cw)
				base := it.n.H + mt
				if it.n.baseline >= 0 {
					base = it.n.baseline + mt
				}
				above = math.Max(above, base)
				below = math.Max(below, it.n.H+mt+mb-base)
			}
		}
		baseline := y + above
		if li == 0 {
			n.baseline = pt + baseline
		}
		startSlice := func(k *Node, left float64) {
			_, _, a, d := strut(&k.S)
			top := pt + baseline - a - D(k.S.Padding[0]) - D(k.S.Border[0])
			k.Slices = append(k.Slices, InlineRect{left, top, 0, a + d + k.padY()})
		}
		endSlice := func(k *Node, right float64) {
			f := &k.Slices[len(k.Slices)-1]
			f.W = max(0, right-f.X)
			if len(k.Slices) == 1 {
				k.rx, k.ry, k.W, k.H = f.X, f.Y, f.W, f.H
				return
			}
			x, y := min(k.rx, f.X), min(k.ry, f.Y)
			k.W, k.H = max(k.rx+k.W, right)-x, max(k.ry+k.H, f.Y+f.H)-y
			k.rx, k.ry = x, y
		}
		for _, k := range open {
			startSlice(k, pl+offset)
		}
		for index, it := range line {
			gx := pl + offset + it.x
			switch it.kind {
			case itemText:
				_, _, a, d := strut(&it.n.S)
				it.n.relTo = n
				frag := Frag{X: gx, Y: pt + baseline - a, W: it.w, H: a + d, Baseline: pt + baseline, LineTop: pt + y, Text: it.text}
				// Text in a decorated inline paints relative to the snapped
				// border box of its slice, including on continuation lines.
				for i := len(open) - 1; i >= 0; i-- {
					k := open[i]
					if k.S.Background.A > 0 || k.padY() != 0 {
						frag.LineTop = k.Slices[len(k.Slices)-1].Y
						break
					}
				}
				// Hanging spaces in pre-wrap retain their own selectable range.
				if it.n.S.Pre && !it.n.S.NoWrap && li+1 < len(lines) && it.x+it.w == width {
					if t := strings.TrimRight(it.text, " "); t != "" && t != it.text {
						first := frag
						first.Text, first.W = t, LUCeil(it.n.S.TextWidth(t))
						it.n.Frags = append(it.n.Frags, first)
						frag.Text, frag.X, frag.W = it.text[len(t):], gx+first.W, it.w-first.W
					}
				}
				it.n.Frags = append(it.n.Frags, frag)
				if fullWidth > 0 && index == len(line)-1 {
					f := &it.n.Frags[len(it.n.Frags)-1]
					f.UnclippedW, f.PrefixW = fullWidth, visiblePrefix
				}
			case itemOpen:
				k := it.n
				_, _, _, ml := k.margins(cw)
				k.laid, k.relTo, k.Slices = true, n, nil
				open = append(open, k)
				startSlice(k, gx+ml)
			case itemClose:
				k := it.n
				_, mr, _, _ := k.margins(cw)
				endSlice(k, gx+it.w-mr)
				open = open[:len(open)-1]
			case itemAtomic:
				k := it.n
				mt, _, _, ml := k.margins(cw)
				base := k.H + mt
				if k.baseline >= 0 {
					base = k.baseline + mt
				}
				k.relTo = n
				k.rx = gx + ml
				k.ry = pt + baseline - base + mt
			}
		}
		for _, k := range open {
			endSlice(k, pl+offset+width)
		}
		y += above + below
	}
	for _, it := range items {
		if it.kind == itemOpen {
			k := it.n
			for i := range k.Slices {
				k.Slices[i].X -= k.rx
				k.Slices[i].Y -= k.ry
			}
		}
	}
	return y
}

// unbrokenWidth includes padding and borders, even across inline siblings.
func unbrokenWidth(items []inlineItem, cw float64) float64 {
	var w float64
	for _, it := range items {
		switch it.kind {
		case itemText:
			word, _, stop := strings.Cut(it.text, " ")
			w += LUCeil(it.n.S.TextWidth(word))
			if stop {
				return w
			}
		case itemOpen:
			w += edgeStart(it.n, cw)
		case itemClose:
			w += edgeEnd(it.n, cw)
		default:
			return w
		}
	}
	return w
}
