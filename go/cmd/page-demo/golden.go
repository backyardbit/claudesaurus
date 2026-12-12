//go:build darwin

package main

// "page-demo golden" renders one state of spec/golden through the CEF page host, for
// spec/golden/capture.mjs --target (run it through golden-target.sh). It reproduces what
// capture.mjs does with Playwright — the same page served over HTTP, the fixture bridge, Playwright's
// own fake clock, the same steps, animations finished and the caret hidden — but every click and
// key goes through the host's terminal input path, and the PNG is the last frame Go received.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

type goldenState struct {
	PreviewClock string `json:"previewClock"`
	State        string `json:"state"`
	Viewport     struct {
		Width  int     `json:"width"`
		Height int     `json:"height"`
		Scale  float64 `json:"scale"`
	} `json:"viewport"`
	Page     string          `json:"page"`
	Query    string          `json:"query"`
	Epoch    int64           `json:"epoch"`
	Chat     json.RawMessage `json:"chat"`
	PR       json.RawMessage `json:"pr"`
	Projects json.RawMessage `json:"projects"`
	Steps    []goldenStep    `json:"steps"`
}

type goldenStep struct {
	Run            *float64        `json:"run"`
	Wait           *float64        `json:"wait"`
	WaitFor        *string         `json:"waitFor"`
	Type           *string         `json:"type"`
	Press          *string         `json:"press"`
	Click          *string         `json:"click"`
	Hover          *string         `json:"hover"`
	ScrollIntoView *string         `json:"scrollIntoView"`
	Scroll         *string         `json:"scroll"`
	Top            json.RawMessage `json:"top"`
	Paste          json.RawMessage `json:"paste"`
	HasText        *string         `json:"hasText"`
	Nth            *int            `json:"nth"`
	Frame          *string         `json:"frame"`
	At             *struct{ X, Y int }
}

func golden(args []string) {
	fs := flag.NewFlagSet("golden", flag.ExitOnError)
	repo := fs.String("repo", findRepo(), "the claudesaurus checkout")
	dist := fs.String("dist", "", "the built pages to serve (default: the checkout's dist/)")
	clockFile := fs.String("clock", "", "Playwright's clock source (golden-target.sh extracts it)")
	gpu := fs.Bool("gpu", true, "GPU raster and compositing (false: Chromium's software paths)")
	cpuRaster := fs.Bool("cpu-raster", false, "rasterize on the CPU (--disable-gpu-rasterization); compositing and IOSurface frames stay on the GPU")
	software := fs.Bool("software", false, "CPU frames (OnPaint) instead of IOSurfaces")
	logFile := fs.String("log", "", "log file (default: GOLDEN_OUT with .log)")
	emulate := fs.Bool("emulate", false, "set the viewport with Emulation.setDeviceMetricsOverride, as Playwright does")
	screen1x := fs.Bool("screen1x", false, "with -emulate: a 1x screen, as headless Chromium has (only the -cdpshot image is right)")
	preview := fs.Bool("verify-preview", false, "check the conversation canvas in the simulated terminal")
	cdpShot := fs.Bool("cdpshot", false, "also save CEF's own Page.captureScreenshot next to GOLDEN_OUT (.cdp.png), to tell the frame path from the engine")
	fs.Parse(args)

	stateFile, out := os.Getenv("GOLDEN_STATE"), os.Getenv("GOLDEN_OUT")
	if stateFile == "" || out == "" {
		fmt.Fprintln(os.Stderr, "golden: GOLDEN_STATE and GOLDEN_OUT must be set (run through spec/golden/capture.mjs --target)")
		os.Exit(2)
	}
	if *logFile == "" {
		*logFile = strings.TrimSuffix(out, ".png") + ".log"
	}
	var st goldenState
	data, err := os.ReadFile(stateFile)
	if err == nil {
		err = json.Unmarshal(data, &st)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "golden:", err)
		os.Exit(1)
	}
	clock, err := os.ReadFile(*clockFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "golden: the clock source:", err)
		os.Exit(1)
	}
	logOut, err := os.Create(*logFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	logger := log.New(logOut, "", log.Lmicroseconds)

	// What capture.mjs's Playwright context sets: UTC, en-US, and headless Chromium's switches
	// for a fine pointer that hovers. Keep the normal host scrollbar settings.
	os.Setenv("TZ", "UTC")
	switches := []string{
		"mute-audio",
		"blink-settings=primaryHoverType=2,availableHoverTypes=2,primaryPointerType=4,availablePointerTypes=4",
	}
	if *cpuRaster {
		switches = append(switches, "disable-gpu-rasterization")
	}
	if !*gpu {
		switches = append(switches, "disable-gpu", "disable-gpu-compositing")
	}
	settleMs := settleFor(*repo, st.State)
	cef.Main(cef.Config{Stderr: *logFile + ".stderr", Locale: "en-US", Switches: switches}, func() int {
		if err := renderGolden(*preview, logger, *repo, *dist, st, string(clock), settleMs, *software, out, *cdpShot, *emulate, *screen1x); err != nil {
			logger.Println("error:", err)
			fmt.Fprintf(os.Stderr, "golden %s: %v\n", st.State, err)
			return 1
		}
		return 0
	})
}

// settleFor reads a state's settleMs from states.json (capture.mjs doesn't pass it on).
func settleFor(repo, name string) time.Duration {
	var states struct {
		States []struct {
			Name     string `json:"name"`
			SettleMs *int   `json:"settleMs"`
		} `json:"states"`
	}
	data, _ := os.ReadFile(filepath.Join(repo, "spec", "golden", "states.json"))
	json.Unmarshal(data, &states)
	for _, s := range states.States {
		if s.Name == name && s.SettleMs != nil {
			return time.Duration(*s.SettleMs) * time.Millisecond
		}
	}
	return 150 * time.Millisecond
}

// serveDist serves dist/ over HTTP as capture.mjs does (no redirects, its content types).
func serveDist(dist string) (string, func(), error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	types := map[string]string{".html": "text/html", ".js": "text/javascript", ".mjs": "text/javascript",
		".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".json": "application/json",
		".wasm": "application/wasm", ".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf"}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file := filepath.Join(dist, filepath.FromSlash(path.Clean(r.URL.Path)))
		info, err := os.Stat(file)
		if !strings.HasPrefix(file, dist) || err != nil || info.IsDir() {
			w.WriteHeader(404)
			return
		}
		kind, ok := types[filepath.Ext(file)]
		if !ok {
			kind = "application/octet-stream"
		}
		w.Header().Set("content-type", kind)
		f, err := os.Open(file)
		if err != nil {
			w.WriteHeader(404)
			return
		}
		defer f.Close()
		http.ServeContent(w, r, "", time.Time{}, f)
	})}
	go srv.Serve(ln)
	return "http://" + ln.Addr().String(), func() { srv.Close() }, nil
}

// goldenTerm stands in for the terminal: a pane exactly the viewport, at the viewport's scale.
type goldenTerm struct {
	width, height int
}

func (g goldenTerm) Events() <-chan term.Event { return nil }
func (g goldenTerm) Size() term.ResizeEvent {
	return term.ResizeEvent{Cols: g.width / 16, Rows: g.height / 32, Width: g.width, Height: g.height, CellWidth: 16, CellHeight: 32}
}
func (g goldenTerm) Colors() term.Colors                          { return term.Colors{} }
func (g goldenTerm) Caps() term.Caps                              { return term.Caps{KittyKeyboard: true} }
func (g goldenTerm) NewSurface(term.SurfaceOptions) *term.Surface { return nil }
func (g goldenTerm) SetTitle(string)                              {}
func (g goldenTerm) SetClipboard(string)                          {}
func (g goldenTerm) SetPointer(string)                            {}

// discard is a presenter that drops frames; the PNG comes from the browser's latest frame.
type discard struct{}

func (discard) Present(f term.Frame, _ ...term.Rect) {
	if f.Release != nil {
		f.Release()
	}
}
func (discard) Close() {}

type goldenRun struct {
	log   *log.Logger
	host  *cef.Host
	scale float64

	mu       sync.Mutex
	contexts map[int]bool    // default execution contexts in the page process
	iframes  map[string]bool // DevTools sessions for out-of-process frames
	// inits are the scripts every new document gets, in order (Playwright's init scripts).
	inits []string
}

func renderGolden(verifyPreview bool, logger *log.Logger, repo, dist string, st goldenState, clock string, settle time.Duration, software bool, out string, cdpShot, emulate, screen1x bool) error {
	if dist == "" {
		dist = filepath.Join(repo, "dist")
	}
	base, stop, err := serveDist(dist)
	if err != nil {
		return err
	}
	defer stop()
	scale := st.Viewport.Scale
	if scale == 0 {
		scale = 2
	}
	bridge, err := os.ReadFile(filepath.Join(repo, "spec", "golden", "fixtures", "bridge.js"))
	if err != nil {
		return err
	}
	config, _ := json.Marshal(map[string]any{"previewClock": st.PreviewClock, "epoch": st.Epoch, "chat": nullable(st.Chat), "pr": nullable(st.PR), "projects": nullable(st.Projects)})
	now := time.Now().UnixMilli()
	// capture.mjs: page.addInitScript(bridge), then clock.install (the clock's source and a log
	// entry) and clock.pauseAt (another log entry); each new document replays the log.
	inits := []string{
		fmt.Sprintf("globalThis.__GOLDEN__ = %s;\n%s", config, bridge),
		fmt.Sprintf("(() => {\n  const module = {};\n  %s\n  if (!globalThis.__pwClock)\n    globalThis.__pwClock = (module.exports.inject())(globalThis, \"chromium\");\n})();", clock),
		fmt.Sprintf("globalThis.__pwClock.controller.log('install', %d, %d)", now, st.Epoch),
		fmt.Sprintf("globalThis.__pwClock.controller.log('pauseAt', %d, %d)", now, st.Epoch),
	}
	// A sandboxed preview can start running before its target attaches. Install
	// the clock in CEF's context callback too, but only for srcdoc. If both
	// hooks reach the same document the second must not reset its clock.
	clockInit := "if (!globalThis.__pwClock) {\n" + strings.Join(inits[1:], "\n") + "\n}"
	inits = []string{inits[0], clockInit}
	width, height := int(float64(st.Viewport.Width)*scale), int(float64(st.Viewport.Height)*scale)
	if screen1x {
		scale = 1 // a view of width×height DIPs on a 1x screen, the viewport emulated inside it
	}
	g := &goldenRun{log: logger, scale: scale, contexts: map[int]bool{}}
	loaded := make(chan struct{}, 4)
	opts := cef.Options{
		Terminal:    goldenTerm{width: width, height: height},
		URL:         "about:blank",
		NoBridge:    true,
		InitScripts: []string{`if (location.href === "about:srcdoc") ` + clockInit},
		Software:    software,
		Surface:     discard{},
		Scale:       scale,
		Zoom:        1,
		ColorScheme: "light",
		Log:         logger.Printf,
	}
	var v *verifier
	if verifyPreview {
		v, err = newVerifier(logger, filepath.Dir(out), width/verifyCellW, height/verifyCellH)
		if err != nil {
			return err
		}
		defer v.close()
		v.surface = v.t.NewSurface(term.SurfaceOptions{Z: 1})
		opts.Surface, opts.FrameTap = v, v.tap
	}
	host, err := cef.OpenHost(opts)
	if err != nil {
		return err
	}
	defer host.Close()
	g.host = host
	b := host.Browser()
	// Install on the page and attached frames without pausing them. The PR
	// frame needs the page scripts, and isolated previews need their own ticks.
	g.iframes = make(map[string]bool)
	g.inits = inits
	b.OnCDPEvent("Target.attachedToTarget", func(p json.RawMessage) {
		var e struct {
			SessionID  string
			TargetInfo struct {
				Type string
			}
		}
		if json.Unmarshal(p, &e) != nil {
			return
		}
		if e.TargetInfo.Type != "iframe" {
			return
		}
		g.mu.Lock()
		g.iframes[e.SessionID] = true
		scripts := append([]string(nil), g.inits...)
		g.mu.Unlock()
		go func() {
			for _, js := range scripts {
				b.CDPSession(e.SessionID, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": js}, 5*time.Second)
			}
		}()
	})
	b.OnCDPEvent("Target.detachedFromTarget", func(p json.RawMessage) {
		var e struct{ SessionID string }
		if json.Unmarshal(p, &e) == nil {
			g.mu.Lock()
			delete(g.iframes, e.SessionID)
			g.mu.Unlock()
		}
	})
	if _, err := b.CDP("Target.setAutoAttach", map[string]any{
		"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true,
		"filter": []map[string]string{{"type": "iframe"}},
	}, 5*time.Second); err != nil {
		return err
	}
	b.OnCDPEvent("Runtime.executionContextCreated", func(p json.RawMessage) {
		var e struct {
			Context struct {
				ID      int `json:"id"`
				AuxData struct {
					IsDefault bool `json:"isDefault"`
				} `json:"auxData"`
			} `json:"context"`
		}
		if json.Unmarshal(p, &e) == nil && e.Context.AuxData.IsDefault {
			g.mu.Lock()
			g.contexts[e.Context.ID] = true
			g.mu.Unlock()
		}
	})
	b.OnCDPEvent("Runtime.executionContextDestroyed", func(p json.RawMessage) {
		var e struct {
			ID int `json:"executionContextId"`
		}
		if json.Unmarshal(p, &e) == nil {
			g.mu.Lock()
			delete(g.contexts, e.ID)
			g.mu.Unlock()
		}
	})
	b.OnCDPEvent("Runtime.executionContextsCleared", func(json.RawMessage) {
		g.mu.Lock()
		g.contexts = map[int]bool{}
		g.mu.Unlock()
	})
	b.OnCDPEvent("Page.loadEventFired", func(json.RawMessage) {
		select {
		case loaded <- struct{}{}:
		default:
		}
	})
	for _, call := range []struct {
		method string
		params any
	}{
		{"Runtime.enable", nil},
		{"Page.enable", nil},
		{"Emulation.setTimezoneOverride", map[string]any{"timezoneId": "UTC"}},
		{"Emulation.setLocaleOverride", map[string]any{"locale": "en-US"}},
	} {
		if call.method == "Runtime.enable" && emulate {
			b.CDP("Emulation.setDeviceMetricsOverride", map[string]any{"width": st.Viewport.Width, "height": st.Viewport.Height,
				"deviceScaleFactor": st.Viewport.Scale, "mobile": false, "screenWidth": st.Viewport.Width, "screenHeight": st.Viewport.Height}, 5*time.Second)
		}
		if _, err := b.CDP(call.method, call.params, 5*time.Second); err != nil {
			logger.Printf("%s: %v", call.method, err)
		}
	}
	for _, js := range inits {
		if _, err := b.CDP("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": js}, 5*time.Second); err != nil {
			return err
		}
	}
	url := fmt.Sprintf("%s/%s/index.html", base, st.Page)
	if st.Query != "" {
		url += "?" + st.Query
	}
	for len(loaded) > 0 {
		<-loaded
	}
	b.Load(url)
	select {
	case <-loaded:
	case <-time.After(20 * time.Second):
		return errors.New("the page did not load")
	}
	time.Sleep(300 * time.Millisecond)
	g.settle(0)
	for i, step := range st.Steps {
		if v, err := g.eval(0, scrollState); err == nil {
			logger.Printf("before step %d: scroller %s", i, v)
		}
		if err := g.step(step); err != nil {
			if pix, w, h, cerr := g.capture(); cerr == nil {
				cef.WritePNG(strings.TrimSuffix(out, ".png")+".failed.png", pix, w, h)
			}
			text, _ := g.eval(0, "document.body.innerText.slice(0, 2000)")
			logger.Printf("page text at the failure: %s", text)
			return fmt.Errorf("step %d: %w", i, err)
		}
	}
	if v, err := g.eval(0, scrollState); err == nil {
		logger.Printf("after the steps: scroller %s", v)
	}
	if st.PreviewClock != "" {
		deadline := time.Now().Add(5 * time.Second)
		for {
			at, err := g.eval(0, "window.__goldenPreviewAt")
			if err != nil {
				return err
			}
			if string(at) == "1000" {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("preview clock did not reach 1000ms (got %s)", at)
			}
			time.Sleep(16 * time.Millisecond)
		}
	}
	g.eval(0, "document.fonts.ready")
	time.Sleep(settle)
	if v, err := g.eval(0, scrollState); err == nil {
		logger.Printf("before the screenshot preparation: scroller %s", v)
	}
	anims, _ := g.eval(0, `document.getAnimations().map(a => (a.animationName || a.transitionProperty || a.constructor.name) + ":" + (a.effect?.target?.className || "") + ":" + a.playState + ":" + Math.round(a.currentTime ?? -1)).join(" | ")`)
	logger.Printf("animations: %s", anims)
	g.evalAll(prepareForScreenshot)
	g.eval(0, "document.fonts.ready")
	if v, err := g.eval(0, scrollState); err == nil {
		logger.Printf("after the screenshot preparation: scroller %s", v)
	}
	if st.PreviewClock != "" {
		// Discard partial raster tiles from streaming before capturing the
		// settled page. Damage boundaries can otherwise bisect SVG edges
		// differently between runs even with an identical DOM and clock.
		if _, err := g.eval(0, `document.documentElement.style.visibility = "hidden"`); err != nil {
			return err
		}
		if _, _, _, err := g.capture(); err != nil {
			return err
		}
		if _, err := g.eval(0, `document.documentElement.style.removeProperty("visibility")`); err != nil {
			return err
		}
	}
	pix, w, h, err := g.capture()
	if err != nil {
		return err
	}
	logger.Printf("captured %dx%d after %d frames", w, h, b.FrameCount())
	if cdpShot {
		if result, err := b.CDP("Page.captureScreenshot", map[string]any{"format": "png"}, 10*time.Second); err == nil {
			var r struct {
				Data string `json:"data"`
			}
			json.Unmarshal(result, &r)
			data, _ := base64.StdEncoding.DecodeString(r.Data)
			os.WriteFile(strings.TrimSuffix(out, ".png")+".cdp.png", data, 0o644)
		}
	}
	if err := cef.WritePNG(out, pix, w, h); err != nil {
		return err
	}
	if v != nil {
		return v.checkPreview(g)
	}
	return nil
}

func nullable(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("null")
	}
	return raw
}

// prepareForScreenshot is what Playwright runs in every frame for screenshot({animations:
// "disabled", caret: "hide"}): carets transparent, finite animations finished, infinite ones
// cancelled (and kept so as new ones start).
const prepareForScreenshot = `(() => {
  const collectRoots = (root, roots = []) => {
    roots.push(root);
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT);
    do {
      const node = walker.currentNode;
      const shadowRoot = node instanceof Element ? node.shadowRoot : null;
      if (shadowRoot) collectRoots(shadowRoot, roots);
    } while (walker.nextNode());
    return roots;
  };
  const roots = collectRoots(document);
  for (const root of roots) {
    root.querySelectorAll("input,textarea,[contenteditable]").forEach((element) => {
      element.style.setProperty("caret-color", "transparent", "important");
    });
  }
  const infinite = new Set();
  const handle = (root) => {
    for (const animation of root.getAnimations()) {
      if (!animation.effect || animation.playbackRate === 0 || infinite.has(animation)) continue;
      if (typeof ScrollTimeline !== "undefined" && animation.timeline instanceof ScrollTimeline) continue;
      const endTime = animation.effect.getComputedTiming().endTime;
      if (Number.isFinite(endTime)) {
        try { animation.finish(); } catch {}
      } else {
        try { animation.cancel(); infinite.add(animation); } catch {}
      }
    }
  };
  for (const root of roots) {
    handle(root);
    root.addEventListener("transitionrun", () => handle(root));
    root.addEventListener("animationstart", () => handle(root));
  }
})()`

// eval evaluates in the main frame (context 0) or a given context, awaiting promises.
func (g *goldenRun) eval(context int, expression string) (json.RawMessage, error) {
	return g.evalSession("", context, expression)
}

func (g *goldenRun) evalSession(session string, context int, expression string) (json.RawMessage, error) {
	params := map[string]any{"expression": expression, "awaitPromise": true, "returnByValue": true}
	if context != 0 {
		params["contextId"] = context
	}
	result, err := g.host.Browser().CDPSession(session, "Runtime.evaluate", params, 20*time.Second)
	if err != nil {
		return nil, err
	}
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	json.Unmarshal(result, &r)
	if r.ExceptionDetails != nil {
		return nil, fmt.Errorf("%s %s", r.ExceptionDetails.Text, r.ExceptionDetails.Exception.Description)
	}
	return r.Result.Value, nil
}

func (g *goldenRun) evalAll(expression string) {
	g.mu.Lock()
	type frame struct {
		session string
		id      int
	}
	frames := make([]frame, 0, len(g.contexts)+len(g.iframes))
	for session := range g.iframes {
		frames = append(frames, frame{session: session})
	}
	for id := range g.contexts {
		frames = append(frames, frame{id: id})
	}
	g.mu.Unlock()
	var wg sync.WaitGroup
	for _, f := range frames {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := g.evalSession(f.session, f.id, expression); err != nil {
				g.log.Printf("eval in frame %+v: %v", f, err)
			}
		}()
	}
	wg.Wait()
}

// runFor is page.clock.runFor: a log entry for documents to come, then the frames that exist.
func (g *goldenRun) runFor(ms float64) {
	entry := fmt.Sprintf("globalThis.__pwClock.controller.log('runFor', %d, %v)", time.Now().UnixMilli(), ms)
	g.mu.Lock()
	g.inits = append(g.inits, entry)
	sessions := make([]string, 0, len(g.iframes))
	for session := range g.iframes {
		sessions = append(sessions, session)
	}
	g.mu.Unlock()
	b := g.host.Browser()
	for _, session := range append([]string{""}, sessions...) {
		b.CDPSession(session, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": entry}, 5*time.Second)
	}
	g.evalAll(fmt.Sprintf("globalThis.__pwClock.controller.runFor(%v)", ms))
}

// settle is capture.mjs settle: run the clock, then let React and the compositor catch up.
func (g *goldenRun) settle(ms float64) {
	// As capture.mjs runClock: 50 ms of fake clock, then a real frame, until ms have passed.
	for done := 0.0; done < ms; {
		step := min(50, ms-done)
		g.runFor(step)
		done += step
		time.Sleep(30 * time.Millisecond)
	}
	for i := 0; i < 4; i++ {
		time.Sleep(40 * time.Millisecond)
		g.runFor(100)
	}
	time.Sleep(60 * time.Millisecond)
	// As capture.mjs: wait in real time until the chat's scroll position stops moving (three
	// equal samples 50 ms apart, at most 3 s).
	last, same := "", 0
	for i := 0; i < 60 && same < 3; i++ {
		v, _ := g.eval(0, scrollState)
		now := string(v)
		if now == last {
			same++
		} else {
			same = 0
		}
		last = now
		if same < 3 {
			time.Sleep(50 * time.Millisecond)
		}
	}
}

const scrollState = `(() => {
  const s = document.querySelector(".scroller");
  return s ? [s.scrollTop, s.scrollHeight, s.clientHeight].join(",") : "";
})()`

// locateJS finds a step's element as Playwright's locator does (CSS, then hasText as a
// case-insensitive substring of the normalised text, then nth), inside an iframe if asked, and
// returns it or its box in the main frame's CSS pixels.
const locateJS = `((selector, hasText, nth, frameSelector, box) => {
  let doc = document, dx = 0, dy = 0;
  if (frameSelector) {
    const frame = document.querySelector(frameSelector);
    if (!frame || !frame.contentDocument) return null;
    const r = frame.getBoundingClientRect(), cs = getComputedStyle(frame);
    dx = r.left + frame.clientLeft + parseFloat(cs.paddingLeft);
    dy = r.top + frame.clientTop + parseFloat(cs.paddingTop);
    doc = frame.contentDocument;
  }
  const norm = (s) => s.replace(/\s+/g, " ").trim().toLowerCase();
  let found;
  if (selector.startsWith("text=")) {
    // Playwright's text engine: the smallest elements whose text contains the string.
    const want = norm(selector.slice(5).replace(/^"(.*)"$/, "$1"));
    // It pierces shadow roots, as Playwright's engines do.
    const every = [];
    const walk = (root) => {
      for (const e of root.querySelectorAll("*")) {
        every.push(e);
        if (e.shadowRoot) walk(e.shadowRoot);
      }
    };
    walk(doc.body);
    const text = (e) => norm(e.shadowRoot ? e.shadowRoot.textContent ?? "" : e.textContent ?? "");
    const all = every.filter((e) => text(e).includes(want));
    found = all.filter((e) => !all.some((c) => c !== e && (e.contains(c) || e.shadowRoot?.contains(c))));
  } else {
    found = [...doc.querySelectorAll(selector)];
  }
  if (hasText !== null) found = found.filter((e) => norm(e.textContent ?? "").includes(norm(hasText)));
  const el = found[nth] ?? null;
  if (!box || !el) return el;
  const r = el.getBoundingClientRect();
  return { x: r.x + dx, y: r.y + dy, width: r.width, height: r.height };
})`

func (g *goldenRun) locateArgs(selector string, s goldenStep, box bool) string {
	hasText, frame := "null", "null"
	if s.HasText != nil {
		b, _ := json.Marshal(*s.HasText)
		hasText = string(b)
	}
	if s.Frame != nil {
		b, _ := json.Marshal(*s.Frame)
		frame = string(b)
	}
	sel, _ := json.Marshal(selector)
	nth := 0
	if s.Nth != nil {
		nth = *s.Nth
	}
	return fmt.Sprintf("%s(%s, %s, %d, %s, %v)", locateJS, sel, hasText, nth, frame, box)
}

func (g *goldenRun) center(selector string, s goldenStep) (float64, float64, error) {
	b := g.host.Browser()
	result, err := b.CDP("Runtime.evaluate", map[string]any{"expression": g.locateArgs(selector, s, false)}, 10*time.Second)
	if err != nil {
		return 0, 0, err
	}
	var r struct {
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	json.Unmarshal(result, &r)
	if r.Result.ObjectID == "" {
		return 0, 0, fmt.Errorf("%s not found", selector)
	}
	// Playwright's scrollIntoViewIfNeeded.
	if _, err := b.CDP("DOM.scrollIntoViewIfNeeded", map[string]any{"objectId": r.Result.ObjectID}, 10*time.Second); err != nil {
		g.log.Printf("scrollIntoViewIfNeeded: %v", err)
	}
	g.settle(0)
	value, err := g.eval(0, g.locateArgs(selector, s, true))
	if err != nil {
		return 0, 0, err
	}
	var box struct{ X, Y, Width, Height float64 }
	if json.Unmarshal(value, &box) != nil || box.Width == 0 && box.Height == 0 {
		return 0, 0, fmt.Errorf("%s is not on screen", selector)
	}
	return roundHalf(box.X + box.Width/2), roundHalf(box.Y + box.Height/2), nil
}

// roundHalf is JavaScript's Math.round.
func roundHalf(v float64) float64 {
	f := float64(int64(v))
	if v-f >= 0.5 {
		return f + 1
	}
	if v < 0 && f-v > 0.5 {
		return f - 1
	}
	return f
}

func (g *goldenRun) mouse(kind term.MouseKind, button term.MouseButton, x, y float64) {
	g.host.Dispatch(term.MouseEvent{Kind: kind, Button: button, X: int(x * g.scale), Y: int(y * g.scale)})
}

func (g *goldenRun) step(s goldenStep) error {
	switch {
	case s.Run != nil:
		g.settle(*s.Run)
	case s.Wait != nil:
		time.Sleep(time.Duration(*s.Wait * float64(time.Millisecond)))
	case s.WaitFor != nil:
		deadline := time.Now().Add(20 * time.Second)
		for {
			v, _ := g.eval(0, fmt.Sprintf("!!%s", g.locateArgs(*s.WaitFor, s, false)))
			if string(v) == "true" {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s never appeared", *s.WaitFor)
			}
			time.Sleep(50 * time.Millisecond)
		}
		g.settle(0)
	case s.Type != nil:
		for _, r := range *s.Type {
			g.typeRune(r)
		}
		g.settle(0)
	case s.Press != nil:
		name, ok := pressKeys[*s.Press]
		if !ok {
			return fmt.Errorf("no key for %q", *s.Press)
		}
		g.host.Dispatch(term.KeyEvent{Key: name, Kind: term.KeyPress})
		g.host.Dispatch(term.KeyEvent{Key: name, Kind: term.KeyRelease})
		g.settle(0)
	case s.Click != nil || s.Hover != nil:
		selector := s.Click
		if selector == nil {
			selector = s.Hover
		}
		x, y, err := g.center(*selector, s)
		if err != nil {
			return err
		}
		if s.At != nil && (int(x) != s.At.X || int(y) != s.At.Y) {
			g.log.Printf("%s: centre %v,%v, Playwright's was %d,%d", *selector, x, y, s.At.X, s.At.Y)
		}
		g.mouse(term.MouseMove, term.ButtonNone, x, y)
		if s.Click != nil {
			g.mouse(term.MouseDown, term.ButtonLeft, x, y)
			g.mouse(term.MouseUp, term.ButtonLeft, x, y)
		}
		g.settle(0)
	case s.ScrollIntoView != nil:
		if _, err := g.eval(0, fmt.Sprintf("(%s)?.scrollIntoView({ block: \"start\" })", g.locateArgs(*s.ScrollIntoView, s, false))); err != nil {
			return err
		}
		g.settle(0)
	case s.Scroll != nil:
		sel, _ := json.Marshal(*s.Scroll)
		top := string(s.Top)
		if top == `"bottom"` {
			top = "el.scrollHeight"
		}
		if _, err := g.eval(0, fmt.Sprintf(`(() => { const el = document.querySelector(%s); el.scrollTop = %s; el.dispatchEvent(new Event("scroll")); })()`, sel, top)); err != nil {
			return err
		}
		g.settle(0)
	case len(s.Paste) > 0:
		var image struct {
			MimeType string `json:"mimeType"`
			Data     string `json:"data"`
		}
		json.Unmarshal(s.Paste, &image)
		if _, err := base64.StdEncoding.DecodeString(image.Data); err != nil {
			return err
		}
		if _, err := g.eval(0, fmt.Sprintf(`((image) => {
  const el = document.querySelector("textarea");
  const bytes = Uint8Array.from(atob(image.data), (c) => c.charCodeAt(0));
  const data = new DataTransfer();
  data.items.add(new File([bytes], "pasted", { type: image.mimeType }));
  el.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true }));
})(%s)`, s.Paste)); err != nil {
			return err
		}
		time.Sleep(200 * time.Millisecond)
		g.settle(0)
	default:
		return errors.New("unknown step")
	}
	return nil
}

// pressKeys are Playwright key names to the terminal's.
var pressKeys = map[string]string{"Enter": "enter", "ArrowRight": "right", "ArrowLeft": "left",
	"ArrowUp": "up", "ArrowDown": "down", "Escape": "escape", "Tab": "tab", "Backspace": "backspace"}

const usShifted = `~!@#$%^&*()_+{}|:"<>?`
const usBase = "`1234567890-=[]\\;',./"

// typeRune types a character as Rex sends it with kitty flags 27: the unshifted key, its text,
// and shift if the character needs it.
func (g *goldenRun) typeRune(r rune) {
	key, shift := string(r), false
	switch {
	case unicode.IsUpper(r) && r < 128:
		key, shift = string(unicode.ToLower(r)), true
	case strings.ContainsRune(usShifted, r):
		key, shift = string(usBase[strings.IndexRune(usShifted, r)]), true
	}
	mods := term.Mods{Shift: shift}
	g.host.Dispatch(term.KeyEvent{Key: key, Code: r, Kind: term.KeyPress, Text: string(r), Mods: mods})
	g.host.Dispatch(term.KeyEvent{Key: key, Code: r, Kind: term.KeyRelease, Mods: mods})
}

// capture asks for a fresh frame and waits for the page to go quiet, then takes the latest
// frame Go received.
func (g *goldenRun) capture() ([]byte, int, int, error) {
	b := g.host.Browser()
	before := b.FrameCount()
	b.Invalidate()
	deadline := time.Now().Add(3 * time.Second)
	for b.FrameCount() == before && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	for time.Since(b.LastFrame()) < 150*time.Millisecond && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	pix, w, h := b.Snapshot()
	if pix == nil {
		return nil, 0, 0, errors.New("no frame")
	}
	return pix, w, h, nil
}
