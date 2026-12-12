//go:build darwin && skia

package markdown

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
)

type Media struct {
	Math  func(tex string, display bool) *ui.Node
	Video func(src, title string) *ui.Node
	Image func(src, alt, title string) *ui.Node
}
type Renderer struct {
	*code.Controls
	Media
}

func lang(e *element) string {
	for _, c := range strings.Fields(e.attr["class"]) {
		if l, ok := strings.CutPrefix(c, "language-"); ok {
			return l
		}
	}
	return ""
}

func (r Renderer) Render(key, text string, streaming bool) *ui.Node {
	return r.Normalized(key, state.NormalizeMath(text), streaming)
}

// Normalized accepts the already normalized text from state.Row.
func (r Renderer) Normalized(key, text string, streaming bool) *ui.Node {
	blocks := state.CodeBlocks(text, streaming)
	index := 0
	listDepth := 0
	var build func(*element, string) *ui.Node
	build = func(e *element, parent string) *ui.Node {
		if e.tag == "" {
			return ui.Text(e.text)
		}
		a := e.attr
		cls := a["class"]
		n := ui.El(e.tag, cls)
		n.Attr = a
		switch e.tag {
		case "a":
			href := a["href"]
			n.Attr = map[string]string{"href": href}
			n.Cls = ""
			if href != "" {
				n.Attr["title"] = href + " (click to copy)"
				n.Handler = func(ev *ui.Event) {
					if ev.Type == "click" {
						ev.PreventDefault = true
						r.Chat.OpenLink(href)
					}
				}
			}
		case "img":
			src, alt, title := a["src"], a["alt"], a["title"]
			if state.IsVideo(src) && r.Video != nil {
				return r.Video(src, cmp.Or(title, alt))
			}
			return r.Picture(src, alt, title)
		case "input":
			n.Replaced, n.IW, n.IH = true, 13, 13
			n.Inline = map[string]string{"margin-left": "4px", "margin-top": "3px", "margin-bottom": "3px"}
			_, checked := a["checked"]
			n.Content = checkbox(checked)
		case "strong", "b":
			n.Inline = map[string]string{"font-weight": "700"}
		case "em", "i":
			n.Inline = map[string]string{"font-style": "italic"}
		case "del", "s", "strike":
			n.Inline = map[string]string{"display": "inline", "text-decoration": "line-through"}
		case "sup", "sub", "q", "var", "samp", "tt", "ins", "br", "picture":
			n.Inline = map[string]string{"display": "inline"}
		case "table":
			n.Inline = map[string]string{"width": "auto"}
		case "td", "th":
			if align := a["align"]; align == "right" || align == "center" {
				n.Inline = map[string]string{"text-align": align}
			}
		case "code":
			if r.Math != nil && (lang(e) == "math" || strings.Contains(cls, "math-inline") || strings.Contains(cls, "math-display")) {
				return r.Math(e.content(), parent == "pre" || strings.Contains(cls, "math-display"))
			}
			if parent == "pre" && lang(e) != "" {
				return code.Source(lang(e), e.content())
			}
		case "pre":
			if r.Math != nil && len(e.children) == 1 && lang(e.children[0]) == "math" {
				return r.Math(strings.TrimSuffix(e.content(), "\n"), true)
			}
		case "p":
			if len(e.children) == 1 && strings.Contains(e.children[0].attr["class"], "math-display") && r.Math != nil {
				return build(e.children[0], "p")
			}
		}
		if e.tag == "ol" || e.tag == "ul" {
			listDepth++
			defer func() { listDepth-- }()
		}
		for _, c := range e.children {
			if c.tag == "" && strings.TrimSpace(c.text) == "" && strings.Contains(c.text, "\n") && e.tag != "code" && e.tag != "pre" && e.tag != "p" {
				continue
			}
			child := build(c, e.tag)
			if child == nil {
				continue
			}
			if child.Tag == "input" && e.tag == "li" {
				n.Cls = "task-list-item"
			}
			if child.Cls == "task-list-item" && (e.tag == "ul" || e.tag == "ol") {
				n.Cls = "contains-task-list"
			}
			n.Add(child)
		}
		switch e.tag {
		case "blockquote":
			for i, k := range n.Kids {
				if k.Tag == "p" {
					k.Inline = map[string]string{}
					if i == 0 {
						k.Inline["margin-top"] = "0"
					}
					if i == len(n.Kids)-1 {
						k.Inline["margin-bottom"] = "0"
					}
				}
			}
		case "li":
			for i, k := range n.Kids {
				if i > 0 && (k.Tag == "ol" || k.Tag == "ul") {
					// The last nested list margin collapses through its parent.
					if i == len(n.Kids)-1 {
						k.Inline = map[string]string{"margin-bottom": "0"}
					}
					left := ui.El("anon", "", n.Kids[:i]...)
					n.Kids = append([]*ui.Node{left}, n.Kids[i:]...)
					left.Parent = n
					break
				}
			}
		case "ul", "ol":
			start, err := strconv.Atoi(a["start"])
			if err != nil {
				start = 1
			}
			for i, li := range n.Kids {
				if li.Tag != "li" {
					continue
				}
				marker := "•"
				if listDepth > 2 {
					marker = "▪"
				} else if listDepth == 2 {
					marker = "◦"
				}
				if e.tag == "ol" {
					marker = fmt.Sprintf("%d.", start)
					start++
				}
				li.Inline = map[string]string{"position": "relative"}
				if len(li.Kids) > 0 {
					last := li.Kids[len(li.Kids)-1]
					if last.Tag == "ul" || last.Tag == "ol" {
						li.Inline["margin-bottom"] = "0.75rem"
					}
				}
				if i == 0 {
					li.Inline["margin-top"] = "0"
				}
				if i == len(n.Kids)-1 {
					li.Inline["margin-bottom"] = "0"
				}
				li.Content = listMarker(marker)
			}
		case "pre":
			language := ""
			for _, k := range e.children {
				if k.tag == "code" {
					language = lang(k)
					break
				}
			}
			source := strings.TrimSuffix(e.content(), "\n")
			writing := streaming && a["data-fence"] == "open"
			if index < len(blocks) {
				writing = writing || blocks[index].Writing
			}
			id := fmt.Sprintf("%s:%d", key, index)
			index++
			return r.Block(id, language, source, writing, n)
		}
		return n
	}
	root := build(parse(text), "")
	root.Cls = "markdown"
	root.BeforeScroll = foregroundLayers
	return root
}

// Blink promotes horizontally scrolling source to its own layer. From
// that point, foreground runs compose over their backgrounds separately.
// Resolve once per reflow, after all descendant scroll ranges are known.
func foregroundLayers(root *ui.Node) {
	active := false
	for _, kid := range root.Kids {
		if kid.Cls == "code-block" && len(kid.Kids) == 2 && kid.Kids[1].Tag == "pre" {
			active = active || kid.Kids[1].MaxScrollX > 0
			for _, k := range kid.Kids {
				k.Content = foreground(active)
			}
		} else if kid.Tag == "p" {
			kid.Content = foreground(active)
		}
	}
}
func foreground(active bool) any {
	if !active {
		return nil
	}
	return paint.Layer(func(*ui.Node) bool { return true })
}
