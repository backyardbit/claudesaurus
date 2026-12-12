// Package state implements the single-threaded UI model for native Claudesaurus
// widgets. A view is borrowed until the next change. Treat incoming messages
// and the slices, maps, and pointers in a view as read-only.
//
// NewChat sends UiReady immediately. Enqueue replies on the same UI loop and
// deliver them in order to Chat.Apply. Use Chat.Composer.Edit for changes in
// the text field, Chat.Handle for its keys, and Chat.WindowKey away from text
// fields. Toggle row and code block keys with Chat.Open.Toggle. Set
// Chat.Layout.Viewport in logical pixels before requesting Chat.View.
//
// Chat.View advances timers and derives the visible rows. Call Chat.Tick when
// delaying paint so config commits and toast deadlines still run. Now returns
// Unix milliseconds and may be replaced for deterministic replay. New exposes
// just the underlying State reducer without per-widget interaction state.
//
// For Projects and PR panes, bind PageBridge to the corresponding page
// channel. Return typed replies on the UI loop. Feed ProjectPage.Apply live
// events and call ProjectPage.Tick with the page visibility. NewPR accepts
// nil to request the standalone target or an explicit context for a chat tab.
// PRPage.OnState can be connected to State.SetPRState.
package state
