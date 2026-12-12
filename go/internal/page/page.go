// Package page is the seam between the main process and whatever draws the page: what
// src/main/page.ts (openPage) and the Electron preload give the TypeScript app. Renderers live
// in subpackages (page/cef); the main process depends only on this.
package page

import (
	"encoding/json"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The IPC channels the page uses (src/shared/protocol.ts, pr.ts, projects.ts).
const (
	UIChannel            = "claudesaurus:ui"
	MainChannel          = "claudesaurus:main"
	PRChannel            = "claudesaurus:pr"
	ProjectsChannel      = "claudesaurus:projects"
	ProjectsEventChannel = "claudesaurus:projects:event"
	ProjectsFocusChannel = "claudesaurus:projects:focus"
)

// Page is a page shown in the terminal pane.
type Page interface {
	// Send delivers a message to the page: webContents.send(MAIN_CHANNEL, message), read by
	// window.claudesaurus.subscribe listeners. Encoded with protocol.Marshal.
	Send(protocol.MainMessage) error
	// Emit sends any payload on another channel (PROJECTS_EVENT_CHANNEL, …).
	Emit(channel string, payload any) error
	// SetTitle sets the pane title (root.setTitle).
	SetTitle(string)
	// SetClipboard copies text to the user's clipboard through the terminal (root.setClipboard).
	SetClipboard(string)
	// Close removes the page from the pane.
	Close()
	// Done is closed once the page is gone.
	Done() <-chan struct{}
}

// Handlers are the main process's side of the page's bridge. Each runs on its own goroutine
// except OnMessage and OnSend, which are called in the order the page sent them.
type Handlers struct {
	// OnMessage receives window.claudesaurus.send(message) (ipcMain UI_CHANNEL, main frame only).
	OnMessage func(protocol.UiMessage)
	// OnSend receives ipcRenderer.send on any other channel, with its arguments.
	OnSend func(channel string, args []json.RawMessage)
	// OnInvoke answers ipcRenderer.invoke (claudesaurusPr.call, claudesaurusProjects.start, …):
	// the result is encoded with protocol.Marshal; an error rejects the page's promise.
	OnInvoke func(channel string, args []json.RawMessage) (any, error)
}
