//go:build darwin && skia

// Package composer renders the chat dock's editor, command pickers and status controls.
package composer

import (
	"strings"
	"time"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

type node = ui.Node
type attrs = map[string]string

var el = ui.El
var text = ui.Text

func div(cls string, kids ...*node) *node { return el("div", cls, kids...) }
func span(cls, label string) *node        { return el("span", cls, text(label)) }
func button(cls, title string, click func(), kids ...*node) *node {
	n := el("button", cls, kids...)
	n.Attr = attrs{"title": title, "type": "button"}
	n.Handler = func(e *ui.Event) {
		if e.Type == "click" {
			click()
		}
	}
	return n
}

func flag(on bool, cls string) string {
	if on {
		return " " + cls
	}
	return ""
}

// Widget lives on the page event loop. Pass Bridge.Schedule to enable timers.
// Mount Tree() in .dock and call Capture from the document capture handler.
type Widget struct {
	chat                                               *state.Chat
	ed                                                 editor
	schedule                                           func(func())
	blink, commit                                      *time.Timer
	focus, sliderFocus, sliderPointer, sliding, closed bool
	thumbnails                                         map[string]*thumbnail
}

func New(chat *state.Chat, schedule func(func())) *Widget {
	w := &Widget{chat: chat, schedule: schedule, focus: true}
	w.ed = editor{chat: chat, wake: w.restartBlink}
	return w
}

func (w *Widget) Close() {
	w.closed = true
	if w.blink != nil {
		w.blink.Stop()
	}
	if w.commit != nil {
		w.commit.Stop()
	}
}

func (w *Widget) restartBlink() {
	if w.schedule == nil || w.closed {
		return
	}
	if w.blink != nil {
		w.blink.Stop()
	}
	w.blink = time.AfterFunc(500*time.Millisecond, func() {
		w.schedule(func() {
			if !w.closed && w.ed.node != nil && w.ed.node.Focus && w.ed.anchor == w.ed.caret {
				w.ed.hidden = !w.ed.hidden
				w.restartBlink()
			}
		})
	})
}

func (w *Widget) Focus()                    { w.focus = true }
func (w *Widget) SetDisabled(disabled bool) { w.ed.disabled = disabled }
func (w *Widget) PasteImages(files []p.PromptImage) bool {
	return !w.ed.disabled && w.chat.Composer.Paste(files)
}

func (w *Widget) Capture(e *ui.Event) {
	c := w.chat
	switch e.Type {
	case "mouseup":
		w.sliding = false
		w.ed.dragging = false
	case "mousedown":
		if c.Popover != "" {
			for n := e.Target; n != nil; n = n.Parent {
				if n.Key == "popover-"+c.Popover {
					return
				}
			}
			c.Popover = ""
		}
	case "keypress", "keyrepeat":
		k, ok := e.Input.(term.KeyEvent)
		if !ok {
			return
		}
		if c.Popover != "" && k.Key == "escape" {
			c.Popover = ""
			e.PreventDefault = true
			e.Stopped = true
			w.Focus()
			return
		}
		otherInput := e.Target.Tag == "input" && e.Target.Attr["type"] != "range"
		if e.Target.Editor != nil || otherInput || e.Target.Tag == "textarea" || e.PreventDefault {
			return
		}
		key := k.Key
		if key == "escape" {
			key = "Escape"
		}
		if k.Text != "" && !strings.ContainsAny(k.Text, "\r\n\t") && !k.Mods.Ctrl && !k.Mods.Super {
			key = k.Text
		}
		handled, focus := c.WindowKey(state.Key{Key: key, Meta: k.Mods.Super, Shift: k.Mods.Shift, Alt: k.Mods.Alt, Ctrl: k.Mods.Ctrl})
		if focus && !w.ed.disabled && k.Text != "" && !(e.Target.Tag == "button" && k.Key == " ") {
			w.Focus()
			handled = w.ed.key(k)
		}
		if handled {
			e.PreventDefault = true
			e.Stopped = true
		}
	}
}

func (w *Widget) Tree() *node {
	c := w.chat
	c.Composer.Sync(c.State)
	c.Effort.Tick(c.State)
	return w.build(c.Composer.View(c.State), c.Config(&c.Effort))
}

// Slot mounts directly in shell.Slots.Composer using the shell's snapshot.
func (w *Widget) Slot(v state.ChatView) *node {
	return w.build(v.Composer, v.Config)
}

// Blink promotes the dock where it overlaps a composited scrolling timeline.
func overScroller(n *node) bool {
	if dock := n.Parent; dock != nil && dock.Parent != nil {
		for _, sibling := range dock.Parent.Kids {
			if sibling.Cls == "scroller" {
				return sibling.MaxScrollY >= 1
			}
		}
	}
	return false
}

func (w *Widget) build(v state.ComposerView, config state.ConfigView) *node {
	c := w.chat
	w.ed.sync()
	root := div("composer-wrap")
	root.Key = "composer-wrap"
	root.Content = paint.Layer(overScroller)
	if !v.Open {
		w.connectors(root, false)
	}
	if len(v.Queue) > 0 {
		q := div("queue")
		root.Add(q)
		for i, t := range v.Queue {
			q.Add(div("queued", span("dim", "Queued"), span("queued-text", t),
				button("icon-button", "Send now (ctrl+enter)", func() { c.SendQueuedNow(i) }, icon("corner-down-left", 13)),
				button("icon-button", "Remove", func() { c.Unqueue(i) }, icon("x", 13))))
		}
	}
	if v.Open {
		// The menu shadow overlaps the editor's independent caret layer.
		menu := w.menu(v)
		menu.Content = paint.Layer(func(n *node) bool { return n.Parent.FocusWithin })
		root.Add(menu)
	}
	box := div("composer")
	box.Key = "composer"
	w.attachments(box, v.Images)
	input := div("composer-input")
	input.Key = "input"
	box.Add(input)
	ta := el("textarea", "")
	ta.Key = "editor"
	ta.Editor = &w.ed
	ta.Content = &w.ed
	ta.Attr = attrs{"rows": "1", "placeholder": v.Placeholder}
	if w.ed.disabled {
		ta.Attr["disabled"] = ""
	} else if w.focus {
		ta.Attr["autofocus"] = ""
		w.focus = false
	}
	w.ed.hint = v.Placeholder
	input.Add(ta)
	if v.Stop {
		input.Add(button("send stop", v.Button, c.Cancel, icon("square", 13)))
	} else {
		send := button("send", v.Button, func() { c.Composer.Submit(c.State, false); w.Focus() }, icon("arrow-up", 16))
		if !v.CanSend || w.ed.disabled {
			send.Attr["disabled"] = ""
		}
		input.Add(send)
	}
	return root.Add(box, w.status(config))
}
