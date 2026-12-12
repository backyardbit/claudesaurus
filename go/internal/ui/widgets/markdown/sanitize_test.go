package markdown

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestSanitize(t *testing.T) {
	root := parse(`<div onclick="x" id="a" style="x"><script>unsafe</script><unknown>ok</unknown><a href="jav&#x61;script:bad">link</a><img src="file:///x"><img src="data:x"><input type="text"><code class="bad math-inline language-go">ok</code></div>`)
	n := root.children[0]
	c := n.children
	if n.content() != "oklinkok" || len(n.attr) != 1 || n.attr["id"] != "user-content-a" || c[1].attr["href"] != "" || c[2].attr["src"] != "file:///x" || c[3].attr["src"] != "" || c[4].attr["type"] != "checkbox" || c[5].attr["class"] != "math-inline language-go" {
		t.Fatalf("%+v", n)
	}
	if _, ok := c[4].attr["disabled"]; !ok {
		t.Error("interactive input")
	}
}

func TestGFM(t *testing.T) {
	n := parse("- [x] done\n\n|a|b|\n|--|--:|\n|1|2|\n\n~~old~~ <kbd>K</kbd>")
	var tags []string
	var walk func(*element)
	walk = func(n *element) {
		tags = append(tags, n.tag)
		for _, c := range n.children {
			walk(c)
		}
	}
	walk(n)
	for _, want := range strings.Fields("input table th td del kbd") {
		if !strings.Contains(strings.Join(tags, " "), want) {
			t.Error(want, tags)
		}
	}
}

func TestMathPreservesTeX(t *testing.T) {
	n := parse(`$x_1 = \alpha$ and ` + "\u0060$5\u0060")
	if n.content() != `x_1 = \alpha and $5`+"\n" {
		t.Fatal(n.content())
	}
}

// Generated from hast-util-from-html, Markdown.tsx's rehype-sanitize schema,
// react-markdown's URL transform, and hast-util-to-html, in that order.
func TestSanitizerOracle(t *testing.T) {
	b, err := os.ReadFile("sanitize.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Input, Output string }
	if err = json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 152 {
		t.Fatal(len(cases))
	}
	for _, tc := range cases {
		got, want := fragment(tc.Input), oracleFragment(t, tc.Output)
		if !reflect.DeepEqual(got, want) {
			dump := func(root *element) string {
				var s strings.Builder
				var walk func(*element)
				walk = func(e *element) {
					fmt.Fprint(&s, e.tag, e.attr, e.text)
					for _, k := range e.children {
						walk(k)
					}
				}
				walk(root)
				return s.String()
			}
			t.Errorf("%s got %s want %s", tc.Input, dump(got), dump(want))
		}
	}
}

func oracleFragment(t *testing.T, input string) *element {
	nodes, err := html.ParseFragment(strings.NewReader(input), &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		t.Fatal(err)
	}
	var convert func(*html.Node) *element
	convert = func(n *html.Node) *element {
		if n.Type == html.TextNode {
			return &element{text: n.Data}
		}
		e := &element{tag: n.Data, attr: map[string]string{}}
		for _, a := range n.Attr {
			e.attr[a.Key] = a.Val
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			e.children = append(e.children, convert(k))
		}
		return e
	}
	root := &element{tag: "div"}
	for _, n := range nodes {
		root.children = append(root.children, convert(n))
	}
	return root
}
