//go:build darwin && skia

package shell

import (
	"strings"
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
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
