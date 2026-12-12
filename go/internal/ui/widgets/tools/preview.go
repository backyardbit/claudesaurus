//go:build darwin && skia

package tools

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
)

// staticPage is a non-interactive fallback for hosts without an embedded
// browser. Only text and basic document typography cross the preview boundary.
// In particular no page classes, script, links or URLs enter the host tree.
func staticPage(source string) *ui.Node {
	frame := ui.El("iframe", "html-frame")
	frame.Inline = map[string]string{"display": "block", "min-height": "48px", "max-height": "640px", "overflow": "auto", "background": "white", "padding": "12px", "color": "black", "line-height": "1.5"}
	frame.Attr = map[string]string{"title": "HTML preview", "sandbox": "allow-scripts allow-forms", "srcdoc": source}
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return frame
	}
	var visit func(*ui.Node, *html.Node)
	visit = func(parent *ui.Node, n *html.Node) {
		if n.Type == html.TextNode {
			if strings.TrimSpace(n.Data) != "" || parent.Tag == "pre" {
				parent.Add(ui.Text(n.Data))
			}
			return
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head", "script", "style", "template", "iframe", "object", "noscript":
				return
			case "h1", "h2", "h3", "h4", "p", "pre", "div", "span", "strong", "b", "table", "tbody", "thead", "tfoot", "tr", "td", "th", "br", "ul", "ol", "li":
				child := ui.El(n.Data, "")
				child.Inline = map[string]string{}
				if strings.HasPrefix(n.Data, "h") || n.Data == "b" || n.Data == "strong" || n.Data == "th" {
					child.Inline["font-weight"] = "700"
				}
				for _, a := range n.Attr {
					if a.Key == "style" {
						typography(child.Inline, a.Val)
					}
				}
				parent.Add(child)
				parent = child
			}
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			visit(parent, ch)
		}
	}
	visit(frame, doc)
	return frame
}

func typography(style map[string]string, decl string) {
	px := func(v string) (float64, bool) {
		s, ok := strings.CutSuffix(v, "px")
		x, err := strconv.ParseFloat(s, 64)
		return x, (ok || v == "0") && err == nil && x >= 0 && x <= 1024
	}
	for _, rule := range strings.Split(decl, ";") {
		name, value, ok := strings.Cut(rule, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		fields := strings.Fields(value)
		switch name {
		case "font", "font-weight", "font-size":
			for _, v := range fields {
				if x, ok := px(v); ok && x >= 1 {
					style["font-size"] = v
					if name == "font" {
						// The font shorthand resets line-height to normal.
						style["line-height"] = strconv.FormatFloat(math.Round(1.18*x)/x, 'g', -1, 64)
					}
				} else if w, err := strconv.Atoi(v); err == nil && w >= 100 && w <= 900 {
					style["font-weight"] = v
				}
			}
		case "padding", "margin":
			valid := len(fields) > 0 && len(fields) <= 4
			for _, v := range fields {
				if _, ok := px(v); !ok {
					valid = false
				}
			}
			if valid {
				style[name] = strings.Join(fields, " ")
			}
		}
	}
}
