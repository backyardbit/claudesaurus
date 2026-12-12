//go:build darwin && skia

package timeline

import (
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
)

func TestCompactionDisclosure(t *testing.T) {
	env, err := style.Load("../../../../../dist/ui/assets")
	if err != nil {
		t.Fatal(err)
	}
	chat := state.NewChat(nil)
	r := Renderer{Renderer: markdown.Renderer{Controls: &code.Controls{Chat: chat}}}
	row := state.Row{Kind: "compaction", Key: "compaction:test", Children: []state.Row{{Label: "Summary", Text: "Details"}}}
	details := r.row(row).Kids[1]
	summary := details.Kids[0]
	root := el("html", "", el("body", "", details.Parent))
	scene := ui.Scene{Root: root, Env: env, Zoom: 2, Backend: paint.CPU}
	defer scene.Close()
	if _, _, _, err := scene.Frame(1490, 320, time.Time{}); err != nil {
		t.Fatal(err)
	}
	// Chromium places the first glyph after independently rounding the
	// disclosure triangle and gap in the centered line.
	frag := summary.Kids[0].Frags[0]
	if frag.X-summary.X != 696.921875 {
		t.Fatalf("summary offset %g, width %g", frag.X-summary.X, summary.W)
	}
	if details.H != summary.H || details.Kids[1].S.Visibility != "hidden" {
		t.Fatal("closed details exposed its body")
	}
	summary.Handler(&ui.Event{Type: "click"})
	row.Expanded = chat.Open[row.Key]
	if d := r.row(row).Kids[1]; !row.Expanded || len(d.Kids) != 2 || d.Kids[1].Inline["visibility"] == "hidden" || d.Kids[1].Cls != "compaction-summary" {
		t.Fatal("summary did not expand")
	}
}
