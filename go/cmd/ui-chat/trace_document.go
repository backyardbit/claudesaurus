//go:build darwin && skia && native

package main

import (
	"context"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/fixture"
	"github.com/backyardbit/claudesaurus/go/internal/page/native"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"time"
)

// The single-word live test has no tools or subagents. This trace pairs a
// completed tool turn with a recorded subagent list, without running either.
func traceDocument(b native.Bridge, cancel context.CancelFunc) native.View {
	d := native.Compose(page.Options{HTML: "ui/index.html"}, b).(*native.Document)
	for _, name := range []string{"tools", "subagents"} {
		f, err := fixture.LoadChat(fixtures, name)
		must(err)
		for _, step := range f.Messages {
			if name == "tools" || string(protocol.Field(step.Message, "type")) == "\"subagents\"" {
				d.Post(page.ChannelMain, fixture.Resolve(step.Message, epoch))
			}
		}
	}
	var root *ui.Node
	capture := func(n *ui.Node) { root = n }
	keys := ui.Input{Scale: 2}
	hit := func(selector string) {
		n := target(root, selector, "", 0)
		if n == nil {
			panic("missing " + selector)
		}
		keys.Focus(n, true)
		keys.Handle(root, term.KeyEvent{Key: "enter"})
	}
	for i, f := range []func(){
		func() { hit(".turn-fold button") },
		func() { hit(".run-more") },
		func() { hit("[data-tool='bash-ok'] .tool-row") },
		func() {
			if !d.Chat.Open["tool:bash-ok"] {
				panic("tool did not unfold")
			}
			sc := find(root, "scroller")
			before := sc.ScrollY
			keys.Handle(root, term.WheelEvent{X: 20, Y: 80, Precise: true, DeltaY: -320})
			if sc.ScrollY == before {
				panic("wheel did not move timeline")
			}
		},
		func() { hit(".side-panel-toggle") },
		func() {
			if !d.Chat.SidePanelOpen || find(root, "side-panel-activity") == nil {
				panic("panel did not open")
			}
			cancel()
		},
	} {
		time.AfterFunc(time.Duration(i+1)*time.Second, func() { b.Schedule(f) })
	}
	return &documentTrace{d, capture}
}

type documentTrace struct {
	*native.Document
	capture func(*ui.Node)
}

func (t *documentTrace) Tree() *ui.Node {
	root := t.Document.Tree()
	root.BeforeScroll = t.capture
	return root
}
