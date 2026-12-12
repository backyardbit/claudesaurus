//go:build darwin && skia && cef

package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

func TestFences(t *testing.T) {
	const bundle = "../../internal/page/cef/out/ui-media.app/Contents/MacOS/ui-media"
	if _, err := os.Stat(bundle); err != nil {
		t.Skip("build ui-media.app first")
	}
	const golden = "../../../spec/golden/"
	read := func(path string) []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	fixture := func(name string) string {
		var v struct{ Messages []json.RawMessage }
		if err := json.Unmarshal(read(golden+"fixtures/"+name+".json"), &v); err != nil {
			t.Fatal(err)
		}
		for _, raw := range v.Messages {
			var pair []json.RawMessage
			if json.Unmarshal(raw, &pair) != nil || len(pair) != 2 {
				continue
			}
			var msg struct {
				Update struct{ Content struct{ Text string } }
			}
			if json.Unmarshal(pair[1], &msg) == nil && msg.Update.Content.Text != "" {
				return msg.Update.Content.Text
			}
		}
		t.Fatal(name)
		return ""
	}
	md := fixture("markdown")
	mock := strings.ReplaceAll(string(read("../../../src/ui/mock.ts")), "\\`", "`")
	fence := func(text, lang string) string {
		for _, block := range state.CodeBlocks(text, false) {
			if block.Language == lang {
				return "~~~" + lang + "\n" + block.Source + "\n~~~"
			}
		}
		t.Fatal(lang)
		return ""
	}
	conversation := fence(mock, "html")
	for _, tc := range []struct {
		name                 string
		p                    probe
		y, height, maxStatic int
	}{
		{"conversation", probe{Markdown: conversation}, 435, 128, 32},
		{"conversation-dark", probe{Markdown: conversation, Dark: true}, 435, 128, 32},
		{"conversation-jump-latest", probe{Markdown: conversation}, 971, 128, 32},
		{"conversation-jump-latest-dark", probe{Markdown: conversation, Dark: true}, 971, 128, 32},
		{"conversation-copied-toast", probe{Markdown: conversation}, 435, 128, 32},
		{"markdown-blocks", probe{Markdown: fence(md, "html")}, 323, 106, 32},
		{"markdown-html-source", probe{Markdown: fence(md, "html"), Source: true}, 276, 195, 11000},
		{"streaming-html", probe{Markdown: fixture("streaming-html"), Writing: true}, 295, 135, 1300},
		{"markdown-blocks", probe{Markdown: fence(md, "svg")}, 47, 186, 160},
		{"markdown-html-source", probe{Markdown: fence(md, "svg")}, 0, 186, 160},
	} {
		name := tc.name
		if strings.HasPrefix(tc.p.Markdown, "~~~svg") {
			name += "/svg"
		}
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "slot.png")
			cmd := exec.Command(bundle, "-assets", "../../../dist/ui/assets", "-probe", out)
			input, _ := json.Marshal(tc.p)
			cmd.Stdin = bytes.NewReader(input)
			if data, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, data)
			}
			load := func(path string) image.Image {
				img, err := png.Decode(bytes.NewReader(read(path)))
				if err != nil {
					t.Fatal(err)
				}
				return img
			}
			want, got := load(golden+tc.name+".png"), load(out)
			w, h := got.Bounds().Dx(), got.Bounds().Dy()
			if w != 1506 || h != tc.height {
				t.Fatalf("unexpected slot %dx%d, want 1506x%d", w, h, tc.height)
			}
			// Compare just the visible part of clipped previews. The jump
			// pill is a shell overlay, and the canvas is animated independently.
			var canvas, overlay image.Rectangle
			if strings.HasPrefix(tc.name, "conversation") {
				// mock.ts has a 260x40 CSS pixel canvas beside the button.
				canvas = image.Rect(282, 24, 802, 104)
			}
			if strings.Contains(tc.name, "jump-latest") {
				overlay = image.Rect(650, 0, 860, 59)
				h = min(h, 59)
			}
			diff := 0
			bounds := image.Rectangle{}
			static, strong := 0, 0
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					a, b, c, _ := want.At(x+47, y+tc.y).RGBA()
					d, e, f, _ := got.At(x, y).RGBA()
					if a != d || b != e || c != f {
						diff++
						if !image.Pt(x, y).In(canvas) && !image.Pt(x, y).In(overlay) {
							static++
						}
						if max(a, d)-min(a, d) > 257 || max(b, e)-min(b, e) > 257 || max(c, f)-min(c, f) > 257 {
							strong++
						}
						bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			if static > tc.maxStatic || tc.p.Source && strong > 32 {
				t.Errorf("slot regression: %d static (limit %d), %d above one level", static, tc.maxStatic, strong)
			}
			t.Logf("%dx%d diff %d outside canvas/overlay %d above one level %d bounds %v", w, h, diff, static, strong, bounds)
		})
	}
}
