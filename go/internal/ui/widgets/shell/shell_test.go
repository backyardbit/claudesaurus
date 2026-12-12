//go:build darwin && skia

package shell

import (
	"strings"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
)

func locate(t *testing.T, root *ui.Node, cls string) *ui.Node {
	t.Helper()
	var hit *ui.Node
	root.Walk(func(n *ui.Node) {
		if n.Cls == cls {
			hit = n
		}
	})
	if hit == nil {
		t.Fatalf("missing %q", cls)
	}
	return hit
}

func activate(t *testing.T, n *ui.Node) {
	t.Helper()
	if n.Handler == nil {
		t.Fatalf("no handler for %s", n.Cls)
	}
	n.Handler(&ui.Event{Current: n, Target: n, Type: "click"})
}

func TestFoldAndCopy(t *testing.T) {
	var sent []p.UiMessage
	c := state.NewChat(func(m p.UiMessage) { sent = append(sent, m) })
	c.Items = []state.Item{{Kind: "user", ID: "u", Text: "prompt"}, {Kind: "thought", ID: "th", Text: "reason"}, {Kind: "assistant", ID: "a", Text: "~~~go\nvar x = 42\n~~~"}}
	a := New(c, Slots{})
	activate(t, locate(t, a.Tree(), "turn-fold").Kids[0])
	activate(t, locate(t, a.Tree(), "thought-row"))
	locate(t, a.Tree(), "thought-body")
	activate(t, locate(t, a.Tree(), "icon-button"))
	if got := sent[len(sent)-1].(p.UiCopy); got.Text != "var x = 42" {
		t.Fatal(got)
	}
	locate(t, a.Tree(), "toast")
}

func TestSlots(t *testing.T) {
	c := state.NewChat(nil)
	c.Items = []state.Item{{Kind: "assistant", ID: "a", Text: "$x$\n\n~~~html\n<p>hello</p>\n~~~"}}
	a := New(c, Slots{Preview: func(key, lang, source string) *ui.Node {
		if source != "<p>hello</p>" || lang != "html" {
			t.Fatal(source)
		}
		return div("preview")
	}, Media: markdown.Media{Math: func(tex string, display bool) *ui.Node {
		if tex != "x" || display {
			t.Fatal(tex)
		}
		return el("span", "formula")
	}}})
	root := a.Tree()
	locate(t, root, "formula")
	locate(t, root, "preview")
	activate(t, locate(t, root, "segmented").Kids[1])
	if !c.View().Rows[0].Blocks[0].SourceSelected {
		t.Error("source tab was not retained")
	}
	locate(t, a.Tree(), "hljs language-html")
}

func TestWritingAndLink(t *testing.T) {
	c := state.NewChat(nil)
	c.Running = true
	c.Items = []state.Item{{Kind: "assistant", ID: "a", Text: "[PR](https://github.com/backyardbit/claudesaurus/pull/42)\n\n~~~svg\n<svg>"}}
	a := New(c, Slots{Preview: func(_, _, _ string) *ui.Node { t.Fatal("premature preview"); return nil }})
	root := a.Tree()
	locate(t, root, "preview-pending")
	root.Walk(func(n *ui.Node) {
		if n.Tag == "a" && strings.HasPrefix(n.Attr["href"], "https://") {
			activate(t, n)
		}
	})
	if len(c.OpenPRs) != 1 {
		t.Error("PR link did not open")
	}
}

func TestUpdateDismiss(t *testing.T) {
	c := state.NewChat(nil)
	c.UpdateVersion = "0.4.0"
	a := New(c, Slots{})
	activate(t, locate(t, a.Tree(), "icon-button"))
	if c.View().TopCorner {
		t.Error("dismissal did not clear top corner")
	}
}

func TestSlotsForNestedTools(t *testing.T) {
	c := state.NewChat(nil)
	a := New(c, Slots{Timeline: TimelineSlots{
		Tool: func(row state.Row, render func([]state.Row) []*ui.Node) *ui.Node {
			return div("card", render(row.Children)...)
		},
		Notice: func(row state.Row) *ui.Node { return div("notice-custom", ui.Text(row.Label)) },
	}})
	c.Open["tool:outer"] = true
	c.Running = true
	c.Items = []state.Item{{Kind: "tool", ID: "outer", Tool: &state.Tool{ID: "outer", ToolName: "Agent", Children: []state.Item{{Kind: "notice", ID: "child", Title: "hello"}}}}}
	root := a.Tree()
	card := locate(t, root, "card")
	locate(t, card, "notice-custom")
}

func TestBatchedSendAndStreamingReserve(t *testing.T) {
	a := New(state.NewChat(nil), Slots{})
	defer a.Close()
	a.Chat.Session = &p.SessionInfo{SessionID: "test"}
	a.Post(page.ChannelMain, []byte(`{"type":"userMessage","text":"hi","images":[]}`))
	a.Post(page.ChannelMain, []byte(`{"type":"turnStarted","sessionId":"test"}`))
	a.Chat.Items = append(a.Chat.Items, state.Item{ID: "reply", Kind: "assistant", Text: "answer"})
	sc := locate(t, a.Tree(), "scroller")
	z := layout.Zoom
	sc.H = 515 * z
	col := sc.Kids[0]
	col.Kids[0].Y = 24 * z
	end := col.Kids[len(col.Kids)-1]
	end.Y = 285 * z
	sc.MaxScrollY = 224 * z
	sc.BeforeScroll(sc)
	if sc.ScrollY != 8*z {
		t.Fatalf("send anchor %g", sc.ScrollY/z)
	}
	end.Y = 771 * z
	sc.MaxScrollY = 256 * z
	sc.BeforeScroll(sc)
	sc.MaxScrollY = 711 * z
	sc.BeforeScroll(sc)
	if sc.ScrollY != 280*z {
		t.Fatalf("follow after reserve %g", sc.ScrollY/z)
	}
	sc.ScrollBy(0, -160*z)
	sc.Handler(&ui.Event{Type: "scroll", Current: sc, Target: sc})
	end.Y += 50 * z
	sc.BeforeScroll(sc)
	if sc.ScrollY != 120*z {
		t.Fatal("follow stole scroll")
	}
}

func TestIdlePanelWake(t *testing.T) {
	wake := make(chan func(), 2)
	a := New(state.NewChat(nil), Slots{Schedule: func(f func()) { wake <- f }})
	defer a.Close()
	var v state.ChatView
	v.Panel.SidePanelOpen = true
	v.Panel.EffectiveTab = "activity"
	v.Panel.LiveBackground = []p.BackgroundCommand{{ID: "job"}}
	a.tick(v)
	if a.timer != nil || a.panelTimer == nil {
		t.Fatal("idle Activity needs only the one-second wake")
	}
	select {
	case run := <-wake:
		run()
	case <-time.After(3 * time.Second):
		t.Fatal("panel stalled without incoming messages")
	}
	if a.panelTimer != nil {
		t.Fatal("wake did not clear timer")
	}
	a.tick(v)
	if a.panelTimer == nil {
		t.Fatal("redraw did not rearm timer")
	}
	v.Panel.EffectiveTab = "pr"
	a.tick(v)
	if a.panelTimer != nil {
		t.Fatal("hidden Activity kept ticking")
	}
	v.Panel.EffectiveTab = "swarms"
	v.Panel.LiveSwarmCount = 1
	a.tick(v)
	if a.panelTimer == nil {
		t.Fatal("live swarm needs a wake")
	}
	v.Panel.SidePanelOpen = false
	a.tick(v)
	if a.panelTimer != nil {
		t.Fatal("closed panel kept ticking")
	}
}
