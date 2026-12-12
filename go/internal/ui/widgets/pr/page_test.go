//go:build darwin && skia

package pr

import (
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
)

func TestEditReplacesReadOnlyContent(t *testing.T) {
	p := Viewer{drafts: map[string]string{}}
	saved := ""
	render := func() *ui.Node {
		n := row(label("original"))
		p.edit(n, "title", "original", func(s string) { saved = s })
		return n
	}
	click := func(n *ui.Node) { n.Handler(&ui.Event{Type: "click"}) }
	pencil := render().Kids[1]
	pencil.FocusVisible = true
	pencil.BeforeScroll(pencil)
	if pencil.S.Opacity != 1 {
		t.Fatal("keyboard focus must reveal edit button")
	}
	click(pencil)
	n := render()
	if len(n.Kids) != 1 || n.Kids[0].Kids[0].Attr["role"] != "textbox" || p.drafts["edit:title"] != "original" {
		t.Fatal("edit should replace title with populated field")
	}
	click(n.Kids[0].Kids[1].Kids[0])
	if saved != "" || len(p.drafts) != 0 {
		t.Fatal("cancel should discard the draft")
	}
	click(render().Kids[1])
	p.drafts["edit:title"] = "changed"
	click(render().Kids[0].Kids[1].Kids[1])
	if saved != "changed" || len(p.drafts) != 0 {
		t.Fatal("save should submit draft and exit edit mode")
	}
}
