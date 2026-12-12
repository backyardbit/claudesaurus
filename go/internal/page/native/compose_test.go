//go:build darwin && skia && native

package native

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/fixture"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

func TestChatComposition(t *testing.T) {
	var sent []protocol.UiMessage
	b := Bridge{Send: func(ch string, values ...any) {
		if ch != page.ChannelUI {
			t.Fatalf("unexpected channel %q", ch)
		}
		sent = append(sent, values[0].(protocol.UiMessage))
	}}
	d := Compose(page.Options{HTML: "ui/index.html"}, b).(*Document)
	defer d.Close()
	if len(sent) != 1 || sent[0].MessageType() != "ready" {
		t.Fatalf("startup %v", sent)
	}
	f, err := fixture.LoadChat("../../../../spec/golden/fixtures", "session")
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range f.Messages {
		d.Post(page.ChannelMain, step.Message)
	}
	env, err := style.Load("../../../../dist/ui/assets")
	if err != nil {
		t.Fatal(err)
	}
	scene := ui.Scene{Zoom: 2, Env: env}
	defer scene.Close()
	d.Attach(&scene)
	d.Viewport(800, 600, false)
	scene.Update(d.Tree())
	scene.Handle(term.PasteEvent{Text: "hello"})
	scene.Handle(term.KeyEvent{Key: "enter"})
	if prompt, ok := sent[len(sent)-1].(protocol.UiPrompt); !ok || prompt.Text != "hello" {
		t.Fatalf("submission %v", sent)
	}
}

func TestViewerRoots(t *testing.T) {
	for _, tc := range []struct{ name, ch, op string }{{"pr", page.ChannelPR, "target"}, {"projects", page.ChannelProjects, "start"}} {
		t.Run(tc.name, func(t *testing.T) {
			invoked := false
			b := Bridge{Typed: func(ch string, done func(any, error), args ...any) {
				if ch != tc.ch {
					t.Fatalf("called %s", ch)
				}
				if args[0] == tc.op {
					invoked = true
				}
			}}
			d := Compose(page.Options{HTML: tc.name + "/index.html"}, b).(*Document)
			defer d.Close()
			d.Viewport(510, 600, true)
			root := d.Tree()
			if root.Attr["data-native-page"] != tc.name || !invoked {
				t.Fatalf("root %v, invoked %v", root.Attr, invoked)
			}
			if d.Projects != nil {
				d.Post(page.ChannelProjectsFocus, json.RawMessage("true"))
				if !d.Projects.Page.Focused || d.Projects.Page.Width != 510 {
					t.Fatal("projects did not receive focus and size")
				}
			}
		})
	}
}

func TestImageSources(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a b.png")
	if err := os.WriteFile(path, []byte("picture"), 0600); err != nil {
		t.Fatal(err)
	}
	load := imageLoader(page.Options{PagesDir: dir, HTML: "index.html"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("picture")) }))
	defer server.Close()
	for _, src := range []string{"a%20b.png", "file://" + path, server.URL} {
		data, err := load(t.Context(), src)
		if err != nil || string(data) != "picture" {
			t.Fatalf("%s %s %v", src, data, err)
		}
	}
	for _, src := range []string{"file://remote/file", ".", "ftp://example.org/a"} {
		if _, err := load(t.Context(), src); err == nil {
			t.Fatalf("accepted %s", src)
		}
	}
}

func TestChatScrollbarGutter(t *testing.T) {
	env, err := style.Load("../../../../dist/ui/assets")
	if err != nil {
		t.Fatal(err)
	}
	d := Compose(page.Options{HTML: "ui/index.html"}, Bridge{}).(*Document)
	defer d.Close()
	scene := ui.Scene{Zoom: 2, Env: env}
	defer scene.Close()
	d.Attach(&scene)
	d.Viewport(800, 600, false)
	scroller := ui.El("div", "scroller")
	scroller.Inline = map[string]string{"height": "120px", "width": "800px", "flex": "none"}
	content := ui.El("div", "")
	content.Inline = map[string]string{"height": "600px"}
	scroller.Add(content)
	scene.Update(ui.El("html", "", ui.El("body", "", scroller)))
	for _, test := range []struct {
		height string
		width  float64
	}{{"600px", 790}, {"60px", 800}} {
		content.Inline["height"] = test.height
		if _, _, _, err := scene.Frame(1600, 1200, time.Now()); err != nil {
			t.Fatal(err)
		}
		if content.W != test.width*2 {
			t.Fatalf("height %s, client width %g, want %g", test.height, content.W/2, test.width)
		}
	}
}
