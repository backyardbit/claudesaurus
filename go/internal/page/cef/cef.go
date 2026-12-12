//go:build darwin

// Package cef renders Claudesaurus's pages with CEF (Chromium Embedded Framework) off screen and
// shows them in the terminal through internal/term, in place of Electron and PixelGUI's page
// side. The Go program is CEF's browser process: Main gives CEF the main thread. Build programs
// that use it with build.sh, which lays out the app bundle CEF needs (see PACKAGING.md).
package cef

/*
#cgo CFLAGS: -I${SRCDIR}/native
#cgo LDFLAGS: -L${SRCDIR}/out/lib -lcefpshim -lcef_dll_wrapper -lc++ -framework Cocoa -framework IOSurface
#include <stdlib.h>
#include "shim.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// libHash is set by build.sh so that Go relinks when the C++ libraries change (the build cache
// doesn't see them).
var libHash string

func init() {
	// CEF and Cocoa must run on the main thread, which Main hands to CEF's message loop.
	runtime.LockOSThread()
}

// Config sets up CEF for the whole process.
type Config struct {
	// CacheDir holds CEF's profile. Empty means a fresh temporary directory, removed at exit.
	CacheDir string
	// LogFile receives CEF's own log (errors only). Empty turns CEF logging off.
	LogFile string
	// Stderr, if set, replaces the process's stdout and stderr before CEF starts, so nothing
	// Chromium or its helpers print lands on the terminal the page is drawn in.
	Stderr string
	// Locale is the UI and Accept-Language locale, e.g. "en-US".
	Locale string
	// Lazy starts CEF only when Start is first called (a page opens), not at once.
	Lazy bool
	// Switches are extra Chromium switches, "name" or "name=value". disable-features values
	// are merged with CEF's own.
	Switches []string
}

// DefaultSwitches are always given: no keychain prompt or background traffic, file:// pages
// may load their fonts and frames (as Electron allows), timers aren't throttled (Electron's
// backgroundThrottling: false), colours are sRGB (frames go to a terminal), and no clone of the
// signed bundle is left behind.
var DefaultSwitches = []string{
	"use-mock-keychain",
	"disable-background-networking",
	"disable-component-update",
	"no-first-run",
	"allow-file-access-from-files",
	"disable-background-timer-throttling",
	"disable-renderer-backgrounding",
	"disable-backgrounding-occluded-windows",
	"force-color-profile=srgb",
	"disable-features=MacAppCodeSignClone",
}

var (
	mainCalled atomic.Bool
	started    atomic.Bool // CEF is initialized and its loop runs
	browsers   sync.Map    // id → *Browser
	nextID     atomic.Int32

	startRequests = make(chan chan error)
)

// Main gives CEF the main thread (which macOS requires of it) and runs run on another
// goroutine. With cfg.Lazy, CEF starts only when the program first opens a page (Start), so a
// run that never draws never pays for it. When run returns, every browser is closed, CEF shuts
// down and the process exits with run's code. Call it from main():
//
//	func main() { cef.Main(cef.Config{Lazy: true}, func() int { return launcher.Main(app.Apps()) }) }
func Main(cfg Config, run func() int) {
	if !mainCalled.CompareAndSwap(false, true) {
		panic("cef.Main called twice")
	}
	done := make(chan int, 1)
	var reply chan error
	if cfg.Lazy {
		go func() { done <- run() }()
		select {
		case code := <-done:
			os.Exit(code)
		case reply = <-startRequests:
		}
	}
	cache, temporary, err := initialize(cfg)
	if reply != nil {
		reply <- err
	}
	if err != nil {
		if !cfg.Lazy {
			fmt.Fprintln(os.Stderr, "cef:", err)
			os.Exit(1)
		}
		os.Exit(<-done) // no CEF: the program carries on without pages
	}
	started.Store(true)
	go func() {
		for r := range startRequests {
			r <- nil
		}
	}()
	if !cfg.Lazy {
		go func() { done <- run() }()
	}
	code := 0
	go func() {
		code = <-done
		C.cefp_quit()
	}()
	C.cefp_run()
	C.cefp_shutdown()
	if temporary {
		os.RemoveAll(cache)
	}
	os.Exit(code)
}

// Start makes sure CEF runs, starting it on the main thread under a lazy Main. It fails when
// Main isn't running the program.
func Start() error {
	if started.Load() {
		return nil
	}
	if !mainCalled.Load() {
		return errors.New("cef: the program does not run under cef.Main, which CEF needs for the main thread")
	}
	reply := make(chan error)
	startRequests <- reply
	return <-reply
}

func initialize(cfg Config) (cache string, temporary bool, err error) {
	if cfg.Stderr != "" {
		if f, err := os.OpenFile(cfg.Stderr, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			syscall.Dup2(int(f.Fd()), 1)
			syscall.Dup2(int(f.Fd()), 2)
		}
	}
	cache = cfg.CacheDir
	temporary = cache == ""
	if temporary {
		dir, err := os.MkdirTemp("", "claudesaurus-cef-")
		if err != nil {
			return "", false, err
		}
		cache = dir
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			cache = resolved // CEF wants cache_path under root_cache_path literally
		}
	}
	argv := make([]*C.char, len(os.Args)+1)
	for i, a := range os.Args {
		argv[i] = C.CString(a)
	}
	switches := strings.Join(append(append([]string{}, DefaultSwitches...), cfg.Switches...), "\n")
	cCache, cSwitches := C.CString(cache), C.CString(switches)
	cLog, cLocale := C.CString(cfg.LogFile), C.CString(cfg.Locale)
	if rc := C.cefp_init(C.int(len(os.Args)), &argv[0], cCache, cSwitches, cLog, cLocale); rc != 0 {
		if temporary {
			os.RemoveAll(cache)
		}
		return "", false, fmt.Errorf("initialize failed (%d); is the program inside its app bundle?", int(rc))
	}
	return cache, temporary, nil
}

func systemDark() bool { return C.cefp_system_dark() != 0 }

// DisplayScale is the backing scale of the screen under the pointer, as PixelGUI's
// hostDisplayScale reads it from Electron (PIXEL_DISPLAY_SCALE overrides it).
func DisplayScale() float64 {
	var v float64
	if _, err := fmt.Sscan(os.Getenv("PIXEL_DISPLAY_SCALE"), &v); err == nil && v > 0 {
		return v
	}
	return float64(C.cefp_display_scale())
}

// DisplayHz is the screen's refresh rate, PixelGUI's default frame rate (PIXEL_FPS overrides it).
func DisplayHz() int {
	var v int
	if _, err := fmt.Sscan(os.Getenv("PIXEL_FPS"), &v); err == nil && v > 0 {
		return min(240, v)
	}
	hz := int(C.cefp_display_hz())
	if hz <= 0 {
		return 60
	}
	return min(240, hz)
}

// WritePasteboard puts text on the system pasteboard (Electron's clipboard.writeText).
func WritePasteboard(text string) {
	c := C.CString(text)
	defer C.free(unsafe.Pointer(c))
	C.cefp_pasteboard_write(c)
}

// ReadPasteboard reads the system pasteboard as text.
func ReadPasteboard() string {
	c := C.cefp_pasteboard_read()
	defer C.free(unsafe.Pointer(c))
	return C.GoString(c)
}

// BundlePath is the app bundle the running binary is in, or "" if it isn't in one.
func BundlePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	if strings.HasSuffix(dir, ".app") {
		return dir
	}
	return ""
}

func lookup(id C.int) *Browser {
	if v, ok := browsers.Load(int(id)); ok {
		return v.(*Browser)
	}
	return nil
}

//export goOnCreated
func goOnCreated(id C.int) {
	if b := lookup(id); b != nil {
		b.onCreated()
	}
}

//export goOnClosed
func goOnClosed(id C.int) {
	if b := lookup(id); b != nil {
		browsers.Delete(int(id))
		b.onClosed()
	}
}

//export goOnAllClosed
func goOnAllClosed() {}

//export goOnPaint
func goOnPaint(id C.int, popup C.int, pixels unsafe.Pointer, width, height, stride, nrects C.int, rects *C.cefp_rect) {
	b := lookup(id)
	if b == nil || pixels == nil {
		return
	}
	src := unsafe.Slice((*byte)(pixels), int(stride)*int(height))
	cr := unsafe.Slice(rects, int(nrects))
	damage := make([]rect, len(cr))
	for i, r := range cr {
		damage[i] = rect{X: int(r.x), Y: int(r.y), W: int(r.w), H: int(r.h)}
	}
	if popup != 0 {
		b.frames.paintPopup(src, int(width), int(height), int(stride))
		return
	}
	b.frames.paint(src, int(width), int(height), int(stride), damage)
}

//export goOnPopupShow
func goOnPopupShow(id C.int, show C.int) {
	if b := lookup(id); b != nil {
		b.frames.showPopup(show != 0)
		if show == 0 {
			C.cefp_invalidate(id)
		}
	}
}

//export goOnPopupRect
func goOnPopupRect(id C.int, x, y, w, h C.int) {
	if b := lookup(id); b != nil {
		b.frames.placePopup(rect{X: int(x), Y: int(y), W: int(w), H: int(h)})
	}
}

//export goOnCursor
func goOnCursor(id C.int, kind C.int) {
	if b := lookup(id); b != nil && b.events.OnCursor != nil {
		b.events.OnCursor(int(kind))
	}
}

//export goOnIPC
func goOnIPC(id C.int, invoke, request C.int, channel, payload *C.char) {
	if b := lookup(id); b != nil && b.events.OnIPC != nil {
		b.events.OnIPC(IPC{Invoke: invoke != 0, Request: int(request), Channel: C.GoString(channel), Payload: C.GoString(payload)})
	}
}

//export goOnDevTools
func goOnDevTools(id C.int, message unsafe.Pointer, size C.int) {
	if b := lookup(id); b != nil {
		b.cdp.receive(C.GoBytes(message, size))
	}
}

//export goOnTitle
func goOnTitle(id C.int, title *C.char) {
	if b := lookup(id); b != nil && b.events.OnTitle != nil {
		b.events.OnTitle(C.GoString(title))
	}
}

//export goOnAddress
func goOnAddress(id C.int, url *C.char) {
	if b := lookup(id); b != nil && b.events.OnAddress != nil {
		b.events.OnAddress(C.GoString(url))
	}
}

//export goOnLoading
func goOnLoading(id C.int, loading, back, forward C.int) {
	if b := lookup(id); b != nil && b.events.OnLoading != nil {
		b.events.OnLoading(loading != 0, back != 0, forward != 0)
	}
}

//export goOnLoadEnd
func goOnLoadEnd(id C.int, main, status C.int) {
	if b := lookup(id); b != nil && b.events.OnLoadEnd != nil {
		b.events.OnLoadEnd(main != 0, int(status))
	}
}

//export goOnBeforeBrowse
func goOnBeforeBrowse(id C.int, url *C.char, main, gesture C.int) C.int {
	if b := lookup(id); b != nil && b.events.OnBeforeBrowse != nil && b.events.OnBeforeBrowse(C.GoString(url), main != 0, gesture != 0) {
		return 1
	}
	return 0
}

//export goOnOpenWindow
func goOnOpenWindow(id C.int, url *C.char, disposition, gesture C.int) C.int {
	if b := lookup(id); b != nil && b.events.OnOpenWindow != nil {
		b.events.OnOpenWindow(C.GoString(url), int(disposition), gesture != 0)
	}
	return 1
}

//export goOnContextMenu
func goOnContextMenu(id C.int, x, y, editable C.int, link, selection *C.char, flags C.int) {
	if b := lookup(id); b != nil && b.events.OnContextMenu != nil {
		b.events.OnContextMenu(ContextMenu{X: int(x), Y: int(y), Editable: editable != 0,
			LinkURL: C.GoString(link), SelectionText: C.GoString(selection), EditFlags: int(flags)})
	}
}

//export goOnConsole
func goOnConsole(id C.int, level C.int, message, source *C.char, line C.int) {
	if b := lookup(id); b != nil && b.events.OnConsole != nil {
		b.events.OnConsole(int(level), C.GoString(message), C.GoString(source), int(line))
	}
}

//export goOnRenderGone
func goOnRenderGone(id C.int, status C.int) {
	if b := lookup(id); b != nil && b.events.OnRenderGone != nil {
		b.events.OnRenderGone(int(status))
	}
}
