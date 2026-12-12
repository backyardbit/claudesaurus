// Package page is the one seam left in the main process: the page that shows a window, the
// chat's or the pull request viewer's. Everything else of src/main is in Go; what draws the page
// and carries its messages is whatever implements Page.
//
// The renderer that turns the page's HTML into pixels in the terminal is not chosen yet. Until
// it is, Open knows one page: the debug transport of jsonl.go, which carries the page's messages
// as JSON lines so that the main process can be driven end to end without anything being drawn.
package page

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// Page is a window's page, as the main process sees it: openPage of src/main/page.ts and the
// parts of PixelGUI's root and Electron's webContents that src/main uses. Send, SetTitle,
// SetClipboard, SetDrawing, Theme and Stop are safe to call from any goroutine.
type Page interface {
	// Send passes a message to the chat's page (webContents.send on "claudesaurus:main"). It
	// does not wait for the page, and keeps the order of the calls.
	Send(message protocol.MainMessage)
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
	// handler, one call at a time and in order. It returns nil once Stop was called.
	Run(ctx context.Context, handler Handler) error
	// Stop closes the page, which ends Run (root.stop).
	Stop()
}

// Handler is what the main process does with what a page sends. Any of its functions may be
// nil.
type Handler struct {
	// Message takes a message of the chat's page (ipc on "claudesaurus:ui"), only ever from the
	// page itself and never from a frame inside it.
	Message func(message protocol.UiMessage)
	// Invoke answers a request on the pull request channel that wants an answer ("target",
	// "call", "handoff"), and Notify takes one that wants none ("copy", "quit"): pr.IPC's Invoke
	// and Send. The answer is sent to the page as JSON; an error's text is what the page shows.
	Invoke func(ctx context.Context, operation string, args ...json.RawMessage) (any, error)
	Notify func(operation string, args ...json.RawMessage)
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

// Size is a pane's size, in character cells and in pixels.
type Size struct {
	Cols   int `json:"cols"`
	Rows   int `json:"rows"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Options say what page to open.
type Options struct {
	// Name is the pane's name: "Claudesaurus", or a pull request as owner/repo#N.
	Name string
	// HTML is the page to load, relative to the app's pages: ui/index.html or pr/index.html.
	HTML string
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

// ErrNoRenderer is what Open returns in a build that cannot draw a page.
var ErrNoRenderer = errors.New("this build cannot draw the page yet: the renderer is not chosen. Set " + TransportEnv + "=jsonl to drive it without one.")

// TransportEnv picks how the page is reached. "jsonl" is the debug transport; unset or anything
// else is the renderer.
const TransportEnv = "CLAUDESAURUS_PAGE"

// Renderer opens a page that is drawn in the terminal. It is nil until a renderer is chosen;
// the package that draws sets it.
var Renderer func(options Options) (Page, error)

// DrawsInTerminal reports whether the page Open would give needs a terminal: every page but the
// debug transport's.
func DrawsInTerminal() bool { return os.Getenv(TransportEnv) != "jsonl" }

// Open opens a page: the debug transport's when the environment asks for it, and the renderer's
// otherwise.
func Open(options Options) (Page, error) {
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
