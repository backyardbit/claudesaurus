//go:build darwin && skia

// Package ui retains a widget tree across frames. Input, component updates and
// painting belong to the page event loop.
package ui

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
)

type Node = layout.Node
type Event = layout.Event

func El(tag, cls string, kids ...*Node) *Node { return layout.El(tag, cls, kids...) }

func Text(s string) *Node { return layout.Text(s) }

// Reconcile preserves the node identity used by focus, scroll, selection and transitions.
func Reconcile(old, next *Node) *Node {
	if old == nil || old == next || next == nil || old.Key != next.Key || old.Tag != next.Tag {
		return next
	}
	old.Kids = old.Children()
	next.Kids = next.Children()
	keyed := map[string]*Node{}
	for _, child := range old.Kids {
		if child.Key != "" {
			keyed[child.Key] = child
		}
	}
	for i, k := range next.Kids {
		var prev *Node
		if k.Key != "" {
			prev = keyed[k.Key]
		} else if i < len(old.Kids) {
			prev = old.Kids[i]
			if prev.Tag == "anon" {
				prev = prev.Kids[0]
			}
		}
		next.Kids[i] = Reconcile(prev, k)
		next.Kids[i].Parent = old
	}
	old.Attr, old.Inline, old.Cls = next.Attr, next.Inline, next.Cls
	old.Handler, old.Capture, old.Editor = next.Handler, next.Capture, next.Editor
	old.BeforeScroll = next.BeforeScroll
	old.Content, old.Replaced, old.Aspect, old.IW, old.IH = next.Content, next.Replaced, next.Aspect, next.IW, next.IH
	old.Text, old.Kids = next.Text, next.Kids
	return old
}

type point struct {
	node   *Node
	offset int
}

type Input struct {
	Focused, hover, down   *Node
	anchor, end            point
	Scale                  float64
	remainderX, remainderY float64
	Copy, Cursor           func(string)
	cursor                 string
}

func contains(x, y int, left, top, width, height float64) bool {
	return x >= int(math.Round(left)) && x < int(math.Round(left+width)) && y >= int(math.Round(top)) && y < int(math.Round(top+height))
}

// Hit follows paint's deferred positive-z layers, retaining the last hit in each layer.
func Hit(root *Node, x, y int) *Node {
	var hit *Node
	highest := -1
	var walk func(*Node, int)
	walk = func(n *Node, z int) {
		if n.S.Display == layout.None || n.S.Visibility == "hidden" {
			return
		}
		if n.S.Position == layout.Absolute {
			z = max(z, n.S.ZIndex)
		}
		inside := contains(x, y, n.X, n.Y, n.W, n.H)
		if inside && len(n.Slices) > 1 {
			inside = false
			for _, f := range n.Slices {
				if contains(x, y, n.X+f.X, n.Y+f.Y, f.W, f.H) {
					inside = true
					break
				}
			}
		}
		if !inside && n.S.Overflow {
			return
		}
		for _, f := range n.Frags {
			if contains(x, y, f.X, f.Y, f.W, f.H) {
				inside = true
				break
			}
		}
		if inside && z >= highest && n.S.PointerEvents != "none" {
			hit, highest = n, z
			if strings.HasPrefix(n.Tag, "::") {
				hit = n.Parent
			}
		}
		for _, c := range n.Kids {
			walk(c, z)
		}
	}
	walk(root, 0)
	return hit
}

func ancestors(n *Node) []*Node {
	var path []*Node
	for ; n != nil; n = n.Parent {
		path = append(path, n)
	}
	return path
}

func dispatch(n *Node, kind string, input term.Event) bool {
	if n == nil {
		return false
	}
	e := &Event{Type: kind, Input: input, Target: n}
	path := ancestors(n)
	for _, p := range slices.Backward(path) {
		if p.Capture != nil && !e.Stopped {
			e.Current = p
			p.Capture(e)
		}
	}
	for _, p := range path {
		if p.Handler != nil && !e.Stopped {
			e.Current = p
			p.Handler(e)
		}
	}
	if !e.PreventDefault && n.Editor != nil {
		e.Current = n
		n.Editor.Handle(e)
	}
	return e.PreventDefault
}

func disabled(n *Node) bool { _, ok := n.Attr["disabled"]; return ok }

func focusable(n *Node) bool {
	_, tab := n.Attr["tabindex"]
	return !disabled(n) && (tab || n.Editor != nil || n.Tag == "button" || n.Tag == "textarea" || n.Tag == "input" || n.Tag == "a" && n.Attr["href"] != "")
}

func (i *Input) Focus(n *Node, keyboard bool) {
	if i.Focused == n {
		if n != nil {
			n.FocusVisible = keyboard
		}
		return
	}
	if f := i.Focused; f != nil {
		f.Focus = false
		f.FocusVisible = false
		for _, p := range ancestors(f) {
			p.FocusWithin = false
		}
		dispatch(f, "blur", nil)
	}
	i.Focused = n
	if n != nil {
		n.Focus = true
		n.FocusVisible = keyboard || n.Editor != nil
		for _, p := range ancestors(n) {
			p.FocusWithin = true
		}
		n.ScrollIntoView()
		dispatch(n, "focus", nil)
	}
}

func (i *Input) tab(root *Node, back bool) {
	var list []*Node
	rank := func(n *Node) int {
		v, _ := strconv.Atoi(n.Attr["tabindex"])
		if v == 0 {
			return math.MaxInt
		}
		return v
	}
	root.Walk(func(n *Node) {
		if !focusable(n) || rank(n) < 0 {
			return
		}
		for p := n; p != nil; p = p.Parent {
			if p.S.Display == layout.None || p.S.Visibility == "hidden" {
				return
			}
		}
		list = append(list, n)
	})
	if len(list) == 0 {
		return
	}
	slices.SortStableFunc(list, func(a, b *Node) int { return rank(a) - rank(b) })
	idx := slices.Index(list, i.Focused)
	if back {
		idx = max(0, idx) - 1
	} else {
		idx++
	}
	i.Focus(list[(idx+len(list))%len(list)], true)
}

func (i *Input) wheel(root *Node, e term.WheelEvent) bool {
	n := Hit(root, e.X, e.Y)
	if dispatch(n, "wheel", e) {
		return true
	}
	scale := i.Scale
	if scale <= 0 {
		scale = 1
	}
	delta := func(d float64, rem *float64) float64 {
		if !e.Precise {
			if d == 0 {
				return 0
			}
			return math.Copysign(scale*pixel.WheelDetentPx, d)
		}
		// Precise input already includes the trackpad's momentum tail.
		*rem += d / scale
		whole := math.Trunc(*rem)
		*rem -= whole
		return whole * scale
	}
	dx, dy := delta(e.DeltaX, &i.remainderX), delta(e.DeltaY, &i.remainderY)
	if e.Mods.Shift && dx == 0 {
		dx, dy = dy, 0
	}
	for ; n != nil; n = n.Parent {
		if n.ScrollBy(dx, dy) {
			dispatch(n, "scroll", e)
			return true
		}
	}
	return false
}

func (i *Input) Handle(root *Node, input term.Event) bool {
	switch e := input.(type) {
	case term.WheelEvent:
		return i.wheel(root, e)
	case term.MouseEvent:
		n := Hit(root, e.X, e.Y)
		changed := n != i.hover
		if changed {
			for _, p := range ancestors(i.hover) {
				p.Hover = false
			}
			for _, p := range ancestors(n) {
				p.Hover = true
			}
			i.hover = n
		}
		shape := "default"
		if n != nil {
			shape = n.S.Cursor
			if shape == "" && n.IsText && n.S.UserSelect != "none" {
				shape = "text"
			}
			if shape != "pointer" {
				shape = pixel.CursorShape(shape)
			}
		}
		if shape != i.cursor && i.Cursor != nil {
			i.Cursor(shape)
			i.cursor = shape
		}
		prevented := dispatch(n, "mouse"+e.Kind.String(), e)
		if prevented && e.Kind != term.MouseUp {
			return true
		}
		switch e.Kind {
		case term.MouseDown:
			if e.Button != term.ButtonLeft {
				return changed
			}
			i.down = n
			var focus *Node
			for _, p := range ancestors(n) {
				if disabled(p) {
					i.down = nil
					return changed
				}
				if focus == nil && focusable(p) {
					focus = p
				}
			}
			for _, p := range ancestors(n) {
				p.Active = true
			}
			i.Focus(focus, false)
			i.anchor = point{}
			if n != nil && n.IsText && n.S.UserSelect != "none" {
				i.anchor = nearest(root, e.X, e.Y)
			}
			i.end = i.anchor
		case term.MouseMove:
			if i.down != nil && i.anchor.node != nil {
				i.end = nearest(root, e.X, e.Y)
				return true
			}
			return changed || n != nil && n.Handler != nil
		case term.MouseUp:
			for _, p := range ancestors(i.down) {
				p.Active = false
			}
			if !prevented && i.down == n && i.anchor == i.end {
				dispatch(n, "click", e)
			}
			i.down = nil
		}
		return true
	case term.KeyEvent:
		target := i.Focused
		if target == nil {
			target = root
		}
		if dispatch(target, "key"+e.Kind.String(), e) || e.Kind == term.KeyRelease {
			return true
		}
		switch {
		case e.Key == "tab":
			i.tab(root, e.Mods.Shift)
		case e.Key == "c" && (e.Mods.Super || e.Mods.Ctrl) && i.Copy != nil:
			if s := i.Selection(root); s != "" {
				i.Copy(s)
			}
		case (e.Key == "enter" || e.Key == " ") && target.Tag == "button":
			dispatch(target, "click", e)
		}
		return true
	case term.PasteEvent:
		dispatch(i.Focused, "paste", e)
		return true
	}
	return false
}

func nearest(root *Node, x, y int) point {
	best := math.Inf(1)
	var result point
	var run layout.Frag
	root.Walk(func(n *Node) {
		if n.S.UserSelect == "none" || n.S.Visibility == "hidden" {
			return
		}
		start := 0
		for _, f := range n.Frags {
			dx := max(0, f.X-float64(x), float64(x)-f.X-f.W)
			dy := max(0, f.Y-float64(y), float64(y)-f.Y-f.H)
			if d := dx + dy*1000; d < best {
				best = d
				result = point{n, start}
				run = f
			}
			start += len(f.Text)
		}
	})
	if result.node != nil {
		at := 0
		prev := 0.
		for _, part := range gfx.Segments(run.Text, true) {
			next := result.node.S.TextWidth(run.Text[:at+len(part)])
			if float64(x)-run.X < (prev+next)/2 {
				break
			}
			prev = next
			at += len(part)
		}
		result.offset += at
	}
	return result
}

// Selection marks fragment highlights and serializes in DOM order, preserving
// inline adjacency and separating distinct block formatting contexts.
func (i *Input) Selection(root *Node) string {
	a, b := i.anchor, i.end
	if a == b || a.node == nil || b.node == nil {
		return ""
	}
	var nodes []*Node
	root.Walk(func(n *Node) {
		if len(n.Frags) > 0 && n.S.UserSelect != "none" && n.S.Visibility != "hidden" {
			nodes = append(nodes, n)
		}
	})
	first, last := slices.Index(nodes, a.node), slices.Index(nodes, b.node)
	if first < 0 || last < 0 {
		return ""
	}
	if first > last || first == last && a.offset > b.offset {
		first, last = last, first
		a, b = b, a
	}
	var out strings.Builder
	var block *Node
	for _, n := range nodes[first : last+1] {
		p := n.Parent
		for p != nil && p.S.Display == layout.Inline {
			p = p.Parent
		}
		pos := 0
		for j := range n.Frags {
			f := &n.Frags[j]
			lo, hi := 0, len(f.Text)
			if n == a.node {
				lo = max(lo, a.offset-pos)
			}
			if n == b.node {
				hi = min(hi, b.offset-pos)
			}
			pos += len(f.Text)
			f.SelectedW = 0
			if lo >= hi {
				continue
			}
			if out.Len() > 0 && block != p {
				out.WriteByte('\n')
			} else if j > 0 && out.Len() > 0 {
				out.WriteByte(' ')
			}
			block = p
			out.WriteString(f.Text[lo:hi])
			f.SelectedX = f.X + n.S.TextWidth(f.Text[:lo])
			f.SelectedW = f.X + n.S.TextWidth(f.Text[:hi]) - f.SelectedX
		}
	}
	return out.String()
}
