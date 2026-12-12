//go:build darwin

// page-demo shows Claudesaurus's chat page (or the PR viewer) in the current terminal through the
// CEF page host, with a golden fixture played to it from Go through the real bridge, so a person
// can scroll, click and type in it. Build it with go/internal/page/cef/build.sh and run the binary
// inside the bundle:
//
//	go/internal/page/cef/build.sh
//	go/internal/page/cef/out/page-demo.app/Contents/MacOS/page-demo [-fixture tools] [-page pr]
//
// ctrl+q quits. "page-demo golden" is the spec/golden/capture.mjs --target renderer instead.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
	"github.com/backyardbit/claudesaurus/go/internal/page/fixture"
	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "golden" {
		golden(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "shot" {
		shot(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "verify" {
		verify(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "corpus" {
		corpus(os.Args[2:])
		return
	}
	which := flag.String("page", "ui", "ui (the chat) or pr (the PR viewer)")
	name := flag.String("fixture", "tools", "chat fixture in spec/golden/fixtures to play (or pr fixture with -page pr)")
	mock := flag.String("mock", "", "no bridge: let the page run its own dev mock with this query (e.g. empty, dark)")
	repo := flag.String("repo", "", "the claudesaurus checkout (default: found from the working directory)")
	software := flag.Bool("software", false, "CPU frames (OnPaint) instead of IOSurfaces")
	logFile := flag.String("log", filepath.Join(os.TempDir(), "page-demo.log"), "log file (the page's console, CEF, stats)")
	duration := flag.Duration("duration", 0, "quit after this long (0: until ctrl+q)")
	seam := flag.Bool("seam", false, "open the page through page.Open and page.Page, as the main process does")
	dump := flag.String("dump", "", "on exit, write the last frame the page painted here as PNG")
	flag.Parse()

	root := *repo
	if root == "" {
		root = findRepo()
	}
	logOut, err := os.OpenFile(*logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	logger := log.New(logOut, "", log.Ltime|log.Lmicroseconds)

	cef.Main(cef.Config{Stderr: *logFile + ".stderr", LogFile: *logFile + ".cef", Locale: "en-US"}, func() int {
		// stdout now goes to the log (cef.Config.Stderr), so draw on the terminal itself.
		tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
		if err != nil {
			logger.Println("terminal:", err)
			return 1
		}
		t, err := term.Open(term.Options{KeyEventTypes: true, Out: tty})
		if err != nil {
			logger.Println("terminal:", err)
			return 1
		}
		if *seam {
			return runSeam(logger, t, root, *which, *name, *duration)
		}
		defer t.Close()
		defer t.Recover()
		return run(t, logger, root, *which, *name, *mock, *software, *duration, *dump)
	})
}

func findRepo() string {
	dir, _ := os.Getwd()
	for d := dir; d != "/"; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "spec", "golden", "fixtures")); err == nil {
			return d
		}
	}
	return dir
}

func run(t *term.Terminal, logger *log.Logger, root, which, name, mock string, software bool, duration time.Duration, dump string) int {
	fixtures := filepath.Join(root, "spec", "golden", "fixtures")
	pageURL := (&url.URL{Scheme: "file", Path: filepath.Join(root, "dist", which, "index.html")})
	if mock != "" {
		pageURL.RawQuery = mock
	}
	quit := make(chan struct{})
	var quitOnce sync.Once
	stop := func() { quitOnce.Do(func() { close(quit) }) }

	var host *cef.Host
	var player *fixture.Player
	var pr *fixture.PR
	epoch := time.Now()
	opts := cef.Options{
		Terminal: t,
		URL:      pageURL.String(),
		InRex:    os.Getenv("REX_BLOCK") != "",
		Theme:    pixel.ThemeOf(t.Colors()),
		NoBridge: mock != "",
		Software: software,
		OnQuit:   stop,
		Log:      logger.Printf,
		OnFocus:  func(f bool) { logger.Println("focus", f) },
		OnResize: func(e term.ResizeEvent) { logger.Printf("resize %+v", e) },
	}
	opts.OnMessage = func(m protocol.UiMessage) {
		data, _ := protocol.EncodeUiMessage(m)
		logger.Printf("page → main: %s", truncate(data))
		if player != nil {
			player.Ui(m.MessageType())
		}
		if c, ok := m.(protocol.UiCopy); ok {
			host.SetClipboard(c.Text)
		}
	}
	opts.OnSend = func(channel string, args []json.RawMessage) {
		logger.Printf("page → main on %s: %d args", channel, len(args))
		if channel == cef.PRChannel && len(args) > 0 && string(args[0]) == `"quit"` {
			stop()
		}
	}
	opts.OnInvoke = func(channel string, args []json.RawMessage) (any, error) {
		if channel != cef.PRChannel || pr == nil {
			return nil, fmt.Errorf("no handler for %s", channel)
		}
		result, err := pr.Answer(args, epoch)
		if errors.Is(err, fixture.ErrPending) {
			select {} // as bridge.js: the promise never settles
		}
		return result, err
	}
	if mock == "" {
		var err error
		if which == "pr" {
			if pr, err = fixture.LoadPR(fixtures, name); err != nil {
				logger.Println(err)
				return 1
			}
		} else {
			chat, err := fixture.LoadChat(fixtures, name)
			if err != nil {
				logger.Println(err)
				return 1
			}
			player = fixture.NewPlayer(chat, epoch, func(raw json.RawMessage) {
				m, err := protocol.DecodeMainMessage(raw)
				if err != nil {
					logger.Printf("fixture message does not decode: %v: %s", err, truncate(raw))
					host.Browser().Deliver(cef.MainChannel, raw)
					return
				}
				if err := host.Send(m); err != nil {
					logger.Println("send:", err)
				}
			})
		}
	}
	var err error
	host, err = cef.OpenHost(opts)
	if err != nil {
		logger.Println(err)
		return 1
	}
	host.SetTitle("page-demo · " + which)
	var timeout <-chan time.Time
	if duration > 0 {
		timeout = time.After(duration)
	}
	select {
	case <-quit:
	case <-host.Done():
	case <-timeout:
	}
	report(logger, host)
	if dump != "" {
		if pix, w, h := host.Browser().Snapshot(); pix != nil {
			if err := cef.WritePNG(dump, pix, w, h); err != nil {
				logger.Println("dump:", err)
			}
		}
	}
	host.Close()
	return 0
}

func report(logger *log.Logger, host *cef.Host) {
	lat := host.InputLatencies()
	if surface, ok := host.Surface().(*term.Surface); ok {
		logger.Printf("frames painted %d, surface %+v", host.Browser().FrameCount(), surface.Stats())
	}
	if len(lat) == 0 {
		return
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	logger.Printf("input→frame: n=%d p50=%v p95=%v max=%v", len(lat), lat[len(lat)/2], lat[len(lat)*95/100], lat[len(lat)-1])
}

func truncate(b []byte) string {
	if len(b) > 300 {
		return string(b[:300]) + "…"
	}
	return string(b)
}
