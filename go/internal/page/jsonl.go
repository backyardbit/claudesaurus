package page

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The debug transport: CLAUDESAURUS_PAGE=jsonl. Nothing is drawn. The page's side of the
// protocol is played by whoever is at the other end of a pair of byte streams, one JSON value a
// line each way:
//
//   - in, a UiMessage exactly as the page sends it ({"type":"prompt","text":"hi","images":[]});
//   - out, each MainMessage exactly as the page gets it, byte for byte what JSON.stringify
//     writes in the TypeScript app.
//
// The streams are, in this order of preference, the Unix socket named by
// CLAUDESAURUS_PAGE_SOCKET, which the main process connects to; the descriptors named by
// CLAUDESAURUS_PAGE_FD, one number for a descriptor that is read and written (a socket pair) or
// "read,write" for two; or standard input and output.
//
// What a real page does besides the chat's messages travels on the same streams as lines whose
// type has a colon in it, which no protocol message's has:
//
//	out {"type":"page:open","name":…,"html":…,"cells":…,"theme":…}   first line: the page to show
//	out {"type":"page:title","title":…}                            the pane's name changed
//	out {"type":"page:clipboard","text":…}                         text for the clipboard
//	out {"type":"page:drawing","drawing":…,"render":…}             how frames are to be drawn
//	out {"type":"page:error","message":…}                          a line in that could not be read
//	out {"type":"page:post","channel":…,"value":…}                 a value posted on any other channel
//	in  {"type":"page:focus","focused":true}                       the pane got or lost the focus
//	in  {"type":"page:resize","cols":…,"rows":…,"width":…,"height":…,"cellWidth":…,"cellHeight":…}
//	in  {"type":"page:theme","theme":{background,foreground,ansi}} the terminal's colours changed
//	in  {"type":"page:reload"}                                     the page started over
//	in  {"type":"page:quit"}                                       Ctrl+Q
//
// and, for the pull request view (pr) and the Projects view (projects) alike:
//
//	in  {"type":"pr:invoke","id":…,"operation":…,"args":[…]}       a request that wants an answer
//	out {"type":"pr:result","id":…,"result":…} or {…,"error":…}    its answer
//	in  {"type":"pr:send","operation":…,"args":[…]}                one that wants none
//	out {"type":"projects:event","event":…}                        an event of a watched project
//	out {"type":"projects:focus","focused":…}                      the Projects pane's focus
//
// The input ending is the page going away, and is handled as Ctrl+Q.

const (
	// SocketEnv names a Unix socket the debug transport connects to.
	SocketEnv = "CLAUDESAURUS_PAGE_SOCKET"
	// FDEnv names the descriptors the debug transport reads and writes.
	FDEnv = "CLAUDESAURUS_PAGE_FD"
)

type jsonlPage struct {
	options Options
	themes  *Themes
	in      io.Reader
	out     io.Writer
	closers []io.Closer

	mu      sync.Mutex
	queue   [][]byte
	more    chan struct{}
	stopped bool
	stop    chan struct{}
	written chan struct{}
}

func descriptor(text, name string) (*os.File, error) {
	fd, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || fd < 0 {
		return nil, fmt.Errorf("%s names no descriptor: %q", FDEnv, text)
	}
	return os.NewFile(uintptr(fd), name), nil
}

// streams finds the two streams of the transport in the environment.
func streams() (in io.Reader, out io.Writer, closers []io.Closer, err error) {
	if path := os.Getenv(SocketEnv); path != "" {
		conn, err := net.Dial("unix", path)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("cannot reach the page at %s: %w", path, err)
		}
		return conn, conn, []io.Closer{conn}, nil
	}
	if fds := os.Getenv(FDEnv); fds != "" {
		reads, writes, two := strings.Cut(fds, ",")
		input, err := descriptor(reads, "page-in")
		if err != nil {
			return nil, nil, nil, err
		}
		if !two {
			return input, input, []io.Closer{input}, nil
		}
		output, err := descriptor(writes, "page-out")
		if err != nil {
			return nil, nil, nil, err
		}
		return input, output, []io.Closer{input, output}, nil
	}
	return os.Stdin, os.Stdout, nil, nil
}

func openJSONL(options Options) (Page, error) {
	if options.Terminal != nil {
		options.Terminal.Close()
	}
	in, out, closers, err := streams()
	if err != nil {
		return nil, err
	}
	p := &jsonlPage{
		options: options,
		themes:  NewThemes(options, nil, false),
		in:      in,
		out:     out,
		closers: closers,
		more:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
		written: make(chan struct{}),
	}
	go p.write()
	var theme any
	if current := p.themes.Current(); current != nil {
		theme = *current
	}
	p.line(protocol.Object{
		{Key: "type", Value: "page:open"},
		{Key: "name", Value: options.Name},
		{Key: "html", Value: options.HTML},
		{Key: "cells", Value: options.Cells},
		{Key: "theme", Value: theme},
	})
	return p, nil
}

// write sends the queued lines, in order, until the page is stopped and the queue is empty.
func (p *jsonlPage) write() {
	defer close(p.written)
	for {
		p.mu.Lock()
		lines, stopped := p.queue, p.stopped
		p.queue = nil
		p.mu.Unlock()
		for _, line := range lines {
			if _, err := p.out.Write(line); err != nil {
				return
			}
		}
		if len(lines) > 0 {
			continue
		}
		if stopped {
			return
		}
		<-p.more
	}
}

// line queues one value as a line. It never waits for the other end.
func (p *jsonlPage) line(value any) {
	text, err := protocol.Marshal(value)
	if err != nil {
		return
	}
	p.mu.Lock()
	if !p.stopped {
		p.queue = append(p.queue, append(text, '\n'))
	}
	p.mu.Unlock()
	select {
	case p.more <- struct{}{}:
	default:
	}
}

// views are the channels whose requests travel as lines typed by a short name.
var views = map[string]string{"pr": ChannelPR, "projects": ChannelProjects}

func (p *jsonlPage) Post(channel string, value any) {
	switch channel {
	case ChannelMain:
		p.line(value)
	case ChannelProjectsEvent:
		p.line(protocol.Object{{Key: "type", Value: "projects:event"}, {Key: "event", Value: value}})
	case ChannelProjectsFocus:
		p.line(protocol.Object{{Key: "type", Value: "projects:focus"}, {Key: "focused", Value: value}})
	default:
		p.line(protocol.Object{{Key: "type", Value: "page:post"}, {Key: "channel", Value: channel}, {Key: "value", Value: value}})
	}
}

func (p *jsonlPage) SetTitle(title string) {
	p.line(protocol.Object{{Key: "type", Value: "page:title"}, {Key: "title", Value: title}})
}

func (p *jsonlPage) SetClipboard(text string) {
	p.line(protocol.Object{{Key: "type", Value: "page:clipboard"}, {Key: "text", Value: text}})
}

func (p *jsonlPage) SetDrawing(drawing protocol.Drawing) {
	var render any
	if json.Valid([]byte(p.options.Render)) {
		render = json.RawMessage(p.options.Render)
	}
	p.line(protocol.Object{{Key: "type", Value: "page:drawing"}, {Key: "drawing", Value: drawing}, {Key: "render", Value: render}})
}

func (p *jsonlPage) Theme() *agent.TerminalTheme { return p.themes.Current() }

func (p *jsonlPage) Stop() {
	p.mu.Lock()
	already := p.stopped
	p.stopped = true
	p.mu.Unlock()
	if already {
		return
	}
	close(p.stop)
	select {
	case p.more <- struct{}{}:
	default:
	}
}

func (p *jsonlPage) fail(format string, args ...any) {
	p.line(protocol.Object{{Key: "type", Value: "page:error"}, {Key: "message", Value: fmt.Sprintf(format, args...)}})
}

// request is the arguments of a view's request as the page's bridge sends them: the
// operation, then its own.
func request(line []byte) []json.RawMessage {
	operation, _ := protocol.Marshal(string(mustString(protocol.Field(line, "operation"))))
	args, _ := protocol.AsArray(protocol.Field(line, "args"))
	return append([]json.RawMessage{operation}, args...)
}

func mustString(raw json.RawMessage) string {
	text, _ := protocol.AsString(raw)
	return text
}

// take handles one line from the other end.
func (p *jsonlPage) take(ctx context.Context, line []byte, handler Handler) {
	kind, _ := protocol.AsString(protocol.Field(line, "type"))
	view, action, isRequest := strings.Cut(kind, ":")
	channel, isView := views[view]
	switch {
	case isView && action == "invoke":
		id := protocol.Field(line, "id")
		args := request(line)
		// A request may take as long as GitHub or Claude's servers do, and the page sends
		// others meanwhile.
		go func() {
			answer := protocol.Object{{Key: "type", Value: view + ":result"}, {Key: "id", Value: id}}
			var result any
			err := errors.New("This window takes no such requests.")
			if handler.Invoke != nil {
				result, err = handler.Invoke(ctx, channel, args)
			}
			if err != nil {
				p.line(append(answer, protocol.Member{Key: "error", Value: err.Error()}))
				return
			}
			p.line(append(answer, protocol.Member{Key: "result", Value: result}))
		}()
	case isView && action == "send":
		if handler.Receive != nil {
			handler.Receive(channel, request(line))
		}
	case kind == "page:focus":
		focused, ok := protocol.AsBool(protocol.Field(line, "focused"))
		if !ok {
			p.fail("page:focus needs focused, true or false")
		} else if handler.Focus != nil {
			handler.Focus(focused)
		}
	case kind == "page:resize":
		var size Size
		if err := json.Unmarshal(line, &size); err != nil {
			p.fail("page:resize: %s", err)
		} else if handler.Resize != nil {
			handler.Resize(size)
		}
	case kind == "page:theme":
		theme := p.themes.Set(agent.ParseThemeEnv(string(protocol.Field(line, "theme"))))
		if theme == nil {
			p.fail("page:theme needs a theme: background, foreground and ansi")
		} else if handler.Theme != nil {
			handler.Theme(*theme)
		}
	case kind == "page:reload":
		if handler.Reloaded != nil {
			handler.Reloaded()
		}
	case kind == "page:quit":
		if handler.Quit != nil {
			handler.Quit()
		}
	case isRequest:
		p.fail("there is no %s", kind)
	default:
		if _, err := protocol.DecodeUiMessage(line); err != nil {
			p.fail("not a message of the page: %s", err)
		} else if handler.Receive != nil {
			handler.Receive(ChannelUI, []json.RawMessage{append(json.RawMessage(nil), line...)})
		}
	}
}

func (p *jsonlPage) Run(ctx context.Context, handler Handler) error {
	go func() {
		reader := bufio.NewReaderSize(p.in, 1<<16)
		for {
			line, err := reader.ReadBytes('\n')
			if line = bytes.TrimSpace(line); len(line) > 0 {
				p.take(ctx, line, handler)
			}
			if err != nil {
				// The other end is gone: there is nobody left to show anything to.
				if handler.Quit != nil {
					handler.Quit()
				} else {
					p.Stop()
				}
				return
			}
		}
	}()
	select {
	case <-p.stop:
	case <-ctx.Done():
		p.Stop()
	}
	<-p.written
	for _, closer := range p.closers {
		closer.Close()
	}
	return nil
}
