//go:build darwin && skia

// Package video decodes AVFoundation frames without creating a window.
// All calls except the Wake notification run on the page loop.
package video

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AVFoundation -framework CoreMedia -framework CoreVideo -framework Foundation
#include <stdlib.h>
#include "player.h"
*/
import "C"
import (
	"math"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code/icons"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/htmlblock"
)

type Manager struct {
	CWD string
	// Set WebM to htmlblock.Manager.WebM when CEF is available.
	WebM    func(key, url, title string) *ui.Node
	Wake    func()
	players map[string]*player
	count   map[string]int
	timer   *time.Timer
}
type player struct {
	state.VideoView
	ptr                                   unsafe.Pointer
	pix                                   []byte
	w, h                                  int
	current, duration                     float64
	playing, muted, painted, used, poster bool
	opened                                time.Time
	wake                                  func()
}

// Video implements markdown.Renderer.Video. Rebuild before each Scene.Frame
// and call Sweep afterwards so disappeared and clipped players stop.
func (m *Manager) Video(src, title string) *ui.Node {
	if m.players == nil {
		m.players = map[string]*player{}
		m.count = map[string]int{}
	}
	m.count[src]++
	key := src + "#" + strconv.Itoa(m.count[src])
	p := m.players[key]
	if p == nil {
		p = &player{VideoView: state.Video(src, title, m.CWD), wake: m.Wake}
		m.players[key] = p
	}
	p.used = true
	if m.WebM != nil && p.Problem == "" && strings.HasSuffix(strings.ToLower(state.VideoName(src)), ".webm") {
		if n := m.WebM(key, p.URL, title); n != nil {
			return n
		}
		p.Error("PipelineStatus")
	}
	if p.Problem != "" {
		line := func(class string, children ...*ui.Node) *ui.Node {
			n := ui.El("span", class, children...)
			// Direct children of the column are blockified flex items.
			n.Inline = map[string]string{"display": "block"}
			return n
		}
		icon := icons.New("circle-exclamation-point", 16, "lucide-alert-circle lucide-circle-alert video-problem-icon")
		icon.Inline = map[string]string{"height": "16px", "width": "16px", "flex-shrink": "0"}
		return ui.El("span", "card video-problem", icon,
			ui.El("span", "",
				line("video-problem-title", ui.Text("Cannot play "), ui.Text(state.VideoName(p.Source))),
				line("", ui.Text(p.Problem)),
				line("mono dim", ui.Text(p.Source)),
			),
		)
	}
	n := ui.El("video", "video")
	n.Key = key
	n.Handler = p.handle
	n.Content = p
	n.Replaced = true
	n.Attr = map[string]string{"tabindex": "0", "title": title}
	n.Inline = map[string]string{"width": "100%", "height": "auto"}
	n.Aspect = 16. / 9
	if p.w > 0 {
		n.Aspect = float64(p.w) / float64(p.h)
	}
	return n
}

func (m *Manager) Sweep() {
	clear(m.count)
	active := false
	for k, p := range m.players {
		if !p.used || p.Problem != "" {
			p.close()
			if !p.used {
				delete(m.players, k)
			}
		} else if !p.painted {
			p.Visible(false)
			p.play(false)
		} else {
			active = active || p.playing || !p.poster
		}
		p.painted = false
		p.used = false
	}
	if active {
		if m.timer == nil {
			m.timer = time.AfterFunc(time.Second/30, m.Wake)
		} else {
			m.timer.Reset(time.Second / 30)
		}
	}
}

func (m *Manager) Close() {
	if m.timer != nil {
		m.timer.Stop()
	}
	for k, p := range m.players {
		p.close()
		delete(m.players, k)
	}
}

func (p *player) close() {
	if p.ptr != nil {
		C.movie_free(p.ptr)
		p.ptr = nil
	}
	p.pix = nil
}

func (p *player) play(on bool) {
	if p.ptr == nil || p.playing == on {
		return
	}
	if on && p.current >= p.duration && p.duration > 0 {
		p.seek(0)
	}
	p.playing = on
	C.movie_play(p.ptr, C.int(boolInt(on)))
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (p *player) seek(seconds float64) {
	if p.duration <= 0 {
		return
	}
	p.current = max(0, min(seconds, p.duration))
	p.poster = false
	C.movie_seek(p.ptr, C.double(p.current))
}

func (p *player) update() {
	if p.ptr == nil {
		u := C.CString(p.URL)
		p.ptr = C.movie_open(u)
		C.free(unsafe.Pointer(u))
		p.opened = time.Now()
		if p.ptr == nil {
			p.Error("")
			p.wake()
			return
		}
	}
	info := C.movie_read(p.ptr)
	if info.status == 2 {
		p.Error("")
		p.wake()
		return
	}
	if info.status != 1 {
		return
	}
	w, h := int(info.width), int(info.height)
	if w <= 0 || h <= 0 {
		if time.Since(p.opened) > 3*time.Second {
			p.Loaded(0)
			p.wake()
		}
		return
	}
	if w > 8192 || h > 8192 || w*h > 33554432 {
		p.Error("PipelineStatus")
		p.wake()
		return
	}
	if w != p.w || h != p.h {
		p.w, p.h = w, h
		p.pix = make([]byte, w*h*4)
		p.wake()
	}
	if now := float64(info.time); now >= 0 {
		p.current = now
	}
	if d := float64(info.duration); d > 0 && !math.IsInf(d, 0) {
		p.duration = d
		if p.current >= d {
			p.play(false)
		}
	}
	if C.movie_copy(p.ptr, (*C.uchar)(&p.pix[0]), info.width, info.height) != 0 {
		p.poster = true
	}
}

func (p *player) handle(e *ui.Event) {
	if p.ptr == nil {
		return
	}
	switch v := e.Input.(type) {
	case term.MouseEvent:
		if e.Type != "click" {
			return
		}
		x, y := float64(v.X)-e.Current.X, float64(v.Y)-e.Current.Y
		z, w, h := layout.Zoom, e.Current.W, e.Current.H
		switch {
		case y > h-32*z && x > w-32*z:
			p.muted = !p.muted
			C.movie_mute(p.ptr, C.int(boolInt(p.muted)))
		case y > h-32*z && x > 32*z && w > 64*z:
			p.seek(p.duration * (x - 32*z) / (w - 64*z))
		default:
			p.play(!p.playing)
		}
	case term.KeyEvent:
		if v.Kind == term.KeyRelease {
			return
		}
		switch v.Key {
		case " ", "enter":
			p.play(!p.playing)
		case "left":
			p.seek(p.current - 5)
		case "right":
			p.seek(p.current + 5)
		default:
			return
		}
	default:
		return
	}
	e.PreventDefault = true
	e.Stopped = true
	p.wake()
}

func (p *player) Paint(c paint.Canvas, n *layout.Node) {
	if !htmlblock.Visible(n) {
		return
	}
	if !p.painted {
		p.Visible(true)
		p.update()
		p.painted = true
	}
	z := float32(layout.Zoom)
	x, y, w, h := float32(n.X)+z, float32(n.Y)+z, float32(n.W)-2*z, float32(n.H)-2*z
	if w <= 0 || h <= 0 {
		return
	}
	c.ClipRRect(gfx.Rect{x, y, w, h}, gfx.Uniform(9*z), true, false)
	if len(p.pix) > 0 {
		k := min(w/float32(p.w), h/float32(p.h))
		vw, vh := float32(p.w)*k, float32(p.h)*k
		c.BGRA(p.pix, p.w, p.h, gfx.Rect{x + (w-vw)/2, y + (h-vh)/2, vw, vh})
	}
	white := gfx.Color{1, 1, 1, 1}
	c.Concat([6]float32{z, 0, 0, z, x, y + h - 32*z})
	bar := w / z
	c.FillRRect(gfx.Rect{0, 0, bar, 32}, gfx.Radii{}, gfx.Color{0, 0, 0, .68}, true)
	if p.playing {
		c.Path("M10 9h4v14h-4z M18 9h4v14h-4z", &white, nil)
	} else {
		c.Path("M11 8L23 16L11 24Z", &white, nil)
	}
	if bar > 64 {
		c.FillRRect(gfx.Rect{32, 14, bar - 64, 4}, gfx.Uniform(2), gfx.Color{1, 1, 1, .45}, true)
		if p.duration > 0 {
			c.FillRRect(gfx.Rect{32, 14, (bar - 64) * float32(p.current/p.duration), 4}, gfx.Uniform(2), white, true)
		}
		c.Concat([6]float32{1, 0, 0, 1, bar - 32, 0})
		c.Path("M5 13H9L15 8V24L9 19H5Z", &white, nil)
		icon := "M18 12Q22 16 18 20M21 9Q28 16 21 23"
		if p.muted {
			icon = "M18 12L26 20M18 20L26 12"
		}
		c.Path(icon, nil, &gfx.Stroke{Width: 1.5, Color: white})
	}
}
