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
				p.Send(m)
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
		Message: func(m protocol.UiMessage) {
			logger.Printf("seam: message %s", m.MessageType())
			if player != nil {
				player.Ui(m.MessageType())
			}
			if c, ok := m.(protocol.UiCopy); ok {
				p.SetClipboard(c.Text)
			}
		},
		Invoke: func(_ context.Context, operation string, args ...json.RawMessage) (any, error) {
			op, _ := json.Marshal(operation)
			result, err := pr.Answer(append([]json.RawMessage{op}, args...), epoch)
			if err == fixture.ErrPending {
				<-ctx.Done()
			}
			return result, err
		},
		Notify:   func(operation string, _ ...json.RawMessage) { logger.Printf("seam: notify %s", operation) },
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
