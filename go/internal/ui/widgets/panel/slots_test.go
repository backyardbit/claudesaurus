//go:build darwin && skia

package panel

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
)

func TestSlots(t *testing.T) {
	var sent p.UiMessage
	c := state.NewChat(func(m p.UiMessage) { sent = m })
	c.Subagents = []p.SubagentInfo{{ID: "a", Status: "blocked"}}
	c.Layout.Viewport = 900
	var s shell.Slots
	Panel{Chat: c}.Bind(&s)
	toggle := s.PanelToggle(c.View())
	if toggle == nil || toggle.Attr["data-mode"] != "urgent" {
		t.Fatal("missing urgent toggle")
	}
	toggle.Handler(&ui.Event{Type: "click"})
	root := ui.El("div", "app", s.Panel(c.View()))
	if len(root.Kids) != 2 || root.Kids[0].Cls != "side-panel-scrim" {
		t.Fatal("missing docked scrim sibling")
	}
	aside := root.Kids[1]
	if aside.Tag != "aside" || aside.Attr["data-tab"] != "activity" {
		t.Fatal("activity panel did not open")
	}
	handle := aside.Kids[0]
	handle.Handler(&ui.Event{Input: term.KeyEvent{Key: "left"}})
	if got := c.View().Panel.Width; got != 312 {
		t.Fatalf("keyboard resize got %d", got)
	}
	handle.Handler(&ui.Event{Input: term.MouseEvent{Kind: term.MouseDown, Button: term.ButtonLeft, X: 500}})
	s.Capture[0](&ui.Event{Input: term.MouseEvent{Kind: term.MouseMove, X: 450}})
	s.Capture[0](&ui.Event{Input: term.MouseEvent{Kind: term.MouseUp}})
	if c.Layout.Dragging || c.View().Panel.Width <= 312 {
		t.Fatal("drag did not resize and release")
	}
	c.Layout.Viewport = 420
	if n := s.Panel(c.View()); n.Kids[0].Cls != "side-panel-scrim" {
		t.Fatal("narrow panel missing scrim")
	}
	rows := []state.AgentRow{{ID: "a", Status: "blocked", Verb: "Needs you"}}
	s.Timeline.SubagentUpdate(rows).Kids[0].Handler(&ui.Event{Type: "click"})
	if f, ok := sent.(p.UiFocusSubagent); !ok || f.ID != "a" {
		t.Fatalf("focus got %v", sent)
	}
	if s.Timeline.Background(rows).Kids[0].Handler != nil {
		t.Fatal("command row focuses an agent")
	}
	if s.Timeline.Agent(state.Row{Kind: "spawn", Agents: rows}).Cls != "subagent-card" {
		t.Fatal("missing card")
	}
}

func TestPRViewportWidth(t *testing.T) {
	for _, tc := range []struct{ panel, viewport, want int }{{0, 800, 415}, {500, 800, 499}, {500, 720, 720}, {0, 320, 320}} {
		if got := PRViewportWidth(tc.panel, tc.viewport); got != tc.want {
			t.Errorf("panel %d viewport %d: got %d want %d", tc.panel, tc.viewport, got, tc.want)
		}
	}
}
