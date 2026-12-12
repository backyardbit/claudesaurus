//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/fixture"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// runSeam opens the page as the main process does, through page.Open (the CEF renderer is
// page.Renderer), and plays the fixture to it through page.Page and page.Handler.
func runSeam(logger *log.Logger, t *term.Terminal, root, which, name string, duration time.Duration) int {
	os.Setenv("CLAUDESAURUS_PAGES", filepath.Join(root, "dist"))
	p, err := page.Open(page.Options{Name: "page-demo · " + which + " (seam)", HTML: filepath.Join(which, "index.html"), Terminal: t})
	if err != nil {
		logger.Println("open:", err)
		return 1
	}
	fixtures := filepath.Join(root, "spec", "golden", "fixtures")
	epoch := time.Now()
	var player *fixture.Player
	var pr *fixture.PR
	if which == "pr" {
		pr, _ = fixture.LoadPR(fixtures, name)
	} else if chat, err := fixture.LoadChat(fixtures, name); err == nil {
		player = fixture.NewPlayer(chat, epoch, func(raw json.RawMessage) {
			if m, err := protocol.DecodeMainMessage(raw); err == nil {
				page.Send(p, m)
			} else {
				logger.Printf("fixture message does not decode: %v", err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if duration > 0 {
		time.AfterFunc(duration, cancel)
	}
	err = p.Run(ctx, page.Handler{
		Receive: func(channel string, args []json.RawMessage) {
			if channel != page.ChannelUI {
				logger.Printf("seam: notify %s", channel)
				return
			}
			m, err := page.UiMessage(args)
			if err != nil {
				logger.Println(err)
				return
			}
			logger.Printf("seam: message %s", m.MessageType())
			if player != nil {
				player.Ui(m.MessageType())
			}
			if c, ok := m.(protocol.UiCopy); ok {
				p.SetClipboard(c.Text)
			}
		},
		Invoke: func(ctx context.Context, channel string, args []json.RawMessage) (any, error) {
			if channel != page.ChannelPR || pr == nil {
				return nil, fixture.ErrPending
			}
			result, err := pr.Answer(args, epoch)
			if err == fixture.ErrPending {
				<-ctx.Done()
			}
			return result, err
		},
		Quit:     func() { logger.Println("seam: quit"); p.Stop() },
		Focus:    func(f bool) { logger.Println("seam: focus", f) },
		Resize:   func(s page.Size) { logger.Printf("seam: resize %+v", s) },
		Theme:    func(t agent.TerminalTheme) { logger.Printf("seam: theme %+v", t.Background) },
		Reloaded: func() { logger.Println("seam: reloaded") },
		Note:     func(label string, v any) { logger.Printf("seam: note %s %v", label, v) },
	})
	if err != nil {
		logger.Println("run:", err)
		return 1
	}
	return 0
}
