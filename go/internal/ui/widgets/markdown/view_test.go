//go:build darwin && skia

package markdown

import (
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

func TestWrappedInlineSlices(t *testing.T) {
	env, err := style.Load("../../../../../dist/ui/assets")
	if err != nil {
		t.Fatal(err)
	}
	body := Renderer{}.Render("test", "Prefix `one two three four five six seven eight nine ten eleven twelve` suffix\n\nPrefix [one two three four five six seven eight nine ten eleven twelve](https://example.org)", false)
	root := ui.El("html", "", ui.El("body", "", body))
	scene := ui.Scene{Root: root, Env: env, Zoom: 2, Backend: paint.CPU}
	defer scene.Close()
	if _, _, _, err := scene.Frame(360, 600, time.Time{}); err != nil {
		t.Fatal(err)
	}
	for i, tag := range []string{"code", "a"} {
		n := body.Kids[i].Kids[1]
		line := n.Kids[0].Frags
		if n.Tag != tag || len(line) < 3 || len(n.Slices) != len(line) {
			t.Fatalf("%s slices %v fragments %v", n.Tag, n.Slices, line)
		}
		for j, r := range n.Slices {
			f := line[j]
			if r.W <= 0 || n.X+r.X+r.W > body.X+body.W || n.Y+r.Y > f.Y || n.Y+r.Y+r.H < f.Y+f.H {
				t.Fatalf("%s: invalid slice %v around %v", tag, r, f)
			}
			if j > 0 && n.X+r.X != f.X || j < len(line)-1 && n.X+r.X+r.W != f.X+f.W {
				t.Fatalf("padding on interior edge %v %v", r, f)
			}
		}
		for hit := ui.Hit(root, int(n.X+1), int(line[0].Y+1)); hit != nil; hit = hit.Parent {
			if hit == n {
				t.Fatalf("hit %s outside first slice", tag)
			}
		}
	}
}
