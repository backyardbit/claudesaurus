//go:build darwin && skia

// Package tools builds timeline cards. The caller owns Chat and rebuilds rows
// after input. Hooks share the timeline's markdown and embedded page renderers.
package tools

import (
	"cmp"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
)

type Cards struct {
	Chat              *state.Chat
	Markdown, Preview func(string) *ui.Node
	Highlight         func(file string, rows []state.DiffRow) [][]*ui.Node
	Controls          *code.Controls
}

func (c *Cards) controls() *code.Controls {
	if c.Controls == nil {
		c.Controls = &code.Controls{Chat: c.Chat}
	}
	return c.Controls
}

// Syntax highlights each side independently so deleted lines cannot change
// how the inserted lines are tokenized. Plain leaves retain their whitespace.
func Syntax(file string, rows []state.DiffRow) [][]*ui.Node {
	lang := strings.TrimPrefix(path.Ext(file), ".")
	result := make([][]*ui.Node, len(rows))
	for _, old := range []bool{true, false} {
		var lines []string
		var indices []int
		for i, r := range rows {
			if old && r.Kind == "add" || !old && r.Kind == "remove" {
				continue
			}
			lines = append(lines, r.Text)
			indices = append(indices, i)
		}
		line := 0
		var split func(*ui.Node, []string)
		split = func(n *ui.Node, classes []string) {
			if !n.IsText {
				if n.Tag == "span" {
					classes = append(classes, n.Cls)
				}
				for _, k := range n.Kids {
					split(k, classes)
				}
				return
			}
			for j, part := range strings.Split(n.Text, "\n") {
				if j > 0 {
					line++
				}
				if part == "" || line >= len(indices) {
					continue
				}
				i := indices[line]
				if old && rows[i].Kind != "remove" {
					continue
				}
				leaf := ui.Text(part)
				for j := len(classes) - 1; j >= 0; j-- {
					leaf = ui.El("span", classes[j], leaf)
				}
				result[i] = append(result[i], leaf)
			}
		}
		split(code.Source(lang, strings.Join(lines, "\n")), nil)
	}
	return result
}

func span(class, s string) *ui.Node { return ui.El("span", class, ui.Text(s)) }
func button(class string, action func(), kids ...*ui.Node) *ui.Node {
	b := ui.El("button", class, kids...)
	b.Attr = map[string]string{"type": "button"}
	b.Handler = func(e *ui.Event) {
		if e.Type == "click" {
			e.Stopped = true
			action()
		}
	}
	return b
}
func when(ok bool, s string) string {
	if ok {
		return " " + s
	}
	return ""
}

func (c *Cards) more(parent *ui.Node, key string, count int, icon bool) {
	if count <= 0 {
		return
	}
	lines := "lines"
	if count == 1 {
		lines = "line"
	}
	b := button("more", func() { c.Chat.Open[key] = true }, ui.Text(fmt.Sprintf("%d more %s ", count, lines)))
	if icon {
		b.Add(Icon("ChevronDown", 13, ""))
	}
	parent.Add(b)
}

func (c *Cards) Diff(id, file string, rows []state.DiffRow, hidden int) *ui.Node {
	list := ui.El("div", "diff-rows")
	highlight := c.Highlight
	if highlight == nil {
		highlight = Syntax
	}
	tokens := highlight(file, rows)
	for i, r := range rows {
		marker := " "
		switch r.Kind {
		case "add":
			marker = "+"
		case "remove":
			marker = "−"
		}
		text := ui.El("span", "diff-text")
		if i < len(tokens) && len(tokens[i]) > 0 && r.Text != "" {
			text.Add(tokens[i]...)
		} else {
			text.Add(ui.Text(cmp.Or(r.Text, " ")))
		}
		list.Add(ui.El("div", "diff-row "+r.Kind, span("diff-line", strconv.Itoa(cmp.Or(r.OldLine, r.NewLine))), span("diff-marker", marker), text))
	}
	card := ui.El("div", "card diff", list)
	c.more(card, "diff:"+id, hidden, false)
	return card
}

var words = regexp.MustCompile(`\S+|\s+`)

func (c *Cards) command(id, text string) *ui.Node {
	pre := ui.El("pre", "")
	for _, w := range words.FindAllString(text, -1) {
		if strings.TrimSpace(w) == "" {
			pre.Add(ui.Text(w))
		} else {
			pre.Add(span("", w))
		}
	}
	copyBtn := c.controls().CopyButton("command:"+id, text, "")
	return ui.El("div", "card command", pre, copyBtn)
}

// ToolCall returns the .tool subtree. Nested rows are rendered lazily.
func (c *Cards) ToolCall(r state.Row, children func([]state.Row) []*ui.Node) *ui.Node {
	v, id := r.Tool, r.ID
	card := ui.El("div", "tool"+when(v.Failed, "failed"))
	card.Key = r.Key
	row := button("tool-row", func() {
		if v.Disabled {
			return
		}
		c.Chat.Open["tool:"+id] = !v.Expanded
		if v.Expanded {
			for _, k := range []string{"diff:", "input:", "stdout:", "stderr:"} {
				delete(c.Chat.Open, k+id)
			}
		}
	}, ui.El("span", "tool-icon"+when(v.Active, "active"), Icon(v.Icon, 15, "")), span("tool-label", v.Label))
	card.Add(row)
	if v.Badge != "" {
		row.Add(span("badge", v.Badge))
	}
	row.Add(span("tool-detail"+when(v.Mono, "mono"), v.Detail))
	if v.Disabled {
		row.Attr["disabled"] = ""
	} else {
		row.Add(Icon("ChevronRight", 13, "chevron"+when(v.Expanded, "open")))
	}
	meta := ui.El("span", "tool-meta")
	row.Add(meta)
	if v.Page != nil {
		label := "Preview"
		if v.Preview && v.Expanded {
			label = "Show diff"
		}
		meta.Add(button("link-button", func() { c.Chat.Open.Preview(id); delete(c.Chat.Open, "diff:"+id) }, ui.Text(label)))
	}
	if v.Edits.Added > 0 {
		meta.Add(ui.El("span", "added", ui.Text("+"), ui.Text(strconv.Itoa(v.Edits.Added))))
	}
	if v.Edits.Removed > 0 {
		meta.Add(ui.El("span", "removed", ui.Text("−"), ui.Text(strconv.Itoa(v.Edits.Removed))))
	}
	switch v.Meta {
	case "":
	case "Failed":
		meta.Add(span("removed", v.Meta))
	case "Waiting on it", "In the background":
		meta.Add(span("background-state", v.Meta))
	default:
		if count, ok := strings.CutSuffix(v.Meta, " steps"); ok {
			meta.Add(ui.El("span", "", ui.Text(count), ui.Text(" steps")))
		} else if strings.HasPrefix(v.Meta, "Ran in the background") {
			meta.Add(span("", v.Meta))
		} else {
			meta.Add(ui.Text(v.Meta))
		}
	}
	if v.Duration != "" {
		meta.Add(span("", v.Duration))
	}
	if !v.Expanded || v.Disabled {
		return card
	}
	switch {
	case v.Preview && v.Page != nil:
		card.Add(ui.El("div", "card page-preview", c.page(id, *v.Page)))
	case len(v.Diff) > 0:
		card.Add(c.Diff(id, v.Detail, v.Diff, v.Hidden))
	case v.Proposal != "":
		var content *ui.Node
		if c.Markdown != nil {
			content = c.Markdown(v.Proposal)
		} else {
			renderer := markdown.Renderer{Controls: c.controls()}
			content = renderer.Render("proposal:"+id, v.Proposal, false)
		}
		card.Add(ui.El("div", "permission-plan", content))
	case len(r.Children) > 0 && children != nil:
		card.Add(ui.El("div", "nested", children(r.Children)...))
	default:
		if v.Command != "" {
			card.Add(c.command(id, v.Command))
		}
		output := func(key, tone string, o state.Output) {
			if o.Text == "" && o.Hidden == 0 {
				return
			}
			body := ui.El("div", "card output "+tone, ui.El("pre", "", ui.Text(o.Text)))
			c.more(body, key+":"+id, o.Hidden, true)
			card.Add(body)
		}
		output("input", "normal", v.Input)
		output("stdout", "normal", v.Stdout)
		output("stderr", "error", v.Stderr)
	}
	return card
}

// Share the timeline's sandboxed page renderer when available. The native
// fallback can show sanitized static content without executing page scripts.
func (c *Cards) page(id, source string) *ui.Node {
	if c.Preview != nil {
		if frame := c.Preview(source); frame != nil {
			return frame
		}
	}
	if c.controls().Preview != nil {
		if frame := c.Controls.Preview("page:"+id, "html", source); frame != nil {
			return frame
		}
	}
	return staticPage(source)
}
