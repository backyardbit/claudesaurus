//go:build native && skia && darwin

package native

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/term/kittysim"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
)

type testView struct{ bridge Bridge }

func (v testView) Post(ch string, data json.RawMessage) { v.bridge.Send(ch, data) }

func (v testView) Tree() *ui.Node {
	body := ui.El("body", "", ui.El("button", "status-button", ui.Text("Hello")))
	body.Inline = map[string]string{"background": "#123456"}
	return ui.El("html", "", body)
}

func TestNativeTerminal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	master, slave, err := term.OpenPty()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	term.SetWinsize(master.Fd(), term.Winsize{Cols: 40, Rows: 12, XPixel: 320, YPixel: 192})
	screen := kittysim.New(40, 12, 8, 16)
	screen.ReadShm = term.ReadSharedMemory
	screen.Reply = func(b []byte) { master.Write(b) }
	shown := make(chan [4]byte, 1)
	go func() {
		buf := make([]byte, 1<<16)
		for {
			n, err := master.Read(buf)
			if err != nil {
				return
			}
			screen.Write(buf[:n])
			if len(screen.Images) > 0 {
				img := screen.Render()
				i := img.PixOffset(100, 100)
				color := [4]byte(img.Pix[i : i+4])
				if color[3] != 0 {
					select {
					case shown <- color:
					default:
					}
				}
			}
		}
	}()
	tty, err := term.Open(term.Options{In: slave, Out: slave, KeepSignals: true, KeyEventTypes: true})
	if err != nil {
		t.Fatal(err)
	}
	defer tty.Close()
	previous := NewView
	defer func() { NewView = previous }()
	NewView = func(o page.Options, b Bridge) View {
		b.Invoke("slow", nil)
		return testView{b}
	}
	p, err := page.Renderer(page.Options{Terminal: tty, PagesDir: "../../../../dist", Name: "Test", HTML: "ui/index.html"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	p.Post("first", "abc")
	p.Post("second", 42)
	done := make(chan error, 1)
	received := make(chan string, 2)
	go func() {
		done <- p.Run(t.Context(), page.Handler{
			Receive: func(ch string, a []json.RawMessage) { received <- ch + string(a[0]) },
			Invoke: func(ctx context.Context, _ string, _ []json.RawMessage) (any, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
			Quit: p.Stop,
		})
	}()
	deadline := time.After(5 * time.Second)
	for _, want := range []string{`first"abc"`, "second42"} {
		select {
		case got := <-received:
			if got != want {
				t.Fatal(got)
			}
		case err := <-done:
			t.Fatal("early exit", err)
		case <-deadline:
			t.Fatal("no IPC")
		}
	}
	select {
	case pixel := <-shown:
		if pixel != [4]byte{18, 52, 86, 255} {
			t.Fatal(pixel)
		}
	case <-deadline:
		t.Fatal("no frame")
	}
	master.Write([]byte("\x1b[113;5u"))
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-deadline:
		t.Fatal("Ctrl+Q did not stop renderer")
	}
}
