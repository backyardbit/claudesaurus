//go:build darwin

package cef

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// Terminal is what the host needs from internal/term's *term.Terminal.
type Terminal interface {
	Events() <-chan term.Event
	Size() term.ResizeEvent
	Colors() term.Colors
	Caps() term.Caps
	NewSurface(term.SurfaceOptions) *term.Surface
	SetTitle(string)
	SetClipboard(string)
	SetPointer(string)
}

// Options open a page in the terminal, as page.ts openPage does.
type Options struct {
	Terminal Terminal
	// URL of the built page (file:///…/dist/ui/index.html); the initial theme is added as its
	// ?theme= parameter, as page.ts does.
	URL string
	// Theme is the initial theme (main/theme.ts resolveInitialTheme), or nil.
	Theme *pixel.Theme
	// InRex rounds the page's corners over a transparent clear colour, as page.ts does in Rex.
	InRex bool
	// NoBridge leaves window.claudesaurus etc. undefined (the page then uses its dev mock).
	NoBridge bool
	// InitScripts run in every frame before the page's scripts (Playwright-style).
	InitScripts []string
	// Software asks CEF for CPU bitmaps instead of IOSurfaces.
	Software bool
	// FrameTap sees every paint's whole source next to the frame made from it (BrowserConfig).
	FrameTap func(src []byte, width, height, stride int, f Frame)
	// Surface, if set, receives the frames instead of a surface made on Terminal.
	Surface Presenter
	// Scale overrides the display scale (PIXEL_DISPLAY_SCALE, else the screen's).
	Scale float64
	// Zoom overrides page.ts's zoom (basePx / scale / 13).
	Zoom float64
	// ColorScheme overrides prefers-color-scheme ("light" or "dark"); by default it follows the
	// terminal's background, as PageHost.emulateColorScheme.
	ColorScheme string
	// OnMessage receives window.claudesaurus.send(message) (ipcMain on UIChannel, main frame
	// only), in order.
	OnMessage func(protocol.UiMessage)
	// OnSend receives ipcRenderer.send on any other channel, with its arguments, in order.
	OnSend func(channel string, args []json.RawMessage)
	// OnInvoke answers ipcRenderer.invoke (claudesaurusPr.call, …), each on its own goroutine:
	// the result is encoded with protocol.Marshal; an error rejects the page's promise.
	OnInvoke func(channel string, args []json.RawMessage) (any, error)
	// OnReload is a navigation of the main frame after the first load (the page starts over).
	OnReload func()
	// OnLoaded is the main frame having loaded, with the zoom it was given.
	OnLoaded func(zoom float64)
	// OnQuit is ctrl+q or window.pixel.quit().
	OnQuit func()
	// OnTheme follows the terminal's colours (page.ts onTheme).
	OnTheme func(pixel.Theme)
	// OnColors is every colour report of the terminal.
	OnColors func(term.Colors)
	// OnFocus is the pane gaining or losing focus.
	OnFocus func(bool)
	// OnResize is the pane's new size.
	OnResize func(term.ResizeEvent)
	// Log receives the page's console and the host's own notes; nil drops them.
	Log func(format string, args ...any)
}

// Presenter shows frames: *term.Surface, or anything else that wants them.
type Presenter interface {
	Present(f term.Frame, damage ...term.Rect)
	Close()
}

// zoomKeys are page.ts's ctrl shortcuts.
var zoomKeys = map[string]int{"=": 1, "+": 1, "-": -1, "0": 0}

// resizeInterval is PageHost's RESIZE_INTERVAL_MS: a dragged pane resizes the page at most
// this often, and the last size always lands.
const resizeInterval = 100 * time.Millisecond

// Host is a page in the pane: what PixelGUI's createRoot, WebView and PageHost do for page.ts.
type Host struct {
	opts      Options
	t         Terminal
	surface   Presenter
	surfaceMu sync.Mutex
	strategy  term.Strategy
	browser   *Browser
	input     *pixel.Input
	kitty     bool
	scale     float64
	hz        int

	mu             sync.Mutex
	layout         pixel.Layout
	basePx         float64
	zoom           float64
	follower       pixel.CellZoomFollower
	contentFocused bool
	cursor         string
	colors         term.Colors
	theme          *pixel.Theme
	resizeTimer    *time.Timer
	resizePending  bool
	menu           *menuState
	canBack        bool
	canForward     bool
	navigations    int

	queue   chan func()
	done    chan struct{}
	closing sync.Once
	stats   hostStats
}

type hostStats struct {
	mu          sync.Mutex
	inputAt     time.Time // last input event handed to the browser
	inputFrames []time.Duration
}

// OpenHost shows the page in the terminal. It returns once the browser is created.
func OpenHost(opts Options) (*Host, error) {
	if opts.Terminal == nil {
		return nil, errors.New("cef: no terminal")
	}
	t := opts.Terminal
	size := t.Size()
	width, height := paneSize(size)
	scale := opts.Scale
	if scale <= 0 {
		scale = DisplayScale()
	}
	hz := DisplayHz()
	h := &Host{
		opts:   opts,
		t:      t,
		kitty:  t.Caps().KittyKeyboard,
		scale:  scale,
		hz:     hz,
		layout: pixel.PageLayout(width, height, scale),
		basePx: pixel.BasePx(size.CellHeight),
		zoom:   1,
		colors: t.Colors(),
		theme:  opts.Theme,
		cursor: "default",
		queue:  make(chan func(), 1024),
		done:   make(chan struct{}),
	}
	h.follower.Ratio(height, size.CellHeight, h.basePx)
	h.input = pixel.NewInput(hostTarget{h})
	h.surface = opts.Surface
	if h.surface == nil {
		h.surface = t.NewSurface(term.SurfaceOptions{Z: 1, MaxFPS: hz})
	}

	pageURL := opts.URL
	background := uint32(0xffffffff) // Electron's default window background
	if h.theme != nil {
		background = h.theme.ARGB()
		if u, err := url.Parse(pageURL); err == nil {
			theme, _ := json.Marshal(h.theme)
			q := u.Query()
			q.Set("theme", string(theme))
			u.RawQuery = q.Encode()
			pageURL = u.String()
		}
	}
	radius := 0
	if opts.InRex {
		radius = int(math.Round(10 * scale))
	}
	cssW, cssH := h.layout.ViewSize()
	go h.serve()
	h.browser = NewBrowser(BrowserConfig{
		URL:          pageURL,
		Width:        cssW,
		Height:       cssH,
		Scale:        scale,
		Background:   background,
		FrameRate:    hz,
		Software:     opts.Software,
		Bridge:       !opts.NoBridge,
		Theme:        h.theme,
		InitScripts:  append([]string{SelectPickerScript}, opts.InitScripts...),
		CornerRadius: radius,
		FrameTap:     opts.FrameTap,
	}, Events{
		OnFrame:  h.onFrame,
		OnIPC:    h.onIPC,
		OnCursor: h.onCursor,
		OnLoading: func(_, back, forward bool) {
			h.mu.Lock()
			h.canBack, h.canForward = back, forward
			h.mu.Unlock()
		},
		OnLoadEnd:      h.onLoadEnd,
		OnBeforeBrowse: h.onBeforeBrowse,
		OnOpenWindow:   h.onOpenWindow,
		OnContextMenu:  h.onContextMenu,
		OnConsole:      h.onConsole,
		OnRenderGone:   func(status int) { h.logf("renderer gone (status %d)", status) },
		OnClosed:       func() { h.Close() },
	})
	select {
	case <-h.browser.Created():
	case <-time.After(30 * time.Second):
		return nil, errors.New("cef: the browser was not created")
	}
	h.focusContent() // autoFocus: the only view in the root
	h.emulateColorScheme()
	go h.readTerminal()
	return h, nil
}

func paneSize(size term.ResizeEvent) (int, int) {
	w, h := size.Width, size.Height
	if w <= 0 {
		w = size.Cols * max(1, size.CellWidth)
	}
	if h <= 0 {
		h = size.Rows * max(1, size.CellHeight)
	}
	return max(1, w), max(1, h)
}

// Browser is the CEF browser showing the page.
func (h *Host) Browser() *Browser { return h.browser }

// Surface is where the page's frames go.
func (h *Host) Surface() Presenter {
	h.surfaceMu.Lock()
	defer h.surfaceMu.Unlock()
	return h.surface
}

func (h *Host) setStrategy(strategy term.Strategy) {
	h.surfaceMu.Lock()
	defer h.surfaceMu.Unlock()
	select {
	case <-h.done:
		return
	default:
	}
	if h.strategy == strategy {
		return
	}
	h.surface.Close()
	h.surface = h.t.NewSurface(term.SurfaceOptions{Z: 1, MaxFPS: h.hz, Strategy: strategy})
	h.strategy = strategy
	h.browser.Invalidate()
}

// Dispatch handles a terminal event as if the terminal had sent it.
func (h *Host) Dispatch(ev term.Event) { h.handle(ev) }

// Done is closed once the page is gone.
func (h *Host) Done() <-chan struct{} { return h.done }

// Close closes the page and its surface.
func (h *Host) Close() {
	h.closing.Do(func() {
		h.browser.Close()
		h.surfaceMu.Lock()
		h.surface.Close()
		close(h.done)
		h.surfaceMu.Unlock()
	})
}

// Send delivers a main-process message to the page (window.claudesaurus.subscribe).
func (h *Host) Send(m protocol.MainMessage) error {
	data, err := protocol.EncodeMainMessage(m)
	if err != nil {
		return err
	}
	h.browser.Deliver(MainChannel, data)
	return nil
}

// Emit sends a payload to the page's listeners on a channel.
func (h *Host) Emit(channel string, payload any) error {
	data, err := protocol.Marshal(payload)
	if err != nil {
		return err
	}
	h.browser.Deliver(channel, data)
	return nil
}

// SetTitle sets the pane title.
func (h *Host) SetTitle(title string) { h.t.SetTitle(title) }

// SetClipboard copies text to the clipboard through the terminal (OSC 52).
func (h *Host) SetClipboard(text string) { h.t.SetClipboard(text) }

// Theme is the current terminal theme, or nil.
func (h *Host) Theme() *pixel.Theme {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.theme
}

// Zoom is the page's zoom factor.
func (h *Host) Zoom() float64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.zoom
}

func (h *Host) logf(format string, args ...any) {
	if h.opts.Log != nil {
		h.opts.Log(format, args...)
	}
}

// serve runs the main process's handlers in order, off CEF's thread.
func (h *Host) serve() {
	for {
		select {
		case fn := <-h.queue:
			fn()
		case <-h.done:
			return
		}
	}
}

func (h *Host) post(fn func()) {
	select {
	case h.queue <- fn:
	case <-h.done:
	}
}

// Frames.

func (h *Host) onFrame(f Frame) {
	h.stats.mu.Lock()
	if !h.stats.inputAt.IsZero() {
		h.stats.inputFrames = append(h.stats.inputFrames, time.Since(h.stats.inputAt))
		h.stats.inputAt = time.Time{}
	}
	h.stats.mu.Unlock()
	h.Surface().Present(term.Frame{Pix: f.Pix, Width: f.Width, Height: f.Height, Premultiplied: true, Release: f.Release}, f.Damage...)
}

// InputLatencies returns, and forgets, the time from each input event to the next frame.
func (h *Host) InputLatencies() []time.Duration {
	h.stats.mu.Lock()
	defer h.stats.mu.Unlock()
	out := h.stats.inputFrames
	h.stats.inputFrames = nil
	return out
}

func (h *Host) markInput() {
	h.stats.mu.Lock()
	if h.stats.inputAt.IsZero() {
		h.stats.inputAt = time.Now()
	}
	h.stats.mu.Unlock()
}

// The page's bridge.

func (h *Host) onIPC(call IPC) {
	var args []json.RawMessage
	if err := json.Unmarshal([]byte(call.Payload), &args); err != nil {
		h.logf("bridge: bad payload on %s: %v", call.Channel, err)
		if call.Invoke {
			h.browser.Reply(call.Request, nil, err)
		}
		return
	}
	if call.Invoke {
		go func() {
			if h.opts.OnInvoke == nil {
				h.browser.Reply(call.Request, nil, fmt.Errorf("No handler registered for '%s'", call.Channel))
				return
			}
			result, err := h.opts.OnInvoke(call.Channel, args)
			if err != nil {
				h.browser.Reply(call.Request, nil, err)
				return
			}
			data, err := protocol.Marshal(result)
			h.browser.Reply(call.Request, data, err)
		}()
		return
	}
	h.post(func() {
		switch call.Channel {
		case UIChannel:
			if h.opts.OnMessage == nil && h.opts.OnSend != nil {
				h.opts.OnSend(call.Channel, args)
				return
			}
			if len(args) == 0 || h.opts.OnMessage == nil {
				return
			}
			message, err := protocol.DecodeUiMessage(args[0])
			if err != nil {
				h.logf("bridge: %v", err)
				return
			}
			h.opts.OnMessage(message)
		case "pixel:quit":
			h.quit()
		case "pixel:theme-request":
			h.broadcastTheme()
		default:
			if h.opts.OnSend != nil {
				h.opts.OnSend(call.Channel, args)
			}
		}
	})
}

func (h *Host) quit() {
	if h.opts.OnQuit != nil {
		h.opts.OnQuit()
	} else {
		h.Close()
	}
}

// QuitURL is PixelGUI's link that quits the view.
const QuitURL = "pixel://quit"

func (h *Host) onBeforeBrowse(u string, mainFrame, _ bool) bool {
	if strings.HasPrefix(u, QuitURL) {
		h.post(h.quit)
		return true
	}
	if mainFrame {
		h.mu.Lock()
		h.navigations++
		again := h.navigations > 1 && !strings.HasPrefix(u, "about:")
		h.mu.Unlock()
		if again && h.opts.OnReload != nil {
			h.post(h.opts.OnReload)
		}
	}
	return false
}

func (h *Host) onOpenWindow(u string, _ int, _ bool) {
	// page.ts: onOpenWindow: () => "deny".
	if strings.HasPrefix(u, QuitURL) {
		h.post(h.quit)
	}
}

func (h *Host) onConsole(level int, message, source string, line int) {
	h.logf("console[%d] %s (%s:%d)", level, message, source, line)
}

func (h *Host) onLoadEnd(mainFrame bool, status int) {
	if !mainFrame {
		return
	}
	// page.ts: on did-finish-load, zoom so the page's 13 px text is the terminal's font size.
	h.mu.Lock()
	h.zoom = pixel.PageZoom(h.basePx, h.scale)
	if h.opts.Zoom > 0 {
		h.zoom = h.opts.Zoom
	}
	zoom := h.zoom
	h.mu.Unlock()
	h.browser.SetZoomFactor(zoom)
	if h.opts.OnLoaded != nil {
		h.post(func() { h.opts.OnLoaded(zoom) })
	}
}

func (h *Host) setZoom(factor float64) {
	h.mu.Lock()
	h.zoom = factor
	h.mu.Unlock()
	h.browser.SetZoomFactor(factor)
}

func (h *Host) onCursor(kind int) {
	shape := pixel.CursorShape(pixel.CursorName(kind))
	h.mu.Lock()
	changed := shape != h.cursor
	h.cursor = shape
	h.mu.Unlock()
	if changed {
		h.t.SetPointer(shape)
	}
}

// Terminal input.

func (h *Host) readTerminal() {
	events := h.t.Events()
	for {
		select {
		case <-h.done:
			return
		case ev, ok := <-events:
			if !ok {
				h.post(h.quit)
				return
			}
			h.handle(ev)
		}
	}
}

func (h *Host) handle(ev term.Event) {
	switch e := ev.(type) {
	case term.KeyEvent:
		h.key(e)
	case term.MouseEvent:
		h.pointer(e)
	case term.WheelEvent:
		h.wheel(e)
	case term.FocusEvent:
		h.focus(e.Focused)
	case term.PasteEvent:
		h.markInput()
		h.input.Paste(e.Text)
	case term.ResizeEvent:
		h.resize(e)
	case term.ColorsEvent:
		h.setColors(e.Colors)
	}
}

// key is createRoot's onKey: page.ts's shortcuts, then the registry (context menu, clipboard
// keys), then the page.
func (h *Host) key(e term.KeyEvent) {
	if e.Kind == term.KeyPress && e.Mods.Ctrl {
		if e.Key == "q" {
			h.post(h.quit)
			return
		}
		if direction, ok := zoomKeys[e.Key]; ok {
			h.setZoom(pixel.StepZoom(h.Zoom(), direction))
			return
		}
	}
	if h.menuOpen() != nil && e.Kind != term.KeyRelease {
		h.closeMenu()
		if e.Key == "escape" {
			return
		}
	}
	if pixel.CopiesSelection(e, h.kitty) {
		go h.copySelection()
	}
	h.markInput()
	h.input.Key(e)
}

func (h *Host) copySelection() {
	result, err := h.browser.CDP("Runtime.evaluate", map[string]any{
		"expression": pixel.SelectionSnippet, "returnByValue": true,
	}, 2*time.Second)
	if err != nil {
		return
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(result, &r) == nil && r.Result.Value != "" {
		h.t.SetClipboard(r.Result.Value)
	}
}

func (h *Host) pageBox() (int, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.layout.Width, h.layout.Height
}

func (h *Host) pointer(e term.MouseEvent) {
	if h.menuPointer(e) {
		return
	}
	h.markInput()
	h.input.Pointer(e)
}

// pageEdge is PixelGUI's (Claudesaurus-patched) PAGE_EDGE: Rex keeps reporting a trackpad
// stream pinned to the edge of the last-clicked pane; a precise wheel there is that leak.
const pageEdge = 8

func (h *Host) wheel(e term.WheelEvent) {
	w, ht := h.pageBox()
	if e.Precise && (e.X < pageEdge || e.Y < pageEdge || e.X >= w-pageEdge || e.Y >= ht-pageEdge) {
		return
	}
	h.markInput()
	h.input.Wheel(e)
}

func (h *Host) focus(focused bool) {
	if h.opts.OnFocus != nil {
		h.post(func() { h.opts.OnFocus(focused) })
	}
	if !focused {
		h.blurContent()
		h.input.ReleaseModifiers()
	}
}

// focusContent is PageHost.focusContent.
func (h *Host) focusContent() {
	h.mu.Lock()
	if h.contentFocused {
		h.mu.Unlock()
		return
	}
	h.contentFocused = true
	h.mu.Unlock()
	h.browser.SetFocus(true)
	h.browser.CDPSend("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
}

// blurContent is PageHost.blurContent.
func (h *Host) blurContent() {
	h.mu.Lock()
	if !h.contentFocused {
		h.mu.Unlock()
		return
	}
	h.contentFocused = false
	h.mu.Unlock()
	h.input.ReleaseKeys()
	h.browser.SetFocus(false)
	h.browser.CDPSend("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": false})
}

// resize follows the pane: the cell zoom follower, then the page's box and the browser's size,
// at most every resizeInterval.
func (h *Host) resize(e term.ResizeEvent) {
	width, height := paneSize(e)
	h.mu.Lock()
	h.basePx = pixel.BasePx(e.CellHeight)
	ratio, rezoom := h.follower.Ratio(height, e.CellHeight, h.basePx)
	layout := pixel.PageLayout(width, height, h.scale)
	changed := layout != h.layout
	h.layout = layout
	h.mu.Unlock()
	if rezoom {
		h.setZoom(pixel.ScaleZoom(h.Zoom(), ratio))
	}
	if h.opts.OnResize != nil {
		h.post(func() { h.opts.OnResize(e) })
	}
	if changed {
		h.applyContentSize()
	}
}

func (h *Host) applyContentSize() {
	h.mu.Lock()
	if h.resizeTimer != nil {
		h.resizePending = true
		h.mu.Unlock()
		return
	}
	w, ht := h.layout.ViewSize()
	scale := h.layout.Scale
	h.resizeTimer = time.AfterFunc(resizeInterval, func() {
		h.mu.Lock()
		h.resizeTimer = nil
		pending := h.resizePending
		h.resizePending = false
		h.mu.Unlock()
		if pending {
			h.applyContentSize()
		}
	})
	h.mu.Unlock()
	h.browser.Resize(w, ht, scale)
}

// setColors follows the terminal's colours (createRoot onColors, page.ts onColors).
func (h *Host) setColors(c term.Colors) {
	h.mu.Lock()
	h.colors = c
	theme := pixel.ThemeOf(c)
	if theme != nil {
		h.theme = theme
	}
	h.mu.Unlock()
	h.emulateColorScheme()
	h.broadcastTheme()
	if theme != nil && h.opts.OnTheme != nil {
		h.post(func() { h.opts.OnTheme(*theme) })
	}
	if h.opts.OnColors != nil {
		h.post(func() { h.opts.OnColors(c) })
	}
}

// emulateColorScheme is PageHost.emulateColorScheme: prefers-color-scheme follows the
// terminal's background.
func (h *Host) emulateColorScheme() {
	h.mu.Lock()
	background := pixel.Background(h.colors)
	h.mu.Unlock()
	scheme := "light"
	if pixel.Dark(background) {
		scheme = "dark"
	}
	if h.opts.ColorScheme != "" {
		scheme = h.opts.ColorScheme
	}
	h.browser.CDPSend("Emulation.setEmulatedMedia", map[string]any{
		"features": []map[string]string{{"name": "prefers-color-scheme", "value": scheme}},
	})
}

func (h *Host) broadcastTheme() {
	theme := pixel.ThemeOf(h.colorsNow())
	if theme == nil {
		return
	}
	data, _ := json.Marshal(theme)
	h.browser.Deliver("pixel:theme", data)
}

func (h *Host) colorsNow() term.Colors {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.colors
}

// hostTarget is the browser end of pixel.Input.
type hostTarget struct{ h *Host }

func (t hostTarget) Scale() float64 {
	t.h.mu.Lock()
	defer t.h.mu.Unlock()
	return t.h.layout.Scale
}

func (t hostTarget) Focus() { t.h.focusContent() }

func (t hostTarget) Mouse(m pixel.Mouse) {
	b := t.h.browser
	switch {
	case m.Kind == term.MouseMove || !m.HasButton:
		b.MouseMove(m.X, m.Y, m.Flags, false)
	default:
		b.MouseButton(m.X, m.Y, m.Flags, m.Button, m.Kind == term.MouseUp, m.ClickCount)
	}
}

func (t hostTarget) Wheel(w pixel.Wheel) {
	t.h.browser.MouseWheel(w.X, w.Y, w.Flags, int(math.Round(w.DeltaX)), int(math.Round(w.DeltaY)))
}

func (t hostTarget) Key(k pixel.Key) { t.h.browser.CDPSend("Input.dispatchKeyEvent", k) }

func (t hostTarget) InsertText(text string) {
	t.h.browser.CDPSend("Input.insertText", map[string]string{"text": text})
}

func (t hostTarget) WritePasteboard(text string) { WritePasteboard(text) }

func (t hostTarget) ReadPasteboard() string { return ReadPasteboard() }
