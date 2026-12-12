//go:build darwin && skia && native

// Run in a terminal from the repo root. Load only local fixture messages,
// and write outgoing intents to the optional file argument for trace checks.
package main

import (
	"context"
	"encoding/json"
	"log"
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/native"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/composer"
)

type view struct{ *composer.Widget }

func (v view) Post(string, json.RawMessage) {}
func (v view) Tree() *ui.Node {
	el := ui.El
	chat := el("div", "chat-main", el("div", "scroller"), el("div", "dock", v.Widget.Tree()))
	root := el("div", "", el("div", "app", chat))
	root.Attr = map[string]string{"id": "root"}
	html := el("html", "", el("body", "", root))
	html.Capture = v.Capture
	return html
}

func main() {
	var logFile *os.File
	if len(os.Args) > 1 {
		var err error
		logFile, err = os.OpenFile(os.Args[1], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			log.Fatal(err)
		}
		defer logFile.Close()
	}
	var chat *state.Chat
	var agents p.MainMessage
	chat = state.NewChat(func(m p.UiMessage) {
		if _, ok := m.(p.UiListAgents); ok {
			chat.Apply(agents)
		}
		if logFile != nil {
			json.NewEncoder(logFile).Encode(m)
		}
	})
	for _, name := range []string{"session", "agents"} {
		raw, err := os.ReadFile("spec/golden/fixtures/" + name + ".json")
		if err != nil {
			log.Fatal(err)
		}
		var f struct {
			Messages []json.RawMessage
			Replies  map[string][]json.RawMessage
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			log.Fatal(err)
		}
		steps := f.Messages
		if name == "agents" {
			steps = f.Replies["listAgents"]
		}
		for _, step := range steps {
			var pair [2]json.RawMessage
			if err := json.Unmarshal(step, &pair); err != nil {
				log.Fatal(err)
			}
			m, err := p.DecodeMainMessage(pair[1])
			if err != nil {
				log.Fatal(err)
			}
			if name == "agents" {
				agents = m
			} else {
				chat.Apply(m)
			}
		}
	}
	var w *composer.Widget
	native.NewView = func(_ page.Options, b native.Bridge) native.View { w = composer.New(chat, b.Schedule); return view{w} }
	app, err := native.Open(page.Options{Name: "Composer", PagesDir: "dist", HTML: "ui/index.html"})
	if err != nil {
		log.Fatal(err)
	}
	err = app.Run(context.Background(), page.Handler{})
	if w != nil {
		w.Close()
	}
	if err != nil {
		log.Fatal(err)
	}
}
