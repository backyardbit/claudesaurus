//go:build darwin && skia

// Package view contains controls shared by the two standalone viewers.
package view

import (
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"strings"
	"unicode/utf8"
)

func Style(n *ui.Node, s string) *ui.Node {
	if n.Inline == nil {
		n.Inline = map[string]string{}
	}
	for d := range strings.SplitSeq(s, ";") {
		if k, v, ok := strings.Cut(d, ":"); ok {
			n.Inline[k] = v
		}
	}
	return n
}
func Box(style string, kids ...*ui.Node) *ui.Node { return Style(ui.El("div", "", kids...), style) }
func Row(kids ...*ui.Node) *ui.Node {
	return Box("display:flex;align-items:center;min-width:0;gap:7.5px", kids...)
}
func Col(kids ...*ui.Node) *ui.Node {
	return Box("display:flex;flex-direction:column;min-height:0;min-width:0;flex:1", kids...)
}
func Label(s string) *ui.Node { return ui.El("span", "", ui.Text(s)) }
func Dim(s string) *ui.Node   { return Style(Label(s), "color:var(--muted)") }
func Fill() *ui.Node          { return Box("flex:1") }
func Button(label string, fn func()) *ui.Node {
	n := Style(ui.El("button", "", ui.Text(label)), "display:flex;align-items:center;justify-content:center;gap:4px;flex:none;cursor:pointer;padding:0 8px;height:22.5px;border-radius:12px;font-size:11.25px;font-weight:500;white-space:nowrap")
	n.Handler = func(e *ui.Event) {
		if e.Type == "click" && fn != nil {
			fn()
			e.Stopped = true
		}
	}
	return n
}
func Document(page string, content *ui.Node) *ui.Node {
	root := ui.El("div", "", content)
	root.Attr = map[string]string{"id": "root"}
	html := ui.El("html", "", ui.El("body", "", root))
	html.Attr = map[string]string{"data-native-page": page}
	return html
}

// Field edits a controlled draft and accepts terminal paste.
func Field(value, placeholder string, change func(string), submit func()) *ui.Node {
	n := Box("border:1px solid var(--line);padding:8px;border-radius:10px;min-height:32px;white-space:pre-wrap;overflow-wrap:anywhere;cursor:text")
	n.Attr = map[string]string{"tabindex": "0", "role": "textbox", "aria-label": placeholder}
	if value == "" {
		n.Add(Dim(placeholder))
	} else {
		n.Add(ui.Text(value))
	}
	n.Handler = func(e *ui.Event) {
		switch k := e.Input.(type) {
		case term.PasteEvent:
			change(value + k.Text)
		case term.KeyEvent:
			if k.Kind == term.KeyRelease || k.Key == "tab" {
				return
			}
			switch k.Key {
			case "backspace":
				_, size := utf8.DecodeLastRuneInString(value)
				change(value[:len(value)-size])
			case "enter":
				if !k.Mods.Shift && submit != nil {
					submit()
				} else {
					change(value + "\n")
				}
			default:
				if k.Text == "" || k.Mods.Super || k.Mods.Ctrl {
					return
				}
				change(value + k.Text)
			}
		default:
			return
		}
		e.PreventDefault = true
	}
	return n
}
