//go:build darwin && skia

package pr

import (
	api "github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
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

func TestWrapCount(t *testing.T) {
	for _, tc := range []struct {
		text       string
		cols, want int
	}{
		{"", 5, 1}, {"one two three", 7, 2}, {"ab cd ef", 4, 3}, {"a\tb\tc", 4, 2}, {"abcdefghij", 5, 2}, {"éüè", 3, 1}, {"hello  ", 5, 1},
	} {
		if got := wrapCount(tc.text, tc.cols); got != tc.want {
			t.Errorf("%q width %d got %d want %d", tc.text, tc.cols, got, tc.want)
		}
	}
}

func TestThreadExpansion(t *testing.T) {
	p := Viewer{Page: &state.PRPage{}, folded: map[string]bool{}}
	for _, resolved := range []bool{false, true} {
		th := api.ReviewThread{ID: "t", IsResolved: resolved}
		render := func() *ui.Node {
			n := box("")
			p.thread(n, th, state.PRView{})
			return n.Kids[0].Kids[0]
		}
		card := render()
		if (len(card.Kids) > 1) == resolved {
			t.Fatal("only unresolved threads start expanded")
		}
		card.Kids[0].Kids[1].Handler(&ui.Event{Type: "click"})
		if (len(render().Kids) > 1) != resolved {
			t.Fatal("thread open/close did not persist")
		}
		clear(p.folded)
	}
}
