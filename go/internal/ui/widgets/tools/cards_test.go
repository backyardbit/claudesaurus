//go:build darwin && skia

package tools

import (
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

func find(t *testing.T, n *ui.Node, class string) *ui.Node {
	t.Helper()
	var found *ui.Node
	n.Walk(func(k *ui.Node) {
		if k.Cls == class {
			found = k
		}
	})
	if found == nil {
		t.Fatal("missing", class)
	}
	return found
}
func click(n *ui.Node) { n.Handler(&ui.Event{Type: "click", Current: n}) }

func TestWrite(t *testing.T) {
	c := Cards{Chat: state.NewChat(nil)}
	page, path := "<p>Hello</p>", "page.html"
	tool := &state.Tool{ID: "x", ToolName: "Write", Kind: "edit", Status: "completed"}
	tool.Input.Content = &page
	tool.Input.FilePath = &path
	tool.Content = []state.ToolContent{{Type: "diff", NewText: strings.Repeat("abc\n", 18)}}
	build := func() *ui.Node {
		v := c.Chat.ToolView(tool, false, c.Chat.Open)
		return c.ToolCall(state.Row{ID: tool.ID, Tool: &v}, nil)
	}
	click(find(t, build(), "tool-row"))
	click(find(t, build(), "more"))
	if len(find(t, build(), "diff-rows").Kids) != 18 {
		t.Fatal("diff still truncated")
	}
	click(find(t, build(), "link-button"))
	if find(t, build(), "html-frame").Attr["srcdoc"] != page {
		t.Fatal("wrong preview")
	}
	click(find(t, build(), "link-button"))
	if len(find(t, build(), "diff-rows").Kids) != 16 {
		t.Fatal("diff expansion survived unmount")
	}
}

func TestBash(t *testing.T) {
	c := Cards{Chat: state.NewChat(nil)}
	v := state.ToolView{Expanded: true, Command: "a  b", Stdout: state.Output{Text: "hello", Hidden: 1}, Stderr: state.Output{Text: "error", Hidden: 2}}
	card := c.ToolCall(state.Row{ID: "b", Tool: &v}, nil)
	if len(find(t, card, "card command").Kids[0].Kids) != 3 {
		t.Fatal("command whitespace")
	}
	click(find(t, find(t, card, "card output error"), "more"))
	if !c.Chat.Open["stderr:b"] || c.Chat.Open["stdout:b"] {
		t.Fatal("output expansion leaked")
	}
}

func TestPageBoundary(t *testing.T) {
	page := staticPage(`<script>secret()</script><h2 style="font:600 18px system-ui;position:fixed">Hi</h2><img src="outside"><p>OK</p>`)
	if len(page.Kids) != 2 || page.Kids[0].Inline["font-size"] != "18px" || page.Kids[0].Inline["position"] != "" {
		t.Fatal("preview copied unsupported content")
	}
}
func TestSyntax(t *testing.T) {
	rows := []state.DiffRow{{Kind: "context", Text: "package main"}, {Kind: "remove", Text: "var n = 1"}, {Kind: "add", Text: "var n = 2"}}
	got := Syntax("main.go", rows)
	for i, row := range got {
		var b strings.Builder
		color := false
		for _, node := range row {
			node.Walk(func(n *ui.Node) { b.WriteString(n.Text); color = color || strings.HasPrefix(n.Cls, "hljs-") })
		}
		if b.String() != rows[i].Text || !color {
			t.Fatal(i, b.String(), color)
		}
	}
}
