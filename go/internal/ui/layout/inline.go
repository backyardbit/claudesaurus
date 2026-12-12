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

func (n *Node) inlineIntrinsic(min bool) float64 {
	items := n.inlineItems()
	if min {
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
	total, longest := 0.0, 0.0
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
	x := 0.0
	for idx, it := range items {
		switch it.kind {
		case itemBreak:
			if it.n.IsText && !it.n.S.NoWrap {
				cur = append(cur, lineItem{inlineItem{kind: itemText, n: it.n}, x, 0})
			}
			lines = append(lines, cur)
			cur = nil
			x = 0
		case itemText:
			if it.text == "" {
				continue
			}
			if it.n.S.NoWrap || x+LUCeil(it.n.S.TextWidth(strings.TrimRight(it.text, " "))) <= cw {
				w := LUCeil(it.n.S.TextWidth(it.text))
				cur = append(cur, lineItem{it, x, w})
				x += w
				continue
			}
			// Word by word.
			words := gfx.Segments(it.text, false)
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
			for _, word := range words {
				if word == "" {
					continue
				}
				try := seg + word
				if x+LUCeil(it.n.S.TextWidth(strings.TrimRight(try, " "))) > cw && (seg != "" || len(cur) > 0) {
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
	y := 0.0
	for li, line := range lines {
		var fullWidth, visiblePrefix float64
		if len(line) > 0 && (clamped && li == len(lines)-1 || n.S.Ellipsis && line[len(line)-1].x+line[len(line)-1].w > cw) {
			last := &line[len(line)-1]
			if last.kind == itemText {
				parts := gfx.Segments(last.text, true)
				lo, hi := 0, len(parts)
				for lo < hi {
					mid := (lo + hi + 1) / 2
					if last.x+last.n.S.TextWidth(strings.Join(parts[:mid], "")+"…") <= cw {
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
		for _, it := range line {
			switch it.kind {
			case itemOpen:
				a, b, _, _ := strut(&it.n.S)
				above, below = math.Max(above, a), math.Max(below, b)
			case itemAtomic:
				mt, _, mb, _ := it.n.margins(cw)
				base := it.n.H + mt
				if it.n.baseline >= 0 && !it.n.Replaced {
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
		for index, it := range line {
			gx := pl + offset + it.x
			switch it.kind {
			case itemText:
				_, _, a, d := strut(&it.n.S)
				it.n.relTo = n
				it.n.Frags = append(it.n.Frags, Frag{X: gx, Y: pt + baseline - a, W: it.w, H: a + d, Baseline: pt + baseline, LineTop: pt + y, Text: it.text})
				if fullWidth > 0 && index == len(line)-1 {
					f := &it.n.Frags[len(it.n.Frags)-1]
					f.UnclippedW, f.PrefixW = fullWidth, visiblePrefix
				}
			case itemOpen:
				_, _, a, d := strut(&it.n.S)
				_, _, _, ml := it.n.margins(cw)
				k := it.n
				k.relTo = n
				k.rx = gx + ml
				k.ry = pt + baseline - a - D(k.S.Padding[0]) - D(k.S.Border[0])
				k.H = a + d + k.padY()
				k.laid = true
			case itemClose:
				_, mr, _, _ := it.n.margins(cw)
				k := it.n
				k.W = gx + it.w - mr - k.rx
			case itemAtomic:
				k := it.n
				mt, _, _, ml := k.margins(cw)
				base := k.H + mt
				if k.baseline >= 0 && !k.Replaced {
					base = k.baseline + mt
				}
				k.relTo = n
				k.rx = gx + ml
				k.ry = pt + baseline - base + mt
			}
		}
		y += above + below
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
