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
