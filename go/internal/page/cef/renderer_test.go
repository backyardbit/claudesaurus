//go:build darwin && cef

package cef

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
)

// Page scripts can send ready and invoke start before the main process enters Run.
// A slow invoke must not hold up subsequent sends.
func TestRendererIPC(t *testing.T) {
	r := newRendered(nil)
	h := &Host{opts: Options{OnSend: r.receive}, queue: make(chan func(), 2), done: make(chan struct{})}
	r.host = h
	h.onIPC(IPC{Channel: page.ChannelUI, Payload: `[{"type":"ready"}]`})
	h.onIPC(IPC{Channel: page.ChannelProjects, Payload: `["watch","id"]`})
	(<-h.queue)()
	(<-h.queue)()

	invoked := make(chan error, 1)
	go func() {
		_, err := r.invoke(page.ChannelProjects, []json.RawMessage{json.RawMessage(`"start"`)})
		invoked <- err
	}()
	received := make(chan string, 2)
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- r.Run(t.Context(), page.Handler{
			Receive: func(channel string, args []json.RawMessage) {
				received <- fmt.Sprint(channel, " ", argsAsJSON(args))
			},
			Invoke: func(ctx context.Context, channel string, args []json.RawMessage) (any, error) {
				if channel != page.ChannelProjects || argsAsJSON(args) != `["start"]` {
					t.Errorf("unexpected invoke %s %s", channel, args)
				}
				close(started)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		})
	}()
	deadline := time.After(2 * time.Second)
	select {
	case <-started:
	case <-deadline:
		t.Fatal("invoke stalled")
	}
	for _, want := range []string{`claudesaurus:ui [{"type":"ready"}]`, `claudesaurus:projects ["watch","id"]`} {
		select {
		case got := <-received:
			if got != want {
				t.Errorf("got %s, want %s", got, want)
			}
		case <-deadline:
			t.Fatal("receive stalled")
		}
	}
	close(r.stopped)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-invoked:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("invoke returned %v", err)
		}
	case <-deadline:
		t.Fatal("invoke still running after Run")
	}
}

func argsAsJSON(args []json.RawMessage) string {
	b, _ := json.Marshal(args)
	return string(b)
}

func TestRendererUsesPagesDir(t *testing.T) {
	dir := t.TempDir()
	_, err := Open(page.Options{PagesDir: dir, HTML: "ui/index.html"})
	if err == nil || !strings.Contains(err.Error(), dir+"/ui/index.html") {
		t.Fatalf("unexpected open error: %v", err)
	}
}
