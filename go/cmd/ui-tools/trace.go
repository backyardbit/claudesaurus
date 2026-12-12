//go:build darwin && skia && native

package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"time"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

// trace drives the real keyboard dispatcher with deterministic fixture input.
// The terminal transport is live, the bridge only records fixture answers.
func trace(env style.Env) {
	t, err := term.Open(term.Options{KeyEventTypes: true})
	check(err)
	defer t.Close()
	surface := t.NewSurface(term.SurfaceOptions{Quiet: term.QuietNone, Strategy: term.StrategyTiles})
	defer surface.Close()
	size := t.Size()
	if size.Width == 0 || size.Height == 0 {
		panic(fmt.Sprint("no pixel geometry: ", size))
	}
	scene := ui.Scene{Env: env, Zoom: 2}
	defer scene.Close()
	var frame term.Frame
	var permission, answer bool
	send := func(m p.UiMessage) {
		switch a := m.(type) {
		case p.UiPermission:
			permission = a.OptionID != nil
		case p.UiAnswer:
			answer = a.Answer.Action == "accept" && len(a.Answer.Content) > 0
		}
	}
	f := load("tools-folded", send)
	app := f.app()
	draw := func() {
		scene.Update(app.Tree())
		var damage []term.Rect
		frame, damage, _, err = scene.Frame(size.Width, size.Height, time.Now())
		check(err)
		if len(damage) > 0 {
			surface.Present(frame, damage...)
			if !surface.Flush(3 * time.Second) {
				panic("present timeout")
			}
		}
	}
	focus := func(class, id string) {
		var match *ui.Node
		scene.Root.Walk(func(n *ui.Node) {
			if n.Cls != class || match != nil {
				return
			}
			if id != "" && n.Parent.Parent.Attr["data-tool"] != id {
				return
			}
			match = n
		})
		if match == nil {
			panic("missing " + class + " " + id)
		}
		if class == "turn-fold" {
			match = match.Kids[0]
		}
		match.ScrollIntoView()
		scene.Input.Focus(match, true)
	}
	activate := func(class, id string) {
		focus(class, id)
		scene.Handle(term.KeyEvent{Key: "enter"})
		draw()
	}
	draw()
	activate("turn-fold", "")
	activate("run-more", "")
	activate("tool-row", "bash-ok")
	activate("tool-row", "bash-fail")
	activate("tool-row", "edit")
	for _, id := range []string{"bash-ok", "bash-fail", "edit"} {
		if !f.Open["tool:"+id] {
			panic("failed to open " + id)
		}
	}
	app.Close()
	f = load("permission", send)
	app = f.app()
	draw()
	activate("button primary", "")
	app.Close()
	f = load("question-form", send)
	app = f.app()
	defer app.Close()
	draw()
	activate("question-choice", "")
	focus("question-input", "")
	scene.Handle(term.PasteEvent{Text: "Keep the cache local"})
	draw()
	scene.Handle(term.KeyEvent{Key: "enter"})
	if !permission || !answer {
		panic("missing prompt response")
	}
	draw()
	data := make([]byte, 8)
	binary.LittleEndian.PutUint32(data, uint32(frame.Width))
	binary.LittleEndian.PutUint32(data[4:], uint32(frame.Height))
	check(os.WriteFile("../.tmp/widgets.bgra", append(data, frame.Pix...), 0600))
}
