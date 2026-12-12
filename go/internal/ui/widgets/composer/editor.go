//go:build darwin && skia

package composer

import (
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

// Offsets are UTF-8 byte boundaries. Only the IME and browser oracle use UTF-16.
type snapshot struct {
	value         string
	anchor, caret int
}

func (s snapshot) selection() (int, int) { return min(s.anchor, s.caret), max(s.anchor, s.caret) }

type line struct{ start, end int }
type editor struct {
	snapshot
	chat                                       *state.Chat
	undo, redo                                 []snapshot
	typing, dragging, reveal, hidden, disabled bool
	composition                                *snapshot
	hint, measured                             string
	lines                                      []line
	width, lh, scroll, goal                    float64
	node                                       *ui.Node
	wake                                       func()
}

func (e *editor) sync() {
	if v := e.chat.Composer.Text; v != e.value {
		e.snapshot = snapshot{v, len(v), len(v)}
		e.composition = nil
		e.undo = nil
		e.redo = nil
		e.scroll = 0
		e.changed()
	}
}

func (e *editor) changed() {
	e.typing = false
	e.goal = -1
	e.hidden = false
	e.reveal = true
	if e.wake != nil {
		e.wake()
	}
}

func clean(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func (e *editor) insert(s string, typing bool) {
	a, b := e.selection()
	s = clean(s)
	if a == b && s == "" {
		return
	}
	if !typing || !e.typing || a != b {
		e.undo = append(e.undo, e.snapshot)
		if len(e.undo) > 200 {
			e.undo[0] = snapshot{}
			e.undo = e.undo[1:]
		}
	}
	e.redo = nil
	e.snapshot = snapshot{e.value[:a] + s + e.value[b:], a + len(s), a + len(s)}
	e.chat.Composer.Edit(e.chat.State, e.value)
	e.changed()
	e.typing = typing
}

func (e *editor) history(from, to *[]snapshot) {
	if n := len(*from); n > 0 {
		*to = append(*to, e.snapshot)
		e.snapshot = (*from)[n-1]
		*from = (*from)[:n-1]
		e.chat.Composer.Edit(e.chat.State, e.value)
		e.changed()
	}
}

// Compose replaces the marked text in place. A commit creates one undo step.
func (w *Widget) Compose(text string, commit bool) {
	e := &w.ed
	if e.disabled {
		return
	}
	if e.composition == nil {
		before := e.snapshot
		e.composition = &before
	}
	e.snapshot = *e.composition
	if text == "" {
		e.composition = nil
		e.chat.Composer.Edit(e.chat.State, e.value)
		e.changed()
		return
	}
	if commit {
		e.composition = nil
		e.insert(text, false)
		return
	}
	a, b := e.selection()
	e.snapshot = snapshot{e.value[:a] + text + e.value[b:], a + len(text), a + len(text)}
	e.chat.Composer.Edit(e.chat.State, e.value)
	e.changed()
}

func (e *editor) row(pos int) int {
	return max(0, sort.Search(len(e.lines), func(i int) bool { return e.lines[i].start > pos })-1)
}

func (e *editor) current() line {
	if len(e.lines) == 0 || e.measured != e.value {
		return line{strings.LastIndex(e.value[:e.caret], "\n") + 1, e.caret + len(strings.SplitN(e.value[e.caret:], "\n", 2)[0])}
	}
	return e.lines[e.row(e.caret)]
}

func (e *editor) nearest(i int, x float64) int {
	if len(e.lines) == 0 || e.value != e.measured {
		return len(e.value)
	}
	l := e.lines[max(0, min(i, len(e.lines)-1))]
	prev := 0.
	at := l.start
	for _, g := range gfx.Segments(e.value[l.start:l.end], true) {
		next := e.node.S.TextWidth(e.value[l.start : at+len(g)])
		if x < (prev+next)/2 {
			break
		}
		at += len(g)
		prev = next
	}
	return at
}

func word(s string, i, dir int) int {
	inWord := false
	for i > 0 && dir < 0 || i < len(s) && dir > 0 {
		var r rune
		var n int
		if dir < 0 {
			r, n = utf8.DecodeLastRuneInString(s[:i])
		} else {
			r, n = utf8.DecodeRuneInString(s[i:])
		}
		is := unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '_'
		if !is && inWord {
			break
		}
		inWord = is
		i += dir * n
	}
	return i
}

func (e *editor) motion(cmd string, extend bool) {
	a, b := e.selection()
	p := e.caret
	l := e.current()
	del := strings.HasPrefix(cmd, "delete")
	goal := -1.
	switch {
	case del && a != b:
	case cmd == "moveToLeftEndOfLine" || cmd == "deleteToBeginningOfLine":
		p = l.start
	case cmd == "moveToRightEndOfLine" || cmd == "deleteToEndOfLine":
		p = l.end
		if del && p == e.caret && p < len(e.value) && e.value[p] == '\n' {
			p++
		}
	case cmd == "moveToBeginningOfDocument":
		p = 0
	case cmd == "moveToEndOfDocument":
		p = len(e.value)
	case cmd == "moveWordLeft" || cmd == "deleteWordBackward":
		p = word(e.value, p, -1)
	case cmd == "moveWordRight" || cmd == "deleteWordForward":
		p = word(e.value, p, 1)
	case cmd == "moveLeft" || cmd == "deleteBackward":
		if !extend && a != b {
			p = a
		} else if p > 0 {
			g := gfx.Segments(e.value[:p], true)
			p -= len(g[len(g)-1])
		}
	case cmd == "moveRight" || cmd == "deleteForward":
		if !extend && a != b {
			p = b
		} else if p < len(e.value) {
			p += len(gfx.Segments(e.value[p:], true)[0])
		}
	case cmd == "up" || cmd == "down":
		if e.node == nil {
			return
		}
		goal = e.goal
		if goal < 0 {
			goal = e.node.S.TextWidth(e.value[l.start:p])
		}
		row := e.row(p) + 1
		if cmd == "up" {
			row -= 2
		}
		if row < 0 {
			p = 0
		} else if row >= len(e.lines) {
			p = len(e.value)
		} else {
			p = e.nearest(row, goal)
		}
	default:
		return
	}
	if del {
		if a == b {
			e.caret = p
		}
		e.insert("", false)
		return
	}
	e.caret = p
	if !extend {
		e.anchor = p
	}
	e.changed()
	e.goal = goal
}

var names = map[string]string{"left": "ArrowLeft", "right": "ArrowRight", "up": "ArrowUp", "down": "ArrowDown", "enter": "Enter", "escape": "Escape", "tab": "Tab"}
var moves = map[string]string{"left": "moveLeft", "right": "moveRight", "home": "moveToLeftEndOfLine", "end": "moveToRightEndOfLine", "backspace": "deleteBackward", "delete": "deleteForward", "up": "up", "down": "down"}

func (e *editor) key(k term.KeyEvent) bool {
	if k.Kind == term.KeyRelease {
		return false
	}
	if e.composition != nil {
		if k.Key != "enter" && k.Text != "" {
			e.snapshot = *e.composition
			e.composition = nil
			e.insert(k.Text, false)
		}
		return true
	}
	if k.Key == "v" && k.Mods.Super && !k.Mods.Alt {
		if k.Kind == term.KeyPress {
			e.pasteClipboard()
		}
		return true
	}
	a, b := e.selection()
	m := k.Mods
	key := names[k.Key]
	if key == "" {
		key = k.Key
	}
	if e.chat.Handle(state.Key{Key: key, Ctrl: m.Ctrl, Meta: m.Super, Alt: m.Alt, Shift: m.Shift, Selection: e.value[a:b]}) {
		e.sync()
		if e.node != nil && (key == "ArrowUp" || key == "ArrowDown" || key == "ArrowLeft" || key == "ArrowRight") {
			e.scrollMenu()
		}
		return true
	}
	cmd := moves[k.Key]
	if commands := pixel.EditingCommands(k); len(commands) > 0 {
		cmd = strings.TrimSuffix(commands[0], "AndModifySelection")
	}
	switch cmd {
	case "selectAll":
		e.anchor = 0
		e.caret = len(e.value)
		e.changed()
	case "undo":
		e.history(&e.undo, &e.redo)
	case "redo":
		e.history(&e.redo, &e.undo)
	case "Cut", "Copy":
		if a != b {
			e.chat.Copy(e.value[a:b], "")
			if cmd == "Cut" {
				e.insert("", false)
			}
		}
	case "":
		if k.Key == "enter" && m.Shift {
			e.insert("\n", false)
		} else if k.Key == "tab" {
			return false
		} else if k.Text != "" && !m.Ctrl && !m.Super && (!m.Alt || k.Key == "unknown") {
			e.insert(k.Text, true)
		} else {
			return false
		}
	default:
		e.motion(cmd, m.Shift)
	}
	return true
}

func (e *editor) scrollMenu() {
	v := e.chat.Composer.View(e.chat.State)
	if !v.Open || v.Active < 0 {
		return
	}
	for n := e.node; n != nil; n = n.Parent {
		if n.Cls != "composer-wrap" {
			continue
		}
		n.Walk(func(k *node) {
			if k.Tag == "button" && k.Key == v.Entries[v.Active].Key {
				k.ScrollIntoView()
			}
		})
		return
	}
}

func (e *editor) Handle(ev *ui.Event) {
	if e.disabled {
		return
	}
	switch ev.Type {
	case "blur":
		e.dragging = false
		e.typing = false
	case "focus":
		e.changed()
	}
	switch k := ev.Input.(type) {
	case term.PasteEvent:
		if e.composition != nil {
			e.snapshot = *e.composition
			e.composition = nil
		}
		e.insert(k.Text, false)
		ev.PreventDefault = true
	case term.KeyEvent:
		ev.PreventDefault = e.key(k)
	case term.WheelEvent:
		if e.node != nil {
			dy := k.DeltaY * layout.Zoom
			if !k.Precise && dy != 0 {
				dy = math.Copysign(pixel.WheelDetentPx*layout.Zoom, dy)
			}
			prev := e.scroll
			e.scroll = max(0, min(e.scroll+dy, e.maxScroll(e.node)))
			ev.PreventDefault = prev != e.scroll
		}
	case term.MouseEvent:
		if ev.Type == "mouseup" {
			e.dragging = false
		}
		if ev.Type == "mousedown" && k.Button == term.ButtonLeft {
			e.dragging = true
		}
		if e.dragging && e.node != nil && e.lh > 0 {
			e.caret = e.nearest(int(math.Floor((float64(k.Y)-e.node.Y-e.node.S.Padding[0]*layout.Zoom+e.scroll)/e.lh)), float64(k.X)-e.node.X)
			if ev.Type == "mousedown" && !k.Mods.Shift {
				e.anchor = e.caret
			}
			e.changed()
		}
	}
}

func (e *editor) maxScroll(n *ui.Node) float64 {
	return max(0, float64(len(e.lines))*e.lh+(n.S.Padding[0]+n.S.Padding[2])*layout.Zoom-n.H)
}

// AutoHeight wraps at ICU line boundaries, falling back to grapheme breaks for long tokens.
func (e *editor) AutoHeight(n *ui.Node, width float64) float64 {
	e.node = n
	lh := layout.LU(layout.LURound(n.S.FontSize*layout.Zoom) * n.S.LineHeight)
	if e.measured != e.value || e.width != width || e.lh != lh || e.lines == nil {
		e.reveal = true
		e.width = width
		e.measured = e.value
		e.lh = lh
		e.lines = e.lines[:0]
		start := 0
		for paragraph := range strings.SplitSeq(e.value, "\n") {
			end := start + len(paragraph)
			at := start
			emit := func() { e.lines = append(e.lines, line{start, at}); start = at }
			for _, part := range gfx.Segments(paragraph, false) {
				next := at + len(part)
				fits := func(last int) bool { return n.S.TextWidth(strings.TrimRight(e.value[start:last], " ")) <= width }
				if at > start && !fits(next) {
					emit()
				}
				if fits(next) {
					at = next
					continue
				}
				for _, g := range gfx.Segments(part, true) {
					if at > start && !fits(at+len(g)) {
						emit()
					}
					at += len(g)
				}
			}
			e.lines = append(e.lines, line{start, end})
			start = end + 1
		}
	}
	return math.Round(float64(len(e.lines))*lh/layout.Zoom+n.S.Padding[0]+n.S.Padding[2]) * layout.Zoom
}

func (e *editor) PaintText(c paint.Canvas, n *ui.Node, draw func(string, float64, float64, css.Color)) {
	z := layout.Zoom
	x := n.X + n.S.Padding[3]*z
	a, d := n.S.FontMetrics()
	base := math.Floor((e.lh-a-d)/2) + a
	row := e.row(e.caret)
	if e.reveal {
		y := float64(row) * e.lh
		e.scroll = min(e.scroll, y)
		e.scroll = max(e.scroll, y+e.lh-n.H+(n.S.Padding[0]+n.S.Padding[2])*z)
		e.reveal = false
	}
	e.scroll = min(e.maxScroll(n), e.scroll)
	top := n.Y + n.S.Padding[0]*z - e.scroll
	if e.value == "" {
		draw(e.hint, x, math.Round(top)+base, n.S.Placeholder)
	}
	lo, hi := e.selection()
	first := max(0, int(e.scroll/e.lh)-1)
	for i := first; i < len(e.lines); i++ {
		l := e.lines[i]
		y := math.Round(top + float64(i)*e.lh)
		if y >= n.Y+n.H {
			break
		}
		px := func(at int) float64 { return x + n.S.TextWidth(e.value[l.start:max(l.start, min(l.end, at))]) }
		rect := func(left, right, y, h float64, color css.Color) {
			c.FillRRect(gfx.Rect{float32(math.Round(left)), float32(y), float32(math.Round(right) - math.Round(left)), float32(h)}, gfx.Radii{}, gfx.Color(color.Float32()), false)
		}
		if lo <= l.end && hi > l.start {
			end := px(hi)
			if hi > l.end && l.end < len(e.value) && e.value[l.end] == '\n' {
				end += n.S.TextWidth(" ")
			}
			rect(px(lo), end, y, e.lh, n.S.Selection)
		}
		if e.composition != nil {
			start, _ := e.composition.selection()
			rect(px(start), px(e.caret), y+base+1, z, n.S.Color)
		}
		if l.end > l.start {
			draw(e.value[l.start:l.end], x, y+base, n.S.Color)
		}
		if n.Focus && !e.disabled && !e.hidden && lo == hi && i == row {
			left := px(e.caret)
			rect(left, left+z, y+base-a, a+d, n.S.Color)
		}
	}
}
