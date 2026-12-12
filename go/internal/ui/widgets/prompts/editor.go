//go:build darwin && skia

package prompts

import (
	"math"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

type caret struct{ pos, anchor int }
type editor struct {
	*caret
	text, kind, hint string
	set, copy        func(string)
	submit           func()
}

func (v *View) input(id, key, class, kind, hint, value string, set func(string), submit func()) *ui.Node {
	if v.carets == nil {
		v.carets = map[[2]string]*caret{}
	}
	index := [2]string{id, key}
	c := v.carets[index]
	length := len(gfx.Segments(value, true))
	if c == nil {
		c = &caret{length, length}
		v.carets[index] = c
	}
	c.pos, c.anchor = min(c.pos, length), min(c.anchor, length)
	ed := &editor{c, value, kind, hint, set, func(s string) { v.Chat.Copy(s, "") }, submit}
	n := ui.El("input", "question-input"+class)
	n.Attr = map[string]string{"type": kind, "placeholder": hint}
	n.Editor, n.Content = ed, ed
	n.Inline = map[string]string{"display": "block", "height": "calc(1.395rem + 0.8rem + 2px)"}
	return n
}
func (ed *editor) Handle(e *ui.Event) {
	parts := gfx.Segments(ed.text, true)
	lo, hi := min(ed.pos, ed.anchor), max(ed.pos, ed.anchor)
	replace := func(s string) {
		s = strings.NewReplacer("\n", "", "\r", "").Replace(s)
		if ed.kind == "number" && strings.Trim(s, "0123456789eE+-.") != "" {
			return
		}
		prefix := strings.Join(parts[:lo], "") + s
		ed.text = prefix + strings.Join(parts[hi:], "")
		ed.pos = min(len(gfx.Segments(prefix, true)), len(gfx.Segments(ed.text, true)))
		ed.anchor = ed.pos
		ed.set(ed.text)
	}
	switch k := e.Input.(type) {
	case term.PasteEvent:
		replace(k.Text)
	case term.MouseEvent:
		if k.Kind != term.MouseDown {
			return
		}
		n := e.Current
		x := float64(k.X) - ed.origin(n, parts)
		ed.pos = 0
		prev := 0.
		for j := 1; j <= len(parts); j++ {
			w := n.S.TextWidth(ed.visible(parts[:j]))
			if x < (prev+w)/2 {
				break
			}
			ed.pos, prev = j, w
		}
		if !k.Mods.Shift {
			ed.anchor = ed.pos
		}
		return // Leave default focus handling to ui.Input.
	case term.KeyEvent:
		if k.Kind == term.KeyRelease {
			return
		}
		mod := k.Mods.Super || k.Mods.Ctrl
		move := func(i int) {
			ed.pos = max(0, min(i, len(parts)))
			if !k.Mods.Shift {
				ed.anchor = ed.pos
			}
		}
		switch k.Key {
		case "enter":
			ed.submit()
		case "home":
			move(0)
		case "end":
			move(len(parts))
		case "left":
			if mod {
				move(0)
			} else if !k.Mods.Shift && lo != hi {
				move(lo)
			} else {
				move(ed.pos - 1)
			}
		case "right":
			if mod {
				move(len(parts))
			} else if !k.Mods.Shift && lo != hi {
				move(hi)
			} else {
				move(ed.pos + 1)
			}
		case "backspace", "delete":
			if lo == hi {
				if k.Key == "backspace" {
					lo = max(0, lo-1)
					if mod {
						lo = 0
					}
				} else {
					hi = min(len(parts), hi+1)
					if mod {
						hi = len(parts)
					}
				}
			}
			replace("")
		case "up", "down":
			if ed.kind != "number" {
				return
			}
			x, _ := strconv.ParseFloat(ed.text, 64)
			if k.Key == "up" {
				x = math.Floor(x) + 1
			} else {
				x = math.Ceil(x) - 1
			}
			lo, hi = 0, len(parts)
			replace(strconv.FormatFloat(x, 'f', -1, 64))
		default:
			switch {
			case mod && k.Key == "a":
				ed.anchor, ed.pos = 0, len(parts)
			case mod && (k.Key == "c" || k.Key == "x"):
				if ed.kind != "password" && lo != hi {
					ed.copy(strings.Join(parts[lo:hi], ""))
					if k.Key == "x" {
						replace("")
					}
				}
			case mod:
				return
			case k.Text != "":
				replace(k.Text)
			case len([]rune(k.Key)) == 1:
				replace(k.Key)
			default:
				return
			}
		}
	default:
		return
	}
	e.PreventDefault = true
}

func (ed *editor) visible(parts []string) string {
	if ed.kind == "password" {
		return strings.Repeat("•", len(parts))
	}
	return strings.Join(parts, "")
}
func (ed *editor) origin(n *ui.Node, parts []string) float64 {
	pad := (n.S.Padding[3] + n.S.Border[3]) * layout.Zoom
	return n.X + pad - max(0, n.S.TextWidth(ed.visible(parts[:ed.pos]))+1-(n.W-2*pad))
}
func (ed *editor) Paint(s paint.Canvas, n *ui.Node) {
	parts := gfx.Segments(ed.text, true)
	st := &n.S
	pad := (st.Padding[3] + st.Border[3]) * layout.Zoom
	x := ed.origin(n, parts)
	a, d := st.FontMetrics()
	y := math.Round(n.Y + (n.H-a-d)/2)
	s.ClipRRect(gfx.Rect{float32(n.X + pad), float32(n.Y), float32(max(0, n.W-2*pad)), float32(n.H)}, gfx.Radii{}, false, false)
	text, color := ed.visible(parts), st.Color
	if text == "" {
		text, color = ed.hint, st.Placeholder
	}
	if n.Focus {
		left := x + st.TextWidth(ed.visible(parts[:min(ed.pos, ed.anchor)]))
		right := x + st.TextWidth(ed.visible(parts[:max(ed.pos, ed.anchor)]))
		fill := st.Selection
		if left == right {
			fill = st.Color
		}
		s.FillRRect(gfx.Rect{float32(left), float32(y), float32(max(1, right-left)), float32(a + d)}, gfx.Radii{}, gfx.Color(fill.Float32()), false)
	}
	s.Text(st.Face.Font, float32(st.FontSize*layout.Zoom), float32(st.Weight), text, st.Features, float32(x), float32(y+a), gfx.Color(color.Float32()), gfx.TextStyle{Edging: 1, Subpixel: true})
}
