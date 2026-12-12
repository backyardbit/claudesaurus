//go:build darwin && skia

package code

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code/icons"
)

type Controls struct {
	Chat    *state.Chat
	Preview func(key, language, source string) *ui.Node
	copied  map[string]int64
}

func button(class string, fn func(), children ...*ui.Node) *ui.Node {
	b := ui.El("button", class, children...)
	b.Attr = map[string]string{"type": "button"}
	b.Handler = func(e *ui.Event) {
		if e.Type == "click" {
			fn()
		}
	}
	return b
}

func (c *Controls) CopyButton(key, text, label string) *ui.Node {
	name := "copy"
	if c.copied[key] > c.Chat.Now() {
		name = "check"
	}
	b := button("icon-button", func() {
		c.Chat.Copy(text, label)
		if c.copied == nil {
			c.copied = map[string]int64{}
		}
		c.copied[key] = c.Chat.Now() + 1500
	}, icons.New(name, 14, ""))
	b.Attr["title"] = "Copy"
	return b
}

func class(scope string) string {
	if lang, ok := strings.CutPrefix(scope, "language:"); ok {
		return "language-" + lang
	}
	parts := strings.Split(scope, ".")
	cls := "hljs-" + parts[0]
	for i, p := range parts[1:] {
		cls += " " + p + strings.Repeat("_", i+1)
	}
	return cls
}

func Source(lang, source string) *ui.Node {
	cls := ""
	if lang != "" {
		cls = "hljs language-" + lang
	}
	n := ui.El("code", cls)
	stack := []*ui.Node{n}
	for _, t := range Highlight(lang, source) {
		common := 0
		for common < len(t.Scopes) && common+1 < len(stack) && stack[common+1].Cls == class(t.Scopes[common]) {
			common++
		}
		stack = stack[:common+1]
		for _, scope := range t.Scopes[common:] {
			child := ui.El("span", class(scope))
			stack[len(stack)-1].Add(child)
			stack = append(stack, child)
		}
		// Adjacent emitter leaves become one DOM text node.
		parent := stack[len(stack)-1]
		if i := len(parent.Kids); i > 0 && parent.Kids[i-1].IsText {
			parent.Kids[i-1].Text += t.Text
		} else {
			parent.Add(ui.Text(t.Text))
		}
	}
	return n
}

func (c *Controls) Block(key, lang, source string, writing bool, pre *ui.Node) *ui.Node {
	header := ui.El("div", "code-header", ui.El("span", "code-language", ui.Text(cmp.Or(lang, "text"))))
	block := ui.El("div", "code-block", header)
	block.Key = key
	preview := lang == "html" || lang == "svg"
	id := "source:" + key
	if preview {
		tabs := ui.El("div", "segmented")
		for _, label := range []string{"Rendered", "Source"} {
			sourceTab := label == "Source"
			cls := ""
			if c.Chat.Open[id] == sourceTab {
				cls = "active"
			}
			tabs.Add(button(cls, func() { c.Chat.Open[id] = sourceTab }, ui.Text(label)))
		}
		header.Add(tabs)
	}
	header.Add(c.CopyButton(key, source, ""))
	if preview && !c.Chat.Open[id] {
		if writing {
			lines := 0
			if source != "" {
				lines = strings.Count(source, "\n") + 1
			}
			label := "lines"
			if lines == 1 {
				label = "line"
			}
			return block.Add(ui.El("div", "preview-pending", icons.New("pencil-line", 15, ""), ui.El("span", "", ui.Text("Writing "), ui.Text(strings.ToUpper(lang)), ui.Text("…")), ui.El("span", "preview-pending-lines", ui.Text(fmt.Sprint(lines)), ui.Text(" "), ui.Text(label))))
		}
		if c.Preview != nil {
			if view := c.Preview(key, lang, source); view != nil {
				// A rendered SVG is an image within the padded preview.
				// Frame styling belongs only to embedded HTML documents.
				if lang == "svg" && view.Cls == "svg-preview" && len(view.Kids) == 1 {
					if img := view.Kids[0]; img.Tag == "img" && img.Cls == "html-frame" {
						img.Cls = ""
					}
				}
				return block.Add(view)
			}
		}
	}
	pre.Content = paint.Layer(func(n *ui.Node) bool { return n.MaxScrollX > 0 })
	return block.Add(pre)
}
