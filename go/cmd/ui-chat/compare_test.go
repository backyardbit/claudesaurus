//go:build darwin && skia && native

package main

import (
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
)

func TestGeometryMatchesAcrossWrappers(t *testing.T) {
	rect := [4]float64{1, 2, 3, 4}
	expected := &oracle{Tag: "span", Box: rect, Children: []*oracle{
		{Text: "name", Lines: [][4]float64{rect}},
		{Text: "different", Lines: [][4]float64{rect}},
		{Tag: "button", Box: rect},
	}}
	row := func() *ui.Node {
		text := ui.Text("name")
		text.Frags = []layout.Frag{{X: 2, Y: 4, W: 6, H: 8}}
		n := ui.El("span", "", text)
		n.X, n.Y, n.W, n.H = 2, 4, 6, 8
		return n
	}
	root := ui.El("div", "", row(), row())
	var strict counts
	strict.check(root, expected)
	if strict.exact != 0 || strict.runs != 0 {
		t.Fatal("strict comparison ignored wrapper")
	}
	b, total, r, lines := geometryMatches(root, expected)
	if b != 1 || total != 2 || r != 1 || lines != 2 {
		t.Fatalf("duplicate or mismatched geometry counted: %d/%d boxes and %d/%d runs", b, total, r, lines)
	}
}

func TestFormulaSlotChecksOnlyOuterBox(t *testing.T) {
	for _, class := range []string{"katex", "katex-display"} {
		t.Run(class, func(t *testing.T) {
			box := [4]float64{1, 2, 3, 4}
			o := &oracle{Tag: "span", Cls: class, Box: box, Children: []*oracle{
				{Tag: "span", Cls: "katex-html", Box: box, Children: []*oracle{{Text: "x", Lines: [][4]float64{box}}}},
			}}
			n := ui.El("span", class, ui.El("span", "katex"))
			n.X, n.Y, n.W, n.H = 2, 4, 6, 8
			var c counts
			c.check(n, o)
			if c != (counts{boxes: 1, exact: 1}) {
				t.Fatalf("inner DOM counted: %+v", c)
			}
			if b, total, r, lines := geometryMatches(n, o); b != 1 || total != 1 || r != 0 || lines != 0 {
				t.Fatalf("geometry %d/%d, runs %d/%d", b, total, r, lines)
			}
			n.W += 0.5
			c = counts{}
			c.check(n, o)
			if c != (counts{boxes: 1}) {
				t.Fatalf("outer width ignored: %+v", c)
			}
			o.Cls = "katex-error"
			c = counts{}
			c.check(n, o)
			if c.boxes != 2 || c.lines != 1 {
				t.Fatal("non-formula descendants skipped")
			}
		})
	}
}
