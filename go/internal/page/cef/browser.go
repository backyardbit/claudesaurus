//go:build darwin

package cef

/*
#include <stdlib.h>
#include "shim.h"
*/
import "C"

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
	"unsafe"

	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
)

//go:embed bridge.js
var bridgeSource string

// SelectPickerScript makes <select> draw its picker inside the page, as PixelGUI's select
// preload does with a user stylesheet, so no popup widget is needed.
const SelectPickerScript = `(() => {
  try {
    const sheet = new CSSStyleSheet();
    sheet.replaceSync("select, ::picker(select) { appearance: base-select !important }");
    document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
  } catch {}
})();`

// BrowserConfig describes a windowless browser.
type BrowserConfig struct {
	URL           string
	Width, Height int     // view size in CSS pixels
	Scale         float64 // device scale factor
	Background    uint32  // opaque ARGB painted under the page
	FrameRate     int     // windowless frame rate; default 60
	// Software uses CEF's OnPaint (a CPU bitmap) instead of IOSurfaces from OnAcceleratedPaint.
	Software bool
	// Bridge installs the preload bridge (window.claudesaurus, …, window.pixel) in the main frame.
	Bridge bool
	// Theme is what window.pixel.theme() returns until the first theme message.
	Theme *pixel.Theme
	// InitScripts run in every frame's main world before the page's scripts, in order.
	InitScripts []string
	// CornerRadius rounds the frame's corners to transparent, in device pixels (PixelGUI's
	// page box in Rex: cornerRadius 10 × display scale).
	CornerRadius int
	// FrameTap sees every paint's whole source next to the frame made from it, on CEF's UI
	// thread, before the frame is presented. For verification only.
	FrameTap func(src []byte, width, height, stride int, f Frame)
}

// IPC is a call from the page's bridge: ipcRenderer.send (Invoke false) or invoke. Payload is
// the JSON array of arguments.
type IPC struct {
	Invoke  bool
	Request int
	Channel string
	Payload string
}

// ContextMenu is what the page's right-click asked for (Electron's context-menu params).
type ContextMenu struct {
	X, Y          int // CSS pixels in the view
	Editable      bool
	LinkURL       string
	SelectionText string
	EditFlags     int
}

// Frame is a full frame of the page, BGRA premultiplied, with what changed since the last one.
type Frame struct {
	Pix           []byte
	Width, Height int
	Damage        []rect // nil means the whole frame
	// Release hands the buffer back; call it once the pixels are no longer needed.
	Release func()
}

// Events are a browser's callbacks. They run on CEF's UI thread and must return quickly.
type Events struct {
	OnCreated      func()
	OnFrame        func(Frame)
	OnIPC          func(IPC)
	OnCursor       func(cefType int)
	OnTitle        func(string)
	OnAddress      func(string)
	OnLoading      func(loading, canBack, canForward bool)
	OnLoadEnd      func(mainFrame bool, status int)
	OnBeforeBrowse func(url string, mainFrame, userGesture bool) (cancel bool)
	OnOpenWindow   func(url string, disposition int, userGesture bool)
	OnContextMenu  func(ContextMenu)
	OnConsole      func(level int, message, source string, line int)
	OnRenderGone   func(status int)
	OnClosed       func()
}

// Browser is one windowless CEF browser.
type Browser struct {
	id     int
	events Events
	frames *frameStore
	cdp    *devtools

	mu      sync.Mutex
	width   int
	height  int
	scale   float64
	created chan struct{}
	closed  chan struct{}
}

// NewBrowser creates a browser. It is ready when Created is closed; calls made before then are
// queued behind its creation.
func NewBrowser(cfg BrowserConfig, events Events) *Browser {
	if !started.Load() {
		panic("cef: NewBrowser before CEF started (cef.Main, cef.Start)")
	}
	if cfg.FrameRate <= 0 {
		cfg.FrameRate = 60
	}
	if cfg.Scale <= 0 {
		cfg.Scale = 1
	}
	b := &Browser{
		id:      int(nextID.Add(1)),
		events:  events,
		width:   cfg.Width,
		height:  cfg.Height,
		scale:   cfg.Scale,
		created: make(chan struct{}),
		closed:  make(chan struct{}),
	}
	b.frames = newFrameStore(cfg.CornerRadius, func(f Frame) {
		if b.events.OnFrame != nil {
			b.events.OnFrame(f)
		} else {
			f.Release()
		}
	})
	b.frames.scale = cfg.Scale
	b.frames.tap = cfg.FrameTap
	b.cdp = newDevtools(b.id)
	browsers.Store(b.id, b)

	extra := map[string]any{}
	init := append([]string{}, cfg.InitScripts...)
	extra["init"] = init
	if cfg.Bridge {
		extra["bridge"] = bridgeSource
		if cfg.Theme != nil {
			theme, _ := json.Marshal(cfg.Theme)
			extra["theme"] = string(theme)
		}
	}
	extraJSON, _ := json.Marshal(extra)
	cURL, cExtra := C.CString(cfg.URL), C.CString(string(extraJSON))
	defer C.free(unsafe.Pointer(cURL))
	defer C.free(unsafe.Pointer(cExtra))
	accelerated := C.int(1)
	if cfg.Software {
		accelerated = 0
	}
	C.cefp_create(C.int(b.id), cURL, C.int(cfg.Width), C.int(cfg.Height), C.float(cfg.Scale),
		C.uint(cfg.Background), cExtra, C.int(cfg.FrameRate), accelerated)
	return b
}

func (b *Browser) onCreated() {
	close(b.created)
	if b.events.OnCreated != nil {
		b.events.OnCreated()
	}
}

func (b *Browser) onClosed() {
	b.cdp.fail(errors.New("browser closed"))
	close(b.closed)
	if b.events.OnClosed != nil {
		b.events.OnClosed()
	}
}

// Created is closed once CEF has made the browser.
func (b *Browser) Created() <-chan struct{} { return b.created }

// Closed is closed once the browser is gone.
func (b *Browser) Closed() <-chan struct{} { return b.closed }

// Close closes the browser.
func (b *Browser) Close() { C.cefp_close(C.int(b.id)) }

// Size is the view size in CSS pixels and the device scale.
func (b *Browser) Size() (int, int, float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.width, b.height, b.scale
}

// Resize sets the view size (CSS pixels) and device scale; a new frame follows.
func (b *Browser) Resize(width, height int, scale float64) {
	b.mu.Lock()
	b.width, b.height, b.scale = width, height, scale
	b.mu.Unlock()
	b.frames.setScale(scale)
	C.cefp_resize(C.int(b.id), C.int(width), C.int(height), C.float(scale))
}

// Invalidate asks for a whole new frame.
func (b *Browser) Invalidate() {
	b.frames.wholeNext()
	C.cefp_invalidate(C.int(b.id))
}

// SetFocus gives the page keyboard focus, or takes it away.
func (b *Browser) SetFocus(focus bool) { C.cefp_set_focus(C.int(b.id), cbool(focus)) }

// SetHidden tells the page it is hidden (it stops producing frames) or shown again.
func (b *Browser) SetHidden(hidden bool) { C.cefp_set_hidden(C.int(b.id), cbool(hidden)) }

// SetFrameRate sets the maximum frames per second.
func (b *Browser) SetFrameRate(fps int) { C.cefp_set_frame_rate(C.int(b.id), C.int(fps)) }

// SetZoomFactor zooms the page (Electron's webContents.setZoomFactor).
func (b *Browser) SetZoomFactor(factor float64) {
	C.cefp_set_zoom_level(C.int(b.id), C.double(pixel.ZoomLevel(factor)))
}

// Load navigates the main frame.
func (b *Browser) Load(url string) {
	c := C.CString(url)
	defer C.free(unsafe.Pointer(c))
	C.cefp_load(C.int(b.id), c)
}

// MouseMove moves the pointer (CSS pixels); leave reports it left the view.
func (b *Browser) MouseMove(x, y, flags int, leave bool) {
	C.cefp_mouse_move(C.int(b.id), C.int(x), C.int(y), C.int(flags), cbool(leave))
}

// MouseButton presses or releases a button.
func (b *Browser) MouseButton(x, y, flags int, button pixel.MouseButton, up bool, count int) {
	C.cefp_mouse_click(C.int(b.id), C.int(x), C.int(y), C.int(flags), C.int(button), cbool(up), C.int(count))
}

// MouseWheel scrolls by dx, dy DIPs (positive is left/up, Chromium's wheel sign).
func (b *Browser) MouseWheel(x, y, flags, dx, dy int) {
	C.cefp_mouse_wheel(C.int(b.id), C.int(x), C.int(y), C.int(flags), C.int(dx), C.int(dy))
}

// CaptureLost ends a drag the page holds the mouse for.
func (b *Browser) CaptureLost() { C.cefp_capture_lost(C.int(b.id)) }

// Deliver sends a main-process message to the page's listeners on channel; json is the
// payload, already encoded.
func (b *Browser) Deliver(channel string, json []byte) {
	cChannel, cJSON := C.CString(channel), C.CString(string(json))
	defer C.free(unsafe.Pointer(cChannel))
	defer C.free(unsafe.Pointer(cJSON))
	C.cefp_deliver(C.int(b.id), cChannel, cJSON)
}

// Reply answers an invoke: a JSON result, or an error message.
func (b *Browser) Reply(request int, result []byte, err error) {
	ok, payload := 1, string(result)
	if err != nil {
		ok, payload = 0, "Error: "+err.Error()
	}
	c := C.CString(payload)
	defer C.free(unsafe.Pointer(c))
	C.cefp_reply(C.int(b.id), C.int(request), C.int(ok), c)
}

// AddInitScript runs js in every frame created from now on, and with runNow in every frame
// that exists too.
func (b *Browser) AddInitScript(js string, runNow bool) {
	c := C.CString(js)
	defer C.free(unsafe.Pointer(c))
	C.cefp_add_init_script(C.int(b.id), c, cbool(runNow))
}

// FrameCommand runs an editing command on the focused frame: copy, cut, paste, selectAll,
// undo, redo, delete.
func (b *Browser) FrameCommand(command string) {
	c := C.CString(command)
	defer C.free(unsafe.Pointer(c))
	C.cefp_frame_command(C.int(b.id), c)
}

// CDP calls a DevTools protocol method and waits for its result.
func (b *Browser) CDP(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	return b.CDPSession("", method, params, timeout)
}

// CDPSession sends a command to a child target attached with flatten=true.
// An empty session addresses the page itself.
func (b *Browser) CDPSession(session, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	return b.cdp.call(session, method, params, timeout)
}

// CDPSend calls a DevTools protocol method without waiting.
func (b *Browser) CDPSend(method string, params any) { b.cdp.send(method, params) }

// OnCDPEvent sets the handler for a DevTools protocol event (nil removes it). Handlers run on
// CEF's UI thread.
func (b *Browser) OnCDPEvent(method string, handler func(params json.RawMessage)) {
	b.cdp.on(method, handler)
}

// Snapshot copies the latest full frame the browser painted (BGRA premultiplied).
func (b *Browser) Snapshot() (pix []byte, width, height int) { return b.frames.snapshot() }

// FrameCount is how many frames the browser has painted.
func (b *Browser) FrameCount() int64 { return b.frames.count.Load() }

// LastFrame is when the browser last painted.
func (b *Browser) LastFrame() time.Time { return b.frames.lastAt() }

func cbool(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

// devtools is a DevTools protocol client over CEF's SendDevToolsMessage.
type devtools struct {
	id       int
	mu       sync.Mutex
	next     int
	pending  map[int]chan cdpResult
	handlers map[string]func(json.RawMessage)
	err      error
}

type cdpResult struct {
	result json.RawMessage
	err    error
}

func newDevtools(id int) *devtools {
	return &devtools{id: id, pending: map[int]chan cdpResult{}, handlers: map[string]func(json.RawMessage){}}
}

func (d *devtools) post(session, method string, params any, reply chan cdpResult) {
	d.mu.Lock()
	if d.err != nil {
		d.mu.Unlock()
		if reply != nil {
			reply <- cdpResult{err: d.err}
		}
		return
	}
	d.next++
	id := d.next
	if reply != nil {
		d.pending[id] = reply
	}
	d.mu.Unlock()
	if params == nil {
		params = struct{}{}
	}
	message, err := json.Marshal(struct {
		ID      int    `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
		Session string `json:"sessionId,omitempty"`
	}{id, method, params, session})
	if err != nil {
		if reply != nil {
			d.mu.Lock()
			delete(d.pending, id)
			d.mu.Unlock()
			reply <- cdpResult{err: err}
		}
		return
	}
	c := C.CString(string(message))
	defer C.free(unsafe.Pointer(c))
	C.cefp_devtools(C.int(d.id), c)
}

func (d *devtools) send(method string, params any) { d.post("", method, params, nil) }

func (d *devtools) call(session, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	reply := make(chan cdpResult, 1)
	d.post(session, method, params, reply)
	if timeout <= 0 {
		timeout = time.Duration(math.MaxInt64)
	}
	select {
	case r := <-reply:
		return r.result, r.err
	case <-time.After(timeout):
		return nil, fmt.Errorf("%s: timed out", method)
	}
}

func (d *devtools) on(method string, handler func(json.RawMessage)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if handler == nil {
		delete(d.handlers, method)
	} else {
		d.handlers[method] = handler
	}
}

func (d *devtools) receive(message []byte) {
	var m struct {
		ID     *int            `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(message, &m) != nil {
		return
	}
	d.mu.Lock()
	if m.ID != nil {
		reply := d.pending[*m.ID]
		delete(d.pending, *m.ID)
		d.mu.Unlock()
		if reply != nil {
			r := cdpResult{result: m.Result}
			if m.Error != nil {
				r.err = fmt.Errorf("devtools: %s (%d)", m.Error.Message, m.Error.Code)
			}
			reply <- r
		}
		return
	}
	handler := d.handlers[m.Method]
	d.mu.Unlock()
	if handler != nil {
		handler(m.Params)
	}
}

func (d *devtools) fail(err error) {
	d.mu.Lock()
	d.err = err
	pending := d.pending
	d.pending = map[int]chan cdpResult{}
	d.mu.Unlock()
	for _, reply := range pending {
		reply <- cdpResult{err: err}
	}
}
