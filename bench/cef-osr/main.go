// cefbench drives CEF off-screen rendering from Go for the bench/ contract.
// It is the CEF browser process: CEF's message loop owns the main thread and
// the benchmark script runs in a goroutine.
package main

/*
#cgo CFLAGS: -I${SRCDIR}/shim
#cgo LDFLAGS: -L${SRCDIR}/out/lib -lcefshim -lcef_dll_wrapper -lc++ -framework Cocoa -framework IOSurface
#include <stdlib.h>
#include "shim.h"
*/
import "C"

import (
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

func init() {
	// CEF and Cocoa must run on the main thread.
	runtime.LockOSThread()
}

type result struct {
	Engine         string   `json:"engine"`
	Page           string   `json:"page"`
	ColdStartMs    *float64 `json:"cold_start_ms"`
	ReadyMs        *float64 `json:"ready_ms"`
	RssMb          *float64 `json:"rss_mb"`
	IdleCPUPct     *float64 `json:"idle_cpu_pct"`
	AnimFPS        *float64 `json:"anim_fps"`
	AnimCPUPct     *float64 `json:"anim_cpu_pct"`
	ScrollP50Ms    *float64 `json:"scroll_p50_ms"`
	ScrollP95Ms    *float64 `json:"scroll_p95_ms"`
	FrameTransport string   `json:"frame_transport"`
	DamageRects    bool     `json:"damage_rects"`
	JS             bool     `json:"js"`
	Notes          string   `json:"notes"`
}

// host holds the frame the Go process received and the events seen so far.
// Callbacks arrive on the CEF UI thread; the script goroutine reads under mu.
type host struct {
	mu        sync.Mutex
	w, h      int
	buf       []byte // BGRA, w*h*4, updated from dirty rects
	frames    int
	fullRects int // paints whose dirty rect covered the whole view

	start        time.Time
	firstContent time.Time
	title        string
	titleCh      chan string
	readySeen    bool
	readyAt      time.Time
	lastFrame    time.Time
	readyCh      chan struct{}
	closedCh     chan struct{}

	scrollY      float64
	scrollSends  []time.Time
	scrollTarget []float64
	scrollLat    []time.Duration
	scrollNext   int
}

var h = &host{
	titleCh:  make(chan string, 16),
	readyCh:  make(chan struct{}),
	closedCh: make(chan struct{}),
}

//export goOnPaint
func goOnPaint(accelerated C.int, buf unsafe.Pointer, width, height, stride, nrects C.int, rects *C.cefb_rect) {
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	w, ht, st := int(width), int(height), int(stride)
	if w > h.w {
		w = h.w
	}
	if ht > h.h {
		ht = h.h
	}
	src := unsafe.Slice((*byte)(buf), st*int(height))
	rs := unsafe.Slice(rects, int(nrects))
	for _, r := range rs {
		x0, y0 := clamp(int(r.x), 0, w), clamp(int(r.y), 0, ht)
		x1, y1 := clamp(int(r.x+r.w), 0, w), clamp(int(r.y+r.h), 0, ht)
		if x0 == 0 && y0 == 0 && x1 == h.w && y1 == h.h {
			h.fullRects++
		}
		for y := y0; y < y1; y++ {
			copy(h.buf[(y*h.w+x0)*4:(y*h.w+x1)*4], src[y*st+x0*4:y*st+x1*4])
		}
	}
	h.frames++
	if len(h.scrollSends) > 0 && h.scrollNext < 4 {
		debugf("paint, %d rects, scrollY %.0f", int(nrects), h.scrollY)
	}
	if h.frames == 1 {
		debugf("first paint")
	}
	if h.firstContent.IsZero() && hasContent(h.buf, h.w, h.h) {
		h.firstContent = now
	}
	h.lastFrame = now
	if h.readySeen && h.readyAt.IsZero() {
		h.readyAt = now
		close(h.readyCh)
	}
	for h.scrollNext < len(h.scrollSends) && h.scrollY >= h.scrollTarget[h.scrollNext]-0.5 {
		h.scrollLat = append(h.scrollLat, now.Sub(h.scrollSends[h.scrollNext]))
		h.scrollNext++
	}
}

//export goOnTitle
func goOnTitle(title *C.char) {
	s := C.GoString(title)
	h.mu.Lock()
	h.title = s
	if s == "ready" {
		debugf("title ready")
		h.readySeen = true
	}
	h.mu.Unlock()
	select {
	case h.titleCh <- s:
	default:
	}
}

//export goOnScroll
func goOnScroll(x, y C.double) {
	h.mu.Lock()
	h.scrollY = float64(y)
	debugf("scroll offset %.0f", float64(y))
	h.mu.Unlock()
}

//export goOnClosed
func goOnClosed() {
	close(h.closedCh)
}

// libHash is set by build.sh so that Go relinks when the C++ libraries change.
var libHash string

var debug = os.Getenv("CEFB_DEBUG") != ""

func debugf(format string, args ...any) {
	if debug {
		fmt.Fprintf(os.Stderr, "[%8.1fms] %s\n", float64(time.Since(h.start).Microseconds())/1000, fmt.Sprintf(format, args...))
	}
}

func clamp(v, lo, hi int) int {
	return max(lo, min(v, hi))
}

// hasContent reports whether a frame shows more than a blank white view.
func hasContent(buf []byte, w, ht int) bool {
	first := [4]byte(buf[0:4])
	if first != [4]byte{255, 255, 255, 255} {
		return true
	}
	for y := 0; y < ht; y += 7 {
		for x := 0; x < w; x += 5 {
			i := (y*w + x) * 4
			if [4]byte(buf[i:i+4]) != first {
				return true
			}
		}
	}
	return false
}

func ms(d time.Duration) *float64 {
	v := math.Round(float64(d.Microseconds())/10) / 100
	return &v
}

func f(v float64) *float64 {
	v = math.Round(v*100) / 100
	return &v
}

func main() {
	page := flag.String("page", "", "absolute path of the .html page")
	width := flag.Int("width", 800, "viewport width in CSS pixels")
	height := flag.Int("height", 600, "viewport height in CSS pixels")
	scale := flag.Float64("scale", 2, "device scale factor")
	out := flag.String("out", "", "output directory")
	seconds := flag.Float64("seconds", 5, "idle and animation period")
	mode := flag.String("mode", "iosurface", "frame path: iosurface (OnAcceleratedPaint) or cpu (OnPaint)")
	fps := flag.Int("fps", 60, "windowless_frame_rate")
	flag.Parse()
	if *page == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "usage: run --page <abs .html> --out <dir> [--width 800 --height 600 --scale 2 --seconds 5 --mode iosurface|cpu]")
		os.Exit(2)
	}
	accelerated := *mode == "iosurface"
	h.start = processStart()
	debugf("main")
	h.w, h.h = int(float64(*width)**scale), int(float64(*height)**scale)
	h.buf = make([]byte, h.w*h.h*4)
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fatal(err)
	}
	cache, err := os.MkdirTemp("", "cefbench-cache-")
	if err != nil {
		fatal(err)
	}
	// CEF compares paths literally; /var is a symlink to /private/var.
	if cache, err = filepath.EvalSymlinks(cache); err != nil {
		fatal(err)
	}
	defer os.RemoveAll(cache)

	// CEF parses argv for Chromium switches; our flags are ignored there.
	argv := make([]*C.char, 0, len(os.Args))
	for _, a := range append(os.Args, strings.Fields(os.Getenv("CEFB_CHROMIUM_ARGS"))...) {
		argv = append(argv, C.CString(a))
	}
	ccache := C.CString(cache)
	if rc := C.cefb_init(C.int(len(argv)), &argv[0], ccache, C.int(*fps)); rc != 0 {
		fatal(fmt.Errorf("cefb_init failed: %d", rc))
	}
	debugf("cefb_init returned")
	url := C.CString("file://" + *page)
	C.cefb_create_browser(url, C.int(*width), C.int(*height), C.float(*scale), boolInt(accelerated), C.int(*fps))

	res := result{Engine: "cef-osr", Page: filepath.Base(*page), DamageRects: true}
	if accelerated {
		res.FrameTransport = "iosurface"
	} else {
		res.FrameTransport = "bitmap-copy"
	}
	go func() {
		script(&res, *out, *seconds, *width, *height, *scale)
		C.cefb_close()
	}()
	C.cefb_run()
	C.cefb_shutdown()

	// Everything CEF started must be gone before we report. Chromium leaves
	// its exited children unreaped, so reap them here.
	deadline := time.Now().Add(5 * time.Second)
	for {
		for {
			var ws syscall.WaitStatus
			if pid, _ := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil); pid <= 0 {
				break
			}
		}
		if len(treePids()) == 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(treePids()) - 1; n > 0 {
		res.Notes += fmt.Sprintf(" %d child processes outlived CefShutdown.", n)
	}
	res.Notes += fmt.Sprintf(" %d frames received in all, %d of them with a full-view damage rect.", h.frames, h.fullRects)
	res.Notes = strings.TrimSpace(res.Notes)
	js, _ := json.MarshalIndent(res, "", "  ")
	js = append(js, '\n')
	os.Stdout.Write(js)
	name := strings.TrimSuffix(res.Page, filepath.Ext(res.Page))
	if err := os.WriteFile(filepath.Join(*out, name+".json"), js, 0o644); err != nil {
		fatal(err)
	}
}

func script(res *result, out string, seconds float64, cssW, cssH int, scale float64) {
	var notes []string
	defer func() { res.Notes += strings.Join(notes, " ") }()
	period := time.Duration(seconds * float64(time.Second))

	select {
	case <-h.readyCh:
	case <-time.After(30 * time.Second):
		notes = append(notes, "Page never set title \"ready\" within 30s.")
		return
	}
	// The first frame after the title can predate it (CEF delivers the title
	// and the frames on separate paths), so the ready frame is the last of the
	// burst that follows: the one after which no frame comes for 100ms.
	// Pages that never go quiet (animations) keep the first frame's time.
	var frame []byte
	for {
		time.Sleep(10 * time.Millisecond)
		h.mu.Lock()
		quiet := time.Since(h.lastFrame) >= 100*time.Millisecond
		capped := time.Since(h.readyAt) >= time.Second
		if quiet || capped {
			res.JS = true
			first := h.readyAt.Sub(h.start)
			res.ReadyMs = ms(first)
			if quiet {
				res.ReadyMs = ms(h.lastFrame.Sub(h.start))
				notes = append(notes, fmt.Sprintf("First frame after the title came at %.0f ms; frames settled at %.0f ms (ready_ms).", first.Seconds()*1000, *res.ReadyMs))
			} else {
				notes = append(notes, "Frames never settled after the title (animating page); ready_ms is the first frame after it and the PNG is 1s later.")
			}
			if !h.firstContent.IsZero() {
				res.ColdStartMs = ms(h.firstContent.Sub(h.start))
			}
			frame = append([]byte(nil), h.buf...)
			h.mu.Unlock()
			break
		}
		h.mu.Unlock()
	}

	name := strings.TrimSuffix(res.Page, filepath.Ext(res.Page))
	if err := savePNG(filepath.Join(out, name+".png"), frame, h.w, h.h); err != nil {
		notes = append(notes, "PNG: "+err.Error())
	}

	// Idle.
	h.mu.Lock()
	idleFrames0 := h.frames
	h.mu.Unlock()
	u0, t0 := treeUsage(), time.Now()
	time.Sleep(period)
	u1, t1 := treeUsage(), time.Now()
	res.IdleCPUPct = f(cpuPercent(u0, u1, t1.Sub(t0)))
	res.RssMb = f(float64(u1.rss) / (1 << 20))
	h.mu.Lock()
	idleFrames := h.frames - idleFrames0
	h.mu.Unlock()
	notes = append(notes, fmt.Sprintf("%d processes in tree, physical footprint %.0f MB; %d frames during idle.", u1.procs, float64(u1.footprint)/(1<<20), idleFrames))
	if debug {
		h.mu.Lock()
		late := append([]byte(nil), h.buf...)
		h.mu.Unlock()
		savePNG(filepath.Join(out, name+"-late.png"), late, h.w, h.h)
	}

	switch res.Page {
	case "canvas-anim.html":
		pageFrames := func() int {
			v, _ := strconv.Atoi(evalTitle("window.__frames()", "frames:"))
			return v
		}
		pf0 := pageFrames()
		h.mu.Lock()
		f0 := h.frames
		h.mu.Unlock()
		u0, t0 := treeUsage(), time.Now()
		time.Sleep(period)
		u1, t1 := treeUsage(), time.Now()
		h.mu.Lock()
		f1 := h.frames
		h.mu.Unlock()
		pf1 := pageFrames()
		el := t1.Sub(t0)
		res.AnimFPS = f(float64(f1-f0) / el.Seconds())
		res.AnimCPUPct = f(cpuPercent(u0, u1, el))
		notes = append(notes, fmt.Sprintf("Page rAF ran %.1f/s over the animation window.", float64(pf1-pf0)/el.Seconds()))
	case "scroll-long.html":
		h.mu.Lock()
		startY := h.scrollY
		h.mu.Unlock()
		begin := time.Now()
		for i := 0; i < 60; i++ {
			next := begin.Add(time.Duration(i) * 16 * time.Millisecond)
			time.Sleep(time.Until(next))
			h.mu.Lock()
			h.scrollSends = append(h.scrollSends, time.Now())
			if i < 4 {
				debugf("wheel %d", i)
			}
			// CEF reports the scroll offset in device pixels.
			h.scrollTarget = append(h.scrollTarget, startY+float64(100*(i+1))*scale)
			h.mu.Unlock()
			C.cefb_wheel(C.int(cssW/2), C.int(cssH/2), 0, -100)
		}
		time.Sleep(time.Second)
		h.mu.Lock()
		lat := append([]time.Duration(nil), h.scrollLat...)
		endY := h.scrollY
		h.mu.Unlock()
		jsY := evalTitle("scrollY", "y:")
		notes = append(notes, fmt.Sprintf("Wheel events of -100 moved the page to scrollY=%s CSS px (CEF scroll offset %.0f); %d/60 matched to a frame.", jsY, endY-startY, len(lat)))
		if len(lat) > 0 {
			sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
			res.ScrollP50Ms = ms(lat[len(lat)*50/100])
			res.ScrollP95Ms = ms(lat[min(len(lat)-1, len(lat)*95/100)])
		}
	}
}

// evalTitle runs expr in the page and reads its value back through the title.
func evalTitle(expr, prefix string) string {
	js := C.CString(fmt.Sprintf("document.title=%q+(%s)", prefix, expr))
	defer C.free(unsafe.Pointer(js))
	C.cefb_eval(js)
	timeout := time.After(2 * time.Second)
	for {
		select {
		case s := <-h.titleCh:
			if v, ok := strings.CutPrefix(s, prefix); ok {
				return v
			}
		case <-timeout:
			return "?"
		}
	}
}

func savePNG(path string, bgra []byte, w, ht int) error {
	img := image.NewNRGBA(image.Rect(0, 0, w, ht))
	for i := 0; i < len(bgra); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bgra[i+2], bgra[i+1], bgra[i], 255
	}
	fh, err := os.Create(path)
	if err != nil {
		return err
	}
	defer fh.Close()
	return png.Encode(fh, img)
}

func boolInt(b bool) C.int {
	if b {
		return 1
	}
	return 0
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "cefbench:", err)
	os.Exit(1)
}
