//go:build darwin && skia && native

package composer

import (
	"strings"
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

func TestEditing(t *testing.T) {
	c := state.NewChat(nil)
	w := New(c, nil)
	s := scene(t, w)
	frame(t, s)
	key := func(name string, m term.Mods) { s.Handle(term.KeyEvent{Key: name, Mods: m}) }
	ctrl, cmd := term.Mods{Ctrl: true}, term.Mods{Super: true}
	check := func(value string, caret int) {
		t.Helper()
		if w.ed.value != value || c.Composer.Text != value || w.ed.caret != caret {
			t.Fatalf("%q @ %d, want %q @ %d", w.ed.value, w.ed.caret, value, caret)
		}
	}
	s.Handle(term.PasteEvent{Text: "hi 👨‍👨‍👦\r\nthree"})
	key("a", ctrl)
	check("hi 👨‍👨‍👦\nthree", len("hi 👨‍👨‍👦\n"))
	key("backspace", term.Mods{})
	key("backspace", term.Mods{})
	check("hi three", 3)
	key("right", term.Mods{Shift: true, Alt: true})
	w.Compose("に", false)
	s.Handle(term.KeyEvent{Key: "enter", Text: "\r"})
	check("hi に", 6)
	w.Compose("日本", true)
	check("hi 日本", 9)
	key("z", cmd)
	check("hi three", 8)
	key("z", term.Mods{Super: true, Shift: true})
	check("hi 日本", 9)
	w.Compose("一", false)
	w.Compose("", false)
	check("hi 日本", 9)
	key("a", cmd)
	s.Handle(term.PasteEvent{Text: strings.Repeat("word ", 800)})
	frame(t, s)
	if w.ed.node.H != 480 || w.ed.scroll <= 0 {
		t.Fatalf("height %g scroll %g", w.ed.node.H, w.ed.scroll)
	}
	key("up", cmd)
	frame(t, s)
	if w.ed.scroll != 0 || w.ed.caret != 0 {
		t.Fatal("did not reveal start")
	}
	w.SetDisabled(true)
	s.Handle(term.PasteEvent{Text: "ignored"})
	if strings.Contains(c.Composer.Text, "ignored") {
		t.Fatal("disabled paste")
	}
}

func TestComposerActions(t *testing.T) {
	var sent []p.UiMessage
	c := state.NewChat(func(m p.UiMessage) { sent = append(sent, m) })
	c.Phase = "ready"
	c.Session = &p.SessionInfo{Features: p.AgentFeatures{Steer: true}}
	c.Suggestion = "Run tests"
	w := New(c, nil)
	s := scene(t, w)
	frame(t, s)
	s.Handle(term.KeyEvent{Key: "tab"})
	if c.Composer.Text != c.Suggestion {
		t.Fatal(c.Composer.Text)
	}
	c.Running = true
	s.Handle(term.KeyEvent{Key: "enter"})
	if len(c.Queue) != 1 || c.Queue[0].Text != "Run tests" {
		t.Fatal(c.Queue)
	}
	s.Handle(term.KeyEvent{Key: "enter", Mods: term.Mods{Ctrl: true}})
	if sent[len(sent)-1].MessageType() != "steer" || len(c.Queue) != 0 {
		t.Fatal(sent)
	}
	s.Handle(term.KeyEvent{Key: "escape"})
	if sent[len(sent)-1].MessageType() != "cancel" {
		t.Fatal(sent)
	}
	c.Running = false
	c.Draft = p.Ptr("restored")
	w.Tree()
	w.PasteImages([]p.PromptImage{{MimeType: "image/png", Data: "image"}, {MimeType: "text/plain"}})
	s.Handle(term.KeyEvent{Key: "enter"})
	got, ok := sent[len(sent)-1].(p.UiPrompt)
	if !ok || got.Text != "restored" || len(got.Images) != 1 {
		t.Fatal(sent)
	}
}

func TestRetainedPicker(t *testing.T) {
	var sent []p.UiMessage
	c := state.NewChat(func(m p.UiMessage) { sent = append(sent, m) })
	c.Phase = "ready"
	c.ConfigOptions = []p.SessionConfigOption{{ID: "model", Name: "Model", Category: p.Ptr("model"), Type: "select", Options: []p.ConfigEntry{
		{ConfigChoice: p.ConfigChoice{Name: "One", Value: "1"}},
		{ConfigChoice: p.ConfigChoice{Name: "Two", Value: "2"}},
	}, CurrentValue: p.TextValue("1")}}
	effort := c.ConfigOptions[0]
	effort.ID, effort.Name, effort.Category = "effort", "Effort", p.Ptr("thought_level")
	c.ConfigOptions = append(c.ConfigOptions, effort)
	w := New(c, nil)
	s := scene(t, w)
	update := func() {
		root := el("div", "", w.Tree())
		root.Attr = attrs{"id": "root"}
		doc := el("html", "", el("body", "", root))
		doc.Capture = w.Capture
		s.Update(doc)
		frame(t, s)
	}
	// Keep the dock hierarchy identical across edits.
	update()
	w.Focus()
	update()
	first := s.Input.Focused
	s.Handle(term.PasteEvent{Text: "/model "})
	update()
	if first == nil || first != s.Input.Focused || first.Editor != &w.ed {
		t.Fatal("focus lost opening menu")
	}
	s.Handle(term.KeyEvent{Key: "down"})
	update()
	s.Handle(term.KeyEvent{Key: "enter"})
	update()
	if m, ok := sent[len(sent)-1].(p.UiSetConfig); !ok || m.Value.Text != "2" || c.Composer.Text != "" {
		t.Fatal(sent)
	}
	click := func(cls string) {
		t.Helper()
		var found *node
		s.Root.Walk(func(n *node) {
			if n.Cls == cls {
				found = n
			}
		})
		if found == nil {
			t.Fatal(cls)
		}
		for _, kind := range []term.MouseKind{term.MouseDown, term.MouseUp} {
			s.Handle(term.MouseEvent{Kind: kind, Button: term.ButtonLeft, X: int(found.X + found.W/2), Y: int(found.Y + found.H/2)})
			update()
		}
	}
	click("status-button strong")
	if c.Popover != "model" {
		t.Fatal("popover did not open")
	}
	s.Handle(term.KeyEvent{Key: "escape"})
	update()
	if c.Popover != "" || s.Input.Focused.Editor == nil {
		t.Fatal("popover did not close")
	}
	click("status-button effort")
	if slider := s.Input.Focused; slider == nil || slider.Tag != "input" || slider.FocusVisible {
		t.Fatal("pointer-opened slider needs focus without a keyboard ring")
	}
	s.Handle(term.KeyEvent{Key: "escape"})
	update()
	var effortButton *node
	s.Root.Walk(func(n *node) {
		if n.Cls == "status-button effort" {
			effortButton = n
		}
	})
	s.Input.Focus(effortButton, true)
	s.Handle(term.KeyEvent{Key: "enter"})
	update()
	if slider := s.Input.Focused; slider == nil || slider.Tag != "input" || !slider.FocusVisible {
		t.Fatal("keyboard-opened slider needs a focus ring")
	}
}
