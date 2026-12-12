//go:build darwin && skia

package prompts

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

func TestFormKeyboard(t *testing.T) {
	var answers []p.UiMessage
	chat := state.NewChat(func(m p.UiMessage) { answers = append(answers, m) })
	answers = nil // UiReady
	v := View{Chat: chat}
	f := &state.Form{ID: "q", Fields: []state.Field{
		{Kind: "choice", Key: "pick", Required: true, Choices: []state.Choice{{Value: "yes", Title: "Yes", Preview: "plan"}}},
		{Kind: "text", Key: "name", Required: true},
	}}
	scene := ui.Scene{}
	build := func() { scene.Update(v.Question(f)) }
	key := func(s string) { scene.Handle(term.KeyEvent{Key: s}); build() }
	build()
	key("tab")
	key(" ")
	if f.Fields[0].Preview != "plan" {
		t.Fatal("missing preview")
	}
	key("tab")
	key("enter")
	if len(answers) > 0 {
		t.Fatal("answered blocked form")
	}
	scene.Handle(term.PasteEvent{Text: "a👨‍👩‍👧z"})
	build()
	key("left")
	key("backspace")
	key("b")
	key("enter")
	if len(answers) != 1 || string(answers[0].(p.UiAnswer).Answer.Content) != `{"pick":"yes","name":"abz"}` {
		t.Fatal(answers, string(f.Content()))
	}
}

func TestPlanFeedback(t *testing.T) {
	var answers []p.UiMessage
	chat := state.NewChat(func(m p.UiMessage) { answers = append(answers, m) })
	answers = nil // UiReady
	v := View{Chat: chat}
	req := p.MainPermissionRequest{RequestID: "r", Options: []p.PermissionOption{{OptionID: "no", Kind: "reject_once"}}}
	model := chat.Permission(req)
	model.Proposal = "proposal"
	model.FeedbackHint = "edit"
	scene := ui.Scene{Root: v.Permission(model)}
	scene.Handle(term.KeyEvent{Key: "tab"})
	scene.Handle(term.KeyEvent{Key: "enter"})
	if len(answers) > 0 {
		t.Fatal("blank feedback")
	}
	scene.Handle(term.PasteEvent{Text: "change this"})
	scene.Handle(term.KeyEvent{Key: "enter"})
	if len(answers) != 1 || *answers[0].(p.UiPermission).OptionID != "no" || chat.Feedback["r"] != "change this" {
		t.Fatal(answers)
	}
}

func TestPlanEscape(t *testing.T) {
	chat := state.NewChat(nil)
	chat.Plan = []state.PlanEntry{{Content: "one", Status: "pending"}}
	v := View{Chat: chat}
	root := ui.El("div", "", v.Plan(chat.View()))
	root.Capture = v.Capture
	scene := ui.Scene{Root: root}
	scene.Handle(term.KeyEvent{Key: "tab"})
	scene.Handle(term.KeyEvent{Key: "enter"})
	if chat.Popover != "plan" {
		t.Fatal("toggle")
	}
	scene.Handle(term.KeyEvent{Key: "escape"})
	if chat.Popover != "" {
		t.Fatal("escape")
	}
}
