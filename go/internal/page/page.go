// Package page is the one seam left in the main process: the page that shows a window, the
// chat's or the pull request viewer's. Everything else of src/main is in Go; what draws the page
// and carries its messages is whatever implements Page.
//
// The renderer that turns the page's HTML into pixels in the terminal is CEF, in
// internal/page/cef, which is built apart from this package: README.md is the contract between
// the two. Without it Open knows one page: the debug transport of jsonl.go, which carries the
// page's messages as JSON lines so that the main process can be driven end to end without
// anything being drawn.
package page

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// The channels a page and the main process talk on. They are the names of Electron's IPC
// channels in the TypeScript app, and a renderer's bridge carries the same.
const (
	// ChannelMain carries each MainMessage to the chat's page.
	ChannelMain = "claudesaurus:main"
	// ChannelUI carries each UiMessage from the chat's page: one argument, the message.
	ChannelUI = "claudesaurus:ui"
	// ChannelPR carries the pull request view's requests: an operation and its arguments. The
	// page invokes "target", "call" and "handoff", and sends "copy" and "quit".
	ChannelPR = "claudesaurus:pr"
	// ChannelProjects carries the Projects view's requests the same way: it invokes "start"
	// and "call", and sends "watch", "report", "open", "copy" and "quit".
	ChannelProjects = "claudesaurus:projects"
	// ChannelProjectsEvent carries each event of a watched project to the Projects page.
	ChannelProjectsEvent = "claudesaurus:projects:event"
	// ChannelProjectsFocus tells the Projects page whether its pane has the focus.
	ChannelProjectsFocus = "claudesaurus:projects:focus"
)

// Page is a window's page, as the main process sees it: openPage of src/main/page.ts and the
// parts of PixelGUI's root and Electron's webContents that src/main uses. README.md says what
// an implementation owes. Every method but Run is safe to call from any goroutine.
type Page interface {
	// Post sends a value to the page on a channel (webContents.send). It does not wait for the
	// page, and keeps the order of the calls. The value is anything that encodes to JSON with
	// protocol.Marshal.
	Post(channel string, value any)
	// SetTitle names the pane (root.setTitle).
	SetTitle(title string)
	// SetClipboard puts text on the user's clipboard (root.setClipboard).
	SetClipboard(text string)
	// SetDrawing says how frames reach the terminal: whole tiles, or the patches that changed
	// (root.setRender, with Options.Render on top).
	SetDrawing(drawing protocol.Drawing)
	// Theme is the terminal's theme as last seen, or nil when it is not known.
	Theme() *agent.TerminalTheme
	// Run serves the page until it is stopped: it hands what the page and the terminal send to
	// handler. It returns nil once Stop was called.
	Run(ctx context.Context, handler Handler) error
	// Stop closes the page, which ends Run (root.stop).
	Stop()
}

// Send passes a message to the chat's page.
func Send(to Page, message protocol.MainMessage) { to.Post(ChannelMain, message) }

// UiMessage reads what the chat's page sent on ChannelUI as the message it is.
func UiMessage(args []json.RawMessage) (protocol.UiMessage, error) {
	if len(args) == 0 {
		return nil, errors.New("the page sent no message")
	}
	return protocol.DecodeUiMessage(args[0])
}

// Handler is what the main process does with what a page sends. Any of its functions may be
// nil. Only what the page itself sends is handed over, never what a frame inside it sends.
type Handler struct {
	// Receive takes what the page sent on a channel without waiting for an answer
	// (ipcRenderer.send): the arguments it sent, each as JSON. The calls for one page are made
	// one at a time, in the order the page sent.
	Receive func(channel string, args []json.RawMessage)
	// Invoke answers what the page asked on a channel (ipcRenderer.invoke). The answer is sent
	// to the page as JSON; an error's text is what the page's promise is rejected with. Calls
	// may be made at once, and while Receive runs.
	Invoke func(ctx context.Context, channel string, args []json.RawMessage) (any, error)
	// Quit is for the user closing the page with Ctrl+Q.
	Quit func()
	// Focus is for the pane gaining or losing the focus.
	Focus func(focused bool)
	// Resize is for the pane changing size.
	Resize func(size Size)
	// Theme is for the terminal reporting new colours. Page.Theme gives the same theme from
	// then on.
	Theme func(theme agent.TerminalTheme)
	// Reloaded is for the page starting over (a navigation of its main frame): it will say
	// "ready" again, and wants nothing sent before that.
	Reloaded func()
	// Note takes what the page has for a debug capture's notes: its size and scale once
	// loaded, the surface's statistics, and the like.
	Note func(label string, value any)
}

// Size is a pane's size: in character cells, in pixels, and the pixels of one cell.
type Size struct {
	Cols       int `json:"cols"`
	Rows       int `json:"rows"`
	Width      int `json:"width"`
	Height     int `json:"height"`
	CellWidth  int `json:"cellWidth"`
	CellHeight int `json:"cellHeight"`
}

// Options say what page to open.
type Options struct {
	// Name is the pane's name: "Claudesaurus", "Claude Projects", or a pull request as
	// owner/repo#N.
	Name string
	// HTML is the page to load, relative to PagesDir: ui/index.html, pr/index.html or
	// projects/index.html.
	HTML string
	// PagesDir is the folder the built pages are in: what `pnpm build` leaves in dist/. See
	// Pages.
	PagesDir string
	// Terminal is the terminal to draw in, already open and probed, when the launcher opened it
	// to learn what it can do. Nil means the page opens the terminal itself if it needs one. The
	// page owns it from here on and closes it when it stops.
	Terminal *term.Terminal
	// Cells says the terminal cannot draw images, so the page must be drawn in character cells.
	Cells bool
	// Render is extra drawing options as JSON, for trying things out (CLAUDESAURUS_RENDER).
	Render string
	// DebugDir is where a debug capture is being recorded, for a renderer that adds pictures
	// of the page to it (CLAUDESAURUS_DEBUG_DIR).
	DebugDir string
	// Rex is this pane's Rex, to recolour the pane with when the terminal did not say its
	// colours. Nil means none.
	Rex *rex.Client
}

// PagesEnv names the folder of the built pages, for a program that is not installed beside
// them: a build from a checkout, say.
const PagesEnv = "CLAUDESAURUS_PAGES"

// Pages is the folder the built pages are in: the one PagesEnv names, or else dist beside the
// folder the program is in (<root>/bin/claudesaurus and <root>/dist), which is where a release
// keeps them. It does not check that the folder is there.
func Pages() string {
	if folder := os.Getenv(PagesEnv); folder != "" {
		return folder
	}
	program, err := os.Executable()
	if err == nil {
		program, err = filepath.EvalSymlinks(program)
	}
	if err != nil {
		return "dist"
	}
	return filepath.Join(filepath.Dir(filepath.Dir(program)), "dist")
}

// ErrNoRenderer is what Open returns in a build that cannot draw a page.
var ErrNoRenderer = errors.New("this build has no renderer to draw the page with (it is linked in with -tags cef). Set " + TransportEnv + "=jsonl to drive the page without one.")

// TransportEnv picks how the page is reached. "jsonl" is the debug transport; unset or anything
// else is the renderer.
const TransportEnv = "CLAUDESAURUS_PAGE"

// Renderer opens a page that is drawn in the terminal. It is nil in a build without a renderer.
// The package that draws (internal/page/cef) sets it from an init function, and is linked in by
// cmd/claudesaurus/renderer_cef.go under the build tag cef, so adding the renderer changes no
// other package.
var Renderer func(options Options) (Page, error)

// DrawsInTerminal reports whether the page Open would give needs a terminal: every page but the
// debug transport's.
func DrawsInTerminal() bool { return os.Getenv(TransportEnv) != "jsonl" }

// Open opens a page: the debug transport's when the environment asks for it, and the renderer's
// otherwise. An empty PagesDir is Pages().
func Open(options Options) (Page, error) {
	if options.PagesDir == "" {
		options.PagesDir = Pages()
	}
	if !DrawsInTerminal() {
		return openJSONL(options)
	}
	if Renderer == nil {
		if options.Terminal != nil {
			options.Terminal.Close()
		}
		return nil, ErrNoRenderer
	}
	return Renderer(options)
}
