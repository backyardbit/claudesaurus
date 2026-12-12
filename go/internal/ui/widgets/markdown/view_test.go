//go:build darwin && skia

package markdown

import (
	"encoding/base64"
	"net/url"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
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

func TestAttachmentDataURL(t *testing.T) {
	r := Renderer{Media: Media{Image: func(string, string, string) *ui.Node { t.Fatal("data image went to the host"); return nil }}}
	doc := `<svg width="320" height="120"><rect width="320" height="120" fill="red"/></svg>`
	for _, src := range []string{"DATA:image/svg+xml;BASE64,%20" + base64.RawStdEncoding.EncodeToString([]byte(doc)), "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(doc)), "data:image/svg+xml;charset=utf-8," + url.PathEscape(doc)} {
		n := r.Picture(src, "Attachment", "")
		if !n.Replaced || n.IW != 320 || n.IH != 120 || n.Content == nil {
			t.Fatalf("image was %gx%g, replaced %t", n.IW, n.IH, n.Replaced)
		}
	}
	if n := r.Picture("data:image/svg+xml;base64,?", "invalid", ""); n.Replaced || n.Kids[0].Text != "invalid" {
		t.Fatal("missing fallback")
	}
}

func TestSVGAttachmentSlot(t *testing.T) {
	const bg = `<rect width="100%" height="100%" fill="#0969da"/>`
	calls := 0
	r := Renderer{Controls: &code.Controls{Preview: func(key, lang, doc string) *ui.Node {
		calls++
		if key != "attachment:key" || lang != "svg" {
			t.Fatal(key, lang)
		}
		n := ui.El("img", "")
		n.Content = bitmap{}
		return ui.El("div", "svg-preview", n)
	}}}
	for _, background := range []string{"", bg, `<rect width="1" height="1"/>`, `<rect width="100%" height="100%" opacity="0.5"/>`} {
		doc := `<svg width="320" height="120">` + background + `<text>caption</text></svg>`
		n := r.Attachment("key", "data:image/svg+xml,"+url.PathEscape(doc))
		if _, ok := n.Content.(clippedImage); ok != (background == bg) {
			t.Fatalf("slot for %q: %t", background, ok)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestForegroundAfterCodeReflow(t *testing.T) {
	paragraph := ui.El("p", "")
	header, source := ui.El("div", "code-header"), ui.El("pre", "")
	block := ui.El("div", "code-block", header, source)
	tail := ui.El("p", "")
	root := ui.El("div", "markdown", paragraph, block, tail)
	for _, overflow := range []float64{0, 10, 0} {
		source.MaxScrollX = overflow
		foregroundLayers(root)
		if paragraph.Content != nil {
			t.Fatal("preceding paragraph got a new layer")
		}
		for _, n := range []*ui.Node{header, source, tail} {
			if layer, ok := n.Content.(paint.Layer); (ok && layer(n)) != (overflow > 0) {
				t.Fatalf("layer on %s at overflow %g", n.Tag, overflow)
			}
		}
	}
}
