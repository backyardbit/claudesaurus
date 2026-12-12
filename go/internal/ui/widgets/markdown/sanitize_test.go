package markdown

import (
	"strings"
	"testing"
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
