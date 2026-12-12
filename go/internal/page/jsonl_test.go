package page

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/chatsocket/sockettest"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// driver is the other end of the debug transport: what a test, or a tool, plays the page with.
type driver struct {
	t     *testing.T
	conn  net.Conn
	lines *bufio.Reader
}

// openDriven opens a page over a socket, and returns it with the socket's other end.
func openDriven(t *testing.T, options Options) (Page, *driver) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv(agent.ThemeEnv, "")
	t.Setenv(TransportEnv, "jsonl")
	listener, err := net.Listen("unix", filepath.Join(sockettest.ShortTempDir(t), "page.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	t.Setenv(SocketEnv, listener.Addr().String())
	opened, err := Open(options)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return opened, &driver{t: t, conn: conn, lines: bufio.NewReader(conn)}
}

func (d *driver) send(line string) {
	d.t.Helper()
	if _, err := d.conn.Write([]byte(line + "\n")); err != nil {
		d.t.Fatal(err)
	}
}

func (d *driver) expect(lines ...string) {
	d.t.Helper()
	for _, want := range lines {
		d.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		got, err := d.lines.ReadString('\n')
		if err != nil {
			d.t.Fatalf("waiting for %s: %v", want, err)
		}
		if got = strings.TrimRight(got, "\n"); got != want {
			d.t.Fatalf("got  %s\nwant %s", got, want)
		}
	}
}

// recorder notes what the page hands the main process, in order.
type recorder struct {
	mu    sync.Mutex
	calls []string
	came  chan struct{}
}

func (r *recorder) note(format string, args ...any) {
	r.mu.Lock()
	r.calls = append(r.calls, fmt.Sprintf(format, args...))
	r.mu.Unlock()
	r.came <- struct{}{}
}

func (r *recorder) wait(t *testing.T, count int) []string {
	t.Helper()
	for range count {
		select {
		case <-r.came:
		case <-time.After(10 * time.Second):
			t.Fatalf("the page handed over %q and no more", r.calls)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := r.calls
	r.calls = nil
	return calls
}

func TestThePagesMessagesTravelAsJSONLinesInBothDirections(t *testing.T) {
	opened, d := openDriven(t, Options{Name: "Claudesaurus", HTML: "ui/index.html", Render: `{"tiles":"off"}`})
	seen := &recorder{came: make(chan struct{}, 64)}
	done := make(chan error, 1)
	go func() {
		done <- opened.Run(context.Background(), Handler{
			Receive: func(channel string, args []json.RawMessage) {
				if channel != ChannelUI {
					seen.note("receive %s %s", channel, args)
					return
				}
				message, err := UiMessage(args)
				if err != nil {
					seen.note("unreadable %v", err)
					return
				}
				encoded, _ := protocol.EncodeUiMessage(message)
				seen.note("message %s", encoded)
			},
			Invoke: func(_ context.Context, channel string, args []json.RawMessage) (any, error) {
				if string(args[0]) == `"target"` {
					return nil, errors.New("No pull request target is bound to this window.")
				}
				return protocol.Object{{Key: "channel", Value: channel}, {Key: "args", Value: args}}, nil
			},
			Quit:     func() { seen.note("quit") },
			Focus:    func(focused bool) { seen.note("focus %v", focused) },
			Resize:   func(size Size) { seen.note("resize %+v", size) },
			Theme:    func(theme agent.TerminalTheme) { seen.note("theme %s", theme.JSON()) },
			Reloaded: func() { seen.note("reloaded") },
		})
	}()

	d.expect(`{"type":"page:open","name":"Claudesaurus","html":"ui/index.html","cells":false,"theme":null}`)

	// To the page: a message as the TypeScript writes it, and what a renderer would do itself.
	odd := "a <b>&</b> \"q\" é 😀\n "
	Send(opened, protocol.MainToast{Text: odd})
	opened.SetTitle("Claudesaurus · Fix the build")
	opened.SetClipboard(odd)
	opened.SetDrawing(protocol.DrawingPatches)
	d.expect(
		`{"type":"toast","text":"a <b>&</b> \"q\" é 😀\n "}`,
		`{"type":"page:title","title":"Claudesaurus · Fix the build"}`,
		`{"type":"page:clipboard","text":"a <b>&</b> \"q\" é 😀\n "}`,
		`{"type":"page:drawing","drawing":"patches","render":{"tiles":"off"}}`,
	)

	// From the page: its messages, in order, and what the terminal would report.
	d.send(`{"type":"ready"}`)
	d.send(`{"type":"prompt","text":"hi","images":[{"data":"aGk=","mimeType":"image/png"}]}`)
	d.send(`   `)
	d.send(`{"type":"page:focus","focused":false}`)
	d.send(`{"type":"page:resize","cols":120,"rows":40,"width":1920,"height":1280,"cellWidth":16,"cellHeight":32}`)
	d.send(`{"type":"page:reload"}`)
	d.send(`{"type":"pr:send","operation":"copy","args":["text"]}`)
	d.send(`{"type":"projects:send","operation":"watch","args":["chan_01abc"]}`)
	d.send(`{"type":"projects:send","operation":"quit"}`)
	want := []string{
		`message {"type":"ready"}`,
		`message {"type":"prompt","text":"hi","images":[{"data":"aGk=","mimeType":"image/png"}]}`,
		`focus false`,
		`resize {Cols:120 Rows:40 Width:1920 Height:1280 CellWidth:16 CellHeight:32}`,
		`reloaded`,
		`receive claudesaurus:pr ["copy" "text"]`,
		`receive claudesaurus:projects ["watch" "chan_01abc"]`,
		`receive claudesaurus:projects ["quit"]`,
	}
	if got := seen.wait(t, len(want)); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("handed over\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// A new theme is the page's theme from then on.
	if opened.Theme() != nil {
		t.Errorf("a theme from nowhere: %+v", opened.Theme())
	}
	d.send(`{"type":"page:theme","theme":{"background":[25,23,36],"foreground":[224,222,244],"ansi":[[0,0,0],null]}}`)
	themed := seen.wait(t, 1)
	if len(themed) != 1 || !strings.HasPrefix(themed[0], `theme {"background":[25,23,36],"foreground":[224,222,244],"ansi":[[0,0,0],null`) {
		t.Errorf("theme: %q", themed)
	}
	if theme := opened.Theme(); theme == nil || theme.Background[0] != 25 {
		t.Errorf("the page's theme is %+v", theme)
	}

	// What the main process posts on the Projects view's channels, and on any other.
	opened.Post(ChannelProjectsEvent, protocol.Object{{Key: "projectId", Value: "chan_01abc"}, {Key: "type", Value: "live"}, {Key: "live", Value: true}})
	opened.Post(ChannelProjectsFocus, false)
	opened.Post("claudesaurus:else", []int{1, 2})
	d.expect(
		`{"type":"projects:event","event":{"projectId":"chan_01abc","type":"live","live":true}}`,
		`{"type":"projects:focus","focused":false}`,
		`{"type":"page:post","channel":"claudesaurus:else","value":[1,2]}`,
	)

	// Requests on the pull request channel and the Projects channel get their answer, or
	// their refusal, by id.
	d.send(`{"type":"pr:invoke","id":7,"operation":"call","args":["pullRequest",{"number":15}]}`)
	d.expect(`{"type":"pr:result","id":7,"result":{"channel":"claudesaurus:pr","args":["call","pullRequest",{"number":15}]}}`)
	d.send(`{"type":"projects:invoke","id":8,"operation":"start"}`)
	d.expect(`{"type":"projects:result","id":8,"result":{"channel":"claudesaurus:projects","args":["start"]}}`)
	d.send(`{"type":"pr:invoke","id":"t","operation":"target"}`)
	d.expect(`{"type":"pr:result","id":"t","error":"No pull request target is bound to this window."}`)

	// What cannot be read is said, and nothing is handed over.
	d.send(`{"type":"prompt","text":5}`)
	d.send(`not json`)
	d.send(`{"type":"page:dance"}`)
	d.send(`{"type":"other:invoke","id":1}`)
	d.send(`{"type":"page:focus"}`)
	d.send(`{"type":"page:theme","theme":{"background":"red"}}`)
	d.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for range 6 {
		line, err := d.lines.ReadString('\n')
		if err != nil || !strings.HasPrefix(line, `{"type":"page:error","message":"`) {
			t.Fatalf("got %q, %v", line, err)
		}
	}

	// Ctrl+Q asks the main process to quit; stopping the page ends Run and closes the streams.
	d.send(`{"type":"page:quit"}`)
	if got := seen.wait(t, 1); len(got) != 1 || got[0] != "quit" {
		t.Errorf("quit: %q", got)
	}
	Send(opened, protocol.MainToast{Text: "last"})
	opened.Stop()
	opened.Stop()
	Send(opened, protocol.MainToast{Text: "too late"})
	d.expect(`{"type":"toast","text":"last"}`)
	if err := <-done; err != nil {
		t.Errorf("Run: %v", err)
	}
	d.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	if rest, err := d.lines.ReadString('\n'); err == nil {
		t.Errorf("after the page stopped it sent %q", rest)
	}
}

func TestThePageGoingAwayIsAQuit(t *testing.T) {
	opened, d := openDriven(t, Options{Name: "x", HTML: "pr/index.html", Cells: true})
	d.expect(`{"type":"page:open","name":"x","html":"pr/index.html","cells":true,"theme":null}`)
	quit := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- opened.Run(context.Background(), Handler{Quit: func() {
			close(quit)
			opened.Stop()
		}})
	}()
	d.send(`{"type":"looked"}`)
	d.conn.Close()
	select {
	case <-quit:
	case <-time.After(10 * time.Second):
		t.Fatal("the main process was not told")
	}
	if err := <-done; err != nil {
		t.Errorf("Run: %v", err)
	}
}

func TestAPageThatCannotBeReachedIsAnError(t *testing.T) {
	t.Setenv(TransportEnv, "jsonl")
	t.Setenv(SocketEnv, filepath.Join(t.TempDir(), "nobody.sock"))
	if _, err := Open(Options{}); err == nil || !strings.Contains(err.Error(), "cannot reach the page at") {
		t.Errorf("err = %v", err)
	}
	t.Setenv(SocketEnv, "")
	t.Setenv(FDEnv, "three")
	if _, err := Open(Options{}); err == nil || !strings.Contains(err.Error(), "names no descriptor") {
		t.Errorf("err = %v", err)
	}
	t.Setenv(TransportEnv, "")
	if _, err := Open(Options{}); !errors.Is(err, ErrNoRenderer) {
		t.Errorf("err = %v", err)
	}
	if DrawsInTerminal() != true {
		t.Error("a page with no transport named is drawn in the terminal")
	}
}

func TestWhatARendererTakesFromTheTerminalIsReadForIt(t *testing.T) {
	size := SizeOf(term.ResizeEvent{Cols: 120, Rows: 40, Width: 1920, Height: 1280, CellWidth: 16, CellHeight: 32})
	if size != (Size{Cols: 120, Rows: 40, Width: 1920, Height: 1280, CellWidth: 16, CellHeight: 32}) {
		t.Errorf("size %+v", size)
	}
	if Strategy(protocol.DrawingTiles) != term.StrategyAuto || Strategy(protocol.DrawingPatches) != term.StrategyFrameEdits {
		t.Error("a drawing setting picks the wrong strategy")
	}
	background, foreground, red := term.RGBA{25, 23, 36, 255}, term.RGBA{224, 222, 244, 255}, term.RGBA{235, 111, 146, 255}
	colors := term.Colors{Background: &background, Foreground: &foreground}
	colors.Palette[1] = &red
	theme := agent.ThemeFromEngineColors(EngineColors(colors))
	if theme == nil || theme.JSON() != `{"background":[25,23,36],"foreground":[224,222,244],"ansi":[null,[235,111,146],null,null,null,null,null,null,null,null,null,null,null,null,null,null]}` {
		t.Errorf("theme %+v", theme)
	}
	if EngineColors(term.Colors{Background: &background}) != nil {
		t.Error("a terminal that did not say its foreground has a theme")
	}

	t.Setenv(PagesEnv, "/work/claudesaurus/dist")
	if Pages() != "/work/claudesaurus/dist" {
		t.Errorf("pages in %s", Pages())
	}
	t.Setenv(PagesEnv, "")
	if folder := Pages(); filepath.Base(folder) != "dist" || !filepath.IsAbs(folder) {
		t.Errorf("pages in %s", folder)
	}
}
