//go:build darwin && skia

package shell

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
)

func TestImageHost(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 6, 4))); err != nil {
		t.Fatal(err)
	}
	queue := make(chan func(), 2)
	requests := make(chan string, 2)
	a := New(state.NewChat(nil), Slots{
		Schedule:  func(f func()) { queue <- f },
		LoadImage: func(ctx context.Context, src string) ([]byte, error) { requests <- src; return buf.Bytes(), nil },
		Media: markdown.Media{Image: func(src, alt, title string) *ui.Node {
			if src == "custom" {
				return ui.El("img", "custom")
			}
			return nil
		}},
	})
	defer a.Close()
	r := markdown.Renderer{Media: a.media()}
	if r.Picture("custom", "", "").Cls != "custom" {
		t.Fatal("custom image was bypassed")
	}
	for range 2 {
		if got := r.Picture("art.png", "alt", "title"); got.Replaced || got.Kids[0].Text != "alt" {
			t.Fatal("expected fallback during load")
		}
	}
	select {
	case f := <-queue:
		f()
	case <-time.After(2 * time.Second):
		t.Fatal("image not scheduled")
	}
	first, second := r.Picture("art.png", "one", ""), r.Picture("art.png", "two", "")
	if first == second || first.Attr["alt"] != "one" || second.Attr["alt"] != "two" || first.IW != 6 || first.IH != 4 || !second.Replaced || len(requests) != 1 || <-requests != "art.png" {
		t.Fatal("image cache or request mismatch")
	}
}
