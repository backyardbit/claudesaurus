//go:build darwin && skia && cef

package htmlblock

import (
	"encoding/base64"
	"encoding/json"
	"html"
	"math"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

// Manager lives on the page loop. Wake must be a nonblocking, thread-safe
// request to rebuild the tree and draw. Call Sweep after each Scene.Frame.
type Manager struct {
	Wake  func()
	slots map[string]*slot
}
type slot struct {
	language, source      string
	wake                  func()
	browser               *cef.Browser
	input                 *pixel.Input
	scale                 float64
	painted, used, hidden bool
	file                  string
	failed                bool
	frame                 cef.Frame
	mailbox               sync.Mutex
	pending               cef.Frame
	closed                bool
	height                int
	lastHeight, bottom    float64
	measure               chan struct{}
}

func (m *Manager) Preview(key, language, source string) *ui.Node {
	if language != "html" && language != "svg" {
		return nil
	}
	if language == "svg" {
		// Keep padding, centering and the inline image baseline in the
		// surrounding Inter line box. CEF paints only the image itself.
		if w, h := svgSize(source); w > 0 && h > 0 {
			n := m.node(key, "svg-image", source)
			n.Tag = "img"
			n.Attr = map[string]string{"alt": "SVG preview"}
			n.Inline = map[string]string{"display": "inline-block", "width": "auto"}
			n.Handler = nil
			scale := min(1, 420/h)
			n.IW, n.IH, n.Aspect = w*scale, h*scale, w/h
			return ui.El("div", "svg-preview", n)
		}
	}
	return m.node(key, language, source)
}

// WebM delegates the codec and transport controls to Chromium. The only
// active document is our own fixed media element, with no preload bridge.
func (m *Manager) WebM(key, src, title string) *ui.Node {
	n := m.node("webm:"+key, "video", src)
	s := n.Content.(*slot)
	s.mailbox.Lock()
	failed := s.failed
	s.mailbox.Unlock()
	if failed {
		return nil
	}
	n.Tag = "video"
	n.Cls = "video"
	n.Attr["title"] = title
	n.Inline = map[string]string{"width": "100%", "height": "auto"}
	n.Aspect = 16. / 9
	return n
}

func (m *Manager) node(key, language, source string) *ui.Node {
	if m.slots == nil {
		m.slots = map[string]*slot{}
	}
	s := m.slots[key]
	if s == nil || s.language != language || s.source != source {
		if s != nil {
			s.close()
		}
		s = &slot{language: language, source: source, wake: m.Wake, height: 48, measure: make(chan struct{}, 1)}
		m.slots[key] = s
	}
	s.used = true
	n := ui.El("iframe", "html-frame")
	if language == "svg" {
		n.Cls += " svg-preview"
		n.Inline = map[string]string{"padding": "0"}
	}
	n.Key = key
	n.Attr = map[string]string{"tabindex": "0", "title": "HTML preview"}
	n.Handler = s.handle
	if language == "html" || language == "svg" {
		n.BeforeScroll = s.keepBottom
	}
	n.Replaced = true
	n.Content = s
	s.mailbox.Lock()
	n.IH = float64(s.height)
	s.mailbox.Unlock()
	return n
}

func (m *Manager) Sweep() {
	for k, s := range m.slots {
		if !s.used || (!s.painted && s.language == "video") {
			s.close()
			delete(m.slots, k)
		} else if !s.painted && s.browser != nil && !s.hidden {
			s.hidden = true
			s.browser.SetHidden(true)
		}
		s.used = false
		s.painted = false
	}
}

func (m *Manager) Close() {
	for k, s := range m.slots {
		s.close()
		delete(m.slots, k)
	}
}

func (s *slot) close() {
	s.mailbox.Lock()
	s.closed = true
	f := s.pending
	s.pending = cef.Frame{}
	s.mailbox.Unlock()
	if f.Release != nil {
		f.Release()
	}
	if s.frame.Release != nil {
		s.frame.Release()
		s.frame = cef.Frame{}
	}
	if s.browser != nil {
		s.browser.Close()
		s.browser = nil
	}
	if s.file != "" {
		os.Remove(s.file)
		s.file = ""
	}
}

func (s *slot) receive(f cef.Frame) {
	s.mailbox.Lock()
	closed := s.closed
	if !closed {
		f, s.pending = s.pending, f
	}
	s.mailbox.Unlock()
	if f.Release != nil {
		f.Release()
	}
	if closed {
		return
	}
	select {
	case s.measure <- struct{}{}:
	default:
	}
	s.wake()
}

// Read the child document's scroll extent through DevTools. This works
// across the opaque srcdoc origin without injecting any script or bridge.
// Coalesce animation frames and never block CEF's UI thread on a CDP call.
func (s *slot) observe(b *cef.Browser) {
	sessions := make(chan string, 2)
	b.OnCDPEvent("Target.attachedToTarget", func(raw json.RawMessage) {
		var event struct {
			SessionID  string
			TargetInfo struct{ Type string }
		}
		if json.Unmarshal(raw, &event) == nil && event.TargetInfo.Type == "iframe" {
			select {
			case sessions <- event.SessionID:
			default:
			}
		}
	})
	select {
	case <-b.Created():
	case <-b.Closed():
		return
	}
	b.CDPSend("Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": false, "flatten": true, "filter": []map[string]string{{"type": "iframe"}}})
	session := ""
	for {
		select {
		case session = <-sessions:
		case <-b.Closed():
			return
		case <-s.measure:
		}
		var height float64
		scale := 1.0
		if session != "" {
			data, err := b.CDPSession(session, "Page.getLayoutMetrics", nil, time.Second)
			var metrics struct{ CSSContentSize struct{ Height float64 } }
			if err == nil && json.Unmarshal(data, &metrics) == nil {
				height = metrics.CSSContentSize.Height
			}
		} else {
			data, err := b.CDP("DOMSnapshot.captureSnapshot", map[string]any{"computedStyles": []string{}, "includeDOMRects": true}, time.Second)
			var snap struct {
				Documents []struct{ ContentHeight float64 }
			}
			if err == nil && json.Unmarshal(data, &snap) == nil && len(snap.Documents) > 1 {
				// Snapshot extents are in device pixels, unlike the child
				// target's cssContentSize. A transient about:blank snapshot
				// must not double the initial viewport before attachment.
				_, _, scale = b.Size()
				height = snap.Documents[1].ContentHeight
			}
		}
		if height > 0 {
			h := int(snapshotHeight(height, scale))
			s.mailbox.Lock()
			changed := s.height != h
			s.height = h
			s.mailbox.Unlock()
			if changed {
				s.wake()
			}
			if h == 640 {
				return
			}
		}
		select {
		case <-b.Closed():
			return
		case <-time.After(125 * time.Millisecond):
		}
	}
}

// If a preview grows after the user explicitly reached the bottom,
// preserve that position. Do not move readers who have scrolled back.
func (s *slot) keepBottom(n *ui.Node) {
	delta := n.H - s.lastHeight
	s.lastHeight = n.H
	if delta <= 0 || s.bottom <= 0 {
		return
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.S.ScrollY {
			if p.ScrollY == s.bottom && p.ScrollTargetY > p.ScrollY {
				p.ScrollY = min(p.ScrollTargetY, p.ScrollY+delta)
			}
			return
		}
	}
}

func (s *slot) Paint(c paint.Canvas, n *layout.Node) {
	if !Visible(n) {
		return
	}
	x, y, w, h := paint.SnapRect(n.X, n.Y, n.W, n.H)
	if !s.painted {
		s.bottom = 0
		for p := n.Parent; p != nil; p = p.Parent {
			if p.S.ScrollY {
				if p.ScrollY == p.MaxScrollY {
					s.bottom = p.ScrollY
				}
				break
			}
		}
		s.painted = true
		if s.hidden {
			s.hidden = false
			s.browser.SetHidden(false)
		}
		s.scale = layout.Zoom
		width, height := max(1, int(math.Round(w/s.scale))), max(1, int(math.Round(h/s.scale)))
		if s.browser == nil {
			if cef.Start() != nil {
				return
			}
			location := s.location()
			if location == "" {
				s.fail()
				return
			}
			s.browser = cef.NewBrowser(cef.BrowserConfig{URL: location, Width: width, Height: height, Scale: s.scale, Background: 0xffffffff, FrameRate: 30}, cef.Events{OnFrame: s.receive, OnBeforeBrowse: func(u string, main, gesture bool) bool { return main && u != location }})
			s.input = pixel.NewInput(s)
			if s.language == "video" {
				s.browser.OnCDPEvent("Media.playerErrorsRaised", func(json.RawMessage) { s.fail() })
				go func(b *cef.Browser) {
					select {
					case <-b.Created():
						b.CDPSend("Media.enable", nil)
					case <-b.Closed():
					}
				}(s.browser)
			} else if s.language != "svg-image" {
				go s.observe(s.browser)
			}
		} else if a, b, z := s.browser.Size(); a != width || b != height || z != s.scale {
			s.browser.Resize(width, height, s.scale)
		}
		s.mailbox.Lock()
		f := s.pending
		s.pending = cef.Frame{}
		s.mailbox.Unlock()
		if f.Release != nil {
			if s.frame.Release != nil {
				s.frame.Release()
			}
			s.frame = f
		}
	}
	// Avoid stretching the initial 48px surface while CEF resizes.
	tolerance := math.Max(2, math.Ceil(s.scale/2)+1)
	if f := s.frame; len(f.Pix) > 0 && math.Abs(float64(f.Height)-h) < tolerance && math.Abs(float64(f.Width)-w) < tolerance {
		c.BGRA(f.Pix, f.Width, f.Height, gfx.Rect{float32(x), float32(y), float32(w), float32(h)})
	}
}

func (s *slot) fail() {
	s.mailbox.Lock()
	s.failed = true
	s.mailbox.Unlock()
	s.wake()
}

func (s *slot) location() string {
	if s.language != "video" {
		return "data:text/html;charset=utf-8;base64," + base64.StdEncoding.EncodeToString([]byte(document(s.language, s.source)))
	}
	u, err := url.Parse(s.source)
	if err != nil || !(u.Scheme == "file" || u.Scheme == "https" || u.Scheme == "http") {
		return ""
	}
	doc := `<!doctype html><style>body{margin:0;background:black}video{width:100vw;height:100vh;display:block}</style><video controls playsinline preload="auto" src="` + html.EscapeString(s.source) + `"></video>`
	if u.Scheme != "file" {
		return "data:text/html;charset=utf-8;base64," + base64.StdEncoding.EncodeToString([]byte(doc))
	}
	// A data: document may not load a file: video. Keep the wrapper private
	// and escape its single attribute even when the supplied path has quotes.
	if _, err := os.Stat(u.Path); err != nil || !strings.HasSuffix(strings.ToLower(u.Path), ".webm") {
		return ""
	}
	f, err := os.CreateTemp("", "native-webm-*.html")
	if err != nil {
		return ""
	}
	s.file = f.Name()
	_, err = f.WriteString(doc)
	if f.Close() != nil || err != nil {
		return ""
	}
	return (&url.URL{Scheme: "file", Path: s.file}).String()
}

func (s *slot) handle(e *ui.Event) {
	if s.browser == nil {
		return
	}
	x, y := int(math.Round(e.Current.X)), int(math.Round(e.Current.Y))
	switch e.Type {
	case "focus":
		s.Focus()
	case "blur":
		s.input.ReleaseKeys()
		s.browser.SetFocus(false)
		s.browser.CaptureLost()
	case "click":
		return
	}
	switch v := e.Input.(type) {
	case term.MouseEvent:
		v.X -= x
		v.Y -= y
		s.input.Pointer(v)
	case term.WheelEvent:
		v.X -= x
		v.Y -= y
		s.input.Wheel(v)
		e.PreventDefault = e.Current.IH >= 640
	case term.KeyEvent:
		s.input.Key(v)
		e.PreventDefault = true
	case term.PasteEvent:
		s.input.Paste(v.Text)
		e.PreventDefault = true
	}
	e.Stopped = true
}

func (s *slot) Scale() float64 { return s.scale }

func (s *slot) Focus() { s.browser.SetFocus(true) }

func (s *slot) Mouse(m pixel.Mouse) {
	if m.Kind == term.MouseMove || !m.HasButton {
		s.browser.MouseMove(m.X, m.Y, m.Flags, false)
	} else {
		s.browser.MouseButton(m.X, m.Y, m.Flags, m.Button, m.Kind == term.MouseUp, m.ClickCount)
	}
}

func (s *slot) Wheel(w pixel.Wheel) {
	s.browser.MouseWheel(w.X, w.Y, w.Flags, int(math.Round(w.DeltaX)), int(math.Round(w.DeltaY)))
}

func (s *slot) Key(k pixel.Key) { s.browser.CDPSend("Input.dispatchKeyEvent", k) }

func (s *slot) InsertText(t string) {
	s.browser.CDPSend("Input.insertText", map[string]string{"text": t})
}

func (s *slot) WritePasteboard(t string) { cef.WritePasteboard(t) }

func (s *slot) ReadPasteboard() string { return cef.ReadPasteboard() }
