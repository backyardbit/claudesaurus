//go:build darwin && skia && native

package main

import (
	"fmt"
	"image"
	"math"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
)

// isolate measures the flow around foreign widgets. Keep each outer box
// in the comparison but omit its descendants and pixels. No positions
// are passed to layout.
func isolate(root *oracle) (shell.Slots, []image.Rectangle) {
	var omit []image.Rectangle
	sizes := map[string][]*oracle{}
	var visit func(*oracle)
	visit = func(o *oracle) {
		switch o.Cls {
		case "composer-wrap", "svg-preview", "html-frame", "katex", "katex-display", "card video-problem":
			sizes[o.Cls] = append(sizes[o.Cls], o)
			x, y, w, h := o.Box[0], o.Box[1], o.Box[2], o.Box[3]
			omit = append(omit, image.Rect(int(math.Floor(2*x)), int(math.Floor(2*y)), int(math.Ceil(2*(x+w))), int(math.Ceil(2*(y+h)))))
			o.Children = nil
		default:
			for _, k := range o.Children {
				visit(k)
			}
		}
	}
	visit(root)
	next := map[string]int{}
	box := func(cls string) *ui.Node {
		list := sizes[cls]
		if len(list) == 0 {
			return nil
		}
		o := list[next[cls]%len(list)]
		next[cls]++
		n := ui.El(o.Tag, cls)
		n.Replaced = true
		n.IW, n.IH = o.Box[2], o.Box[3]
		n.Inline = map[string]string{"display": "block", "width": fmt.Sprint(n.IW, "px"), "height": fmt.Sprint(n.IH, "px")}
		if cls == "katex-display" {
			n.Inline["margin"] = "1em 0"
		}
		if cls == "katex" {
			// KaTeX uses an inline font box with descent below the baseline.
			n.Replaced = false
			n.Inline["display"] = "inline-block"
			n.Inline["line-height"] = "0"
			n.Inline["margin-bottom"] = "1.7734375px"
			strut := ui.El("span", "")
			strut.Replaced = true
			strut.IH = 16.5
			n.Add(strut)
		}
		return n
	}
	var s shell.Slots
	s.Composer = func(state.ChatView) *ui.Node { return box("composer-wrap") }
	s.Media.Math = func(_ string, display bool) *ui.Node {
		if display {
			return box("katex-display")
		}
		return box("katex")
	}
	s.Media.Video = func(string, string) *ui.Node { return box("card video-problem") }
	s.Preview = func(_, lang, _ string) *ui.Node {
		if lang == "svg" {
			return box("svg-preview")
		}
		return box("html-frame")
	}
	return s, omit
}
