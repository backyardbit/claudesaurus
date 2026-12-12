//go:build darwin && skia && cef

package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/htmlblock"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
)

// A probe renders an isolated fence through the real shell and returns its
// content box. Tests supply the existing fixture to avoid embedding scripts.
type probe struct {
	Markdown              string
	Source, Writing, Dark bool
}

func capture(assets, out string) error {
	var p probe
	if err := json.NewDecoder(os.Stdin).Decode(&p); err != nil {
		return err
	}
	env, err := style.Load(assets)
	if err != nil {
		return err
	}
	env.Dark = p.Dark
	// The streaming column reserves a full viewport below the reply,
	// so its scrollbar takes the gutter automatically. Short completed
	// probes need the production scrollport width supplied explicitly.
	width := 1580
	if p.Writing {
		width = 1600
	}
	scene := ui.Scene{Env: env, Zoom: 2, ScrollbarGutter: 10}
	defer scene.Close()
	dirty := make(chan struct{}, 1)
	wake := func() {
		select {
		case dirty <- struct{}{}:
		default:
		}
	}
	previews := htmlblock.Manager{Wake: wake}
	defer previews.Close()
	chat := state.NewChat(nil)
	chat.Items = []state.Item{{Kind: "assistant", ID: "probe", Text: p.Markdown}}
	chat.Running = p.Writing
	app := shell.New(chat, shell.Slots{Preview: previews.Preview})
	defer app.Close()
	if p.Source {
		app.Tree().Walk(func(n *ui.Node) {
			if n.Cls == "segmented" {
				button := n.Kids[1]
				button.Handler(&ui.Event{Current: button, Target: button, Type: "click"})
			}
		})
	}
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	// The compositor may send a full-sized frame with only the upper
	// part repainted during resize. For static fixtures wait for the
	// mailbox to go quiet, then consume its latest frame.
	var quiet <-chan time.Time
	firstSquare := -1
	wake()
	for {
		settled := false
		select {
		case <-deadline.C:
			return fmt.Errorf("no preview pixels")
		case <-dirty:
		case <-quiet:
			settled = true
			quiet = nil
		}
		scene.Update(app.Tree())
		frame, _, _, err := scene.Frame(width, 1200, time.Now())
		if err != nil {
			return err
		}
		previews.Sweep()
		var slot *ui.Node
		scene.Root.Walk(func(n *ui.Node) {
			if n.Cls == "svg-preview" || (n.Tag == "iframe" && strings.Contains(n.Cls, "html-frame")) || n.Cls == "preview-pending" || n.Tag == "pre" {
				slot = n
			}
		})
		if slot == nil {
			return fmt.Errorf("missing slot")
		}
		x, y, w, h := int(slot.X+.5), int(slot.Y+.5), int(slot.X+slot.W+.5)-int(slot.X+.5), int(slot.Y+slot.H+.5)-int(slot.Y+.5)
		if w <= 0 || h <= 0 || x < 0 || x+w > frame.Width || y < 0 || y+h > frame.Height {
			return fmt.Errorf("bad slot %d,%d %dx%d", x, y, w, h)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		ink, orange := 0, 0
		square := w
		for j := 0; j < h; j++ {
			for i := 0; i < w; i++ {
				a := (j+y)*frame.Stride + 4*(i+x)
				b := j*img.Stride + i*4
				img.Pix[b], img.Pix[b+1], img.Pix[b+2], img.Pix[b+3] = frame.Pix[a+2], frame.Pix[a+1], frame.Pix[a], 255
				if frame.Pix[a+2] == 0xd9 && frame.Pix[a+1] == 0x77 && frame.Pix[a] == 0x57 {
					orange++
					square = min(square, i)
				}
				if frame.Pix[a+1] < 220 {
					ink++
				}
			}
		}
		if !p.Writing && !p.Source && (h <= 96 || ink < 1000) {
			continue
		}
		// Wait for the fixture script to draw. The first surface after a
		// resize can still have the old viewport clipped at 48 CSS px.
		if strings.Contains(p.Markdown, "<canvas") {
			if orange < 1000 {
				continue
			}
			// A resize can reuse the first animated frame with stale edges.
			// Wait for the fixture's moving square to advance in the new slot.
			if firstSquare < 0 {
				firstSquare = square
			}
			if square == firstSquare {
				continue
			}
		} else if !p.Source && !p.Writing && !settled {
			quiet = time.After(200 * time.Millisecond)
			continue
		}
		f, err := os.Create(out)
		if err != nil {
			return err
		}
		defer f.Close()
		return png.Encode(f, img)
	}
}
