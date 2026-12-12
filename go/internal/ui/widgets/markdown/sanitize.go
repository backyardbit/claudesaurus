// Package markdown converts GFM and raw HTML to a sanitized tree before
// handing any URLs, classes or source to native controls.
package markdown

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gp "github.com/yuin/goldmark/parser"
	gh "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var markdownParser = goldmark.New(goldmark.WithParserOptions(gp.WithInlineParsers(util.Prioritized(mathParser{}, 150))), goldmark.WithExtensions(extension.Linkify, extension.Strikethrough, extension.TaskList, extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)), extension.Footnote), goldmark.WithRendererOptions(gh.WithUnsafe()))

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, k := range strings.Fields(s) {
		m[k] = true
	}
	return m
}

// hast-util-sanitize 5.0.2 defaultSchema, with Markdown.tsx overrides.
// Property names here are HTML spellings after the HTML5 tokenizer.
var tags = set("a b blockquote br code dd del details div dl dt em h1 h2 h3 h4 h5 h6 hr i img input ins kbd li ol p picture pre q rp rt ruby s samp section source span strike strong sub summary sup table tbody td tfoot th thead tr tt ul var")
var tableOnly = set("tbody td th thead tfoot tr")
var global = set("abbr accept accept-charset accesskey action align alt axis border cellpadding cellspacing char charoff charset checked clear colspan color cols compact coords datetime dir enctype frame hspace headers height hreflang for id ismap itemprop label lang maxlength media method multiple name nohref noshade nowrap open prompt readonly rev rowspan rows rules scope selected shape size span start summary tabindex title usemap valign value width")
var aria = set("a dl img ol summary table ul")
var specific = map[string]map[string]bool{
	"a": set("data-footnote-backref data-footnote-ref href"), "blockquote": set("cite"), "del": set("cite"), "div": set("itemscope itemtype"), "img": set("longdesc src"), "ins": set("cite"), "q": set("cite"), "section": set("data-footnotes"), "source": set("srcset"),
}
var classes = map[string]string{"a": "data-footnote-backref", "h2": "sr-only", "li": "task-list-item", "ol": "contains-task-list", "ul": "contains-task-list", "section": "footnotes"}
var protocols = map[string]map[string]bool{
	"cite": set("http https"), "href": set("http https irc ircs mailto xmpp"), "longdesc": set("http https"), "src": set("http https file"),
}

func attrs(n *html.Node) map[string]string {
	out := map[string]string{}
	for _, a := range n.Attr {
		k, v := a.Key, a.Val
		if a.Namespace != "" {
			continue
		}
		switch {
		case k == "class":
			var allowed []string
			for _, name := range strings.Fields(v) {
				if name == classes[n.Data] || n.Data == "code" && (name == "math-inline" || name == "math-display" || strings.HasPrefix(name, "language-") && len(name) > 9) {
					allowed = append(allowed, name)
				}
			}
			if classes[n.Data] != "" || n.Data == "code" {
				out[k] = strings.Join(allowed, " ")
			}
			continue
		case n.Data == "pre" && k == "data-fence" && v == "open":
		case aria[n.Data] && (k == "aria-describedby" || k == "aria-label" || k == "aria-labelledby"):
		case global[k] || specific[n.Data][k]:
		default:
			continue
		}
		if allowed := protocols[k]; allowed != nil {
			if i := strings.IndexAny(v, ":/?#"); i >= 0 && v[i] == ':' {
				if !allowed[v[:i]] {
					continue
				}
				if v[:i] == "file" && !strings.HasPrefix(v, "file://") {
					v = ""
				}
			}
		}
		if k == "name" || k == "id" || k == "aria-describedby" || k == "aria-labelledby" {
			parts := []string{v}
			if strings.HasPrefix(k, "aria-") {
				parts = strings.Fields(v)
			}
			for i := range parts {
				parts[i] = "user-content-" + parts[i]
			}
			v = strings.Join(parts, " ")
		}
		out[k] = v
	}
	if n.Data == "input" {
		out["disabled"] = ""
		out["type"] = "checkbox"
	}
	return out
}

type element struct {
	tag, text string
	attr      map[string]string
	children  []*element
}

func (e *element) content() string {
	var b strings.Builder
	var walk func(*element)
	walk = func(n *element) {
		b.WriteString(n.text)
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(e)
	return b.String()
}

func parse(source string) *element {
	root := &element{tag: "div"}
	var buf bytes.Buffer
	if err := markdownParser.Convert([]byte(source), &buf); err != nil {
		return root
	}
	return fragment(buf.String())
}

func fragment(input string) *element {
	root := &element{tag: "div"}
	nodes, err := html.ParseFragment(strings.NewReader(input), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return root
	}
	var visit func(*element, *html.Node, bool)
	visit = func(parent *element, n *html.Node, table bool) {
		switch n.Type {
		case html.TextNode:
			parent.children = append(parent.children, &element{text: n.Data})
		case html.ElementNode:
			if n.Data == "script" {
				return
			}
			if tags[n.Data] && (table || !tableOnly[n.Data]) {
				el := &element{tag: n.Data, attr: attrs(n)}
				parent.children = append(parent.children, el)
				parent = el
			}
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				visit(parent, child, table || n.Data == "table")
			}
		}
	}
	for _, n := range nodes {
		visit(root, n, false)
	}
	return root
}
