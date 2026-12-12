//go:build darwin && skia

package ui

import (
	"bytes"
	"errors"
	"image"
	"math"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

// Scene owns one page. Zoom includes the display scale. All sizes passed to
// Frame are pane pixels. The returned straight-alpha BGRA buffers are immutable.
type Scene struct {
	Root               *Node
	ScrollbarGutter    float64
	Env                style.Env
	Input              Input
	Backend            paint.Backend
	Zoom, CornerRadius float64
	clock              style.Clock
	canvas             paint.Canvas
	previous           term.Frame
	tiles              paint.TileCache
	radius             float64
}

func (s *Scene) Close() { frameMu.Lock(); defer frameMu.Unlock(); s.close() }

func (s *Scene) close() {
	if s.canvas != nil {
		s.canvas.Close()
		s.canvas = nil
	}
	s.previous = term.Frame{}
	s.tiles = paint.TileCache{}
}

func (s *Scene) Update(n *Node) {
	s.Root = Reconcile(s.Root, n)
	// One-shot focus requests must target the retained node after reconciliation.
	if s.Root != nil {
		s.Root.Walk(func(k *Node) {
			if _, ok := k.Attr["autofocus"]; ok && focusable(k) {
				delete(k.Attr, "autofocus")
				s.Input.Focus(k, true)
			}
		})
	}
	if s.Input.Focused != nil {
		found := false
		s.Root.Walk(func(k *Node) {
			if k == s.Input.Focused {
				found = true
			}
		})
		if !found {
			s.Input.Focus(nil, false)
		}
	}
}

// LayoutUnits use the active page scale. Scope it to a frame, including input
// measurements, so two pages can have different zoom levels.
var frameMu sync.Mutex

func (s *Scene) enter() func() {
	frameMu.Lock()
	prev := layout.Zoom
	layout.Zoom = s.Zoom
	if layout.Zoom <= 0 {
		layout.Zoom = 1
	}
	return func() { layout.Zoom = prev; frameMu.Unlock() }
}

func (s *Scene) Handle(e term.Event) bool {
	defer s.enter()()
	return s.Input.Handle(s.Root, e)
}

func (s *Scene) Frame(w, h int, now time.Time) (term.Frame, []term.Rect, bool, error) {
	defer s.enter()()
	if w <= 0 || h <= 0 || s.Root == nil {
		return term.Frame{}, nil, false, errors.New("ui: empty viewport or root")
	}
	if s.canvas == nil || w != s.previous.Width || h != s.previous.Height {
		s.close()
		backend := s.Backend
		if backend == nil {
			backend = paint.Metal
		}
		c, err := backend(w, paint.TileHeight(h))
		if err != nil {
			return term.Frame{}, nil, false, err
		}
		s.canvas = c
	}
	s.Env.Width, s.Env.Height = float64(w)/layout.Zoom, float64(h)/layout.Zoom
	// Size containers establish query dimensions independently of their
	// descendants. Re-evaluate once if the viewport or flex allocation moved.
	type size struct{ w, h float64 }
	previous := map[*Node]size{}
	s.Root.Walk(func(n *Node) {
		if n.Computed["container-type"] != "" || n.Computed["container"] != "" {
			previous[n] = size{n.W, n.H}
		}
	})
	active := s.clock.Apply(s.Env, s.Root, now)
	layout.MeasureWithGutter(s.Root, s.Env.Width, s.Env.Height, s.ScrollbarGutter)
	resize := false
	s.Root.Walk(func(n *Node) {
		if n.Computed["container-type"] != "" || n.Computed["container"] != "" {
			resize = resize || previous[n] != (size{n.W, n.H})
		}
	})
	if resize {
		active = s.clock.Apply(s.Env, s.Root, now)
		layout.MeasureWithGutter(s.Root, s.Env.Width, s.Env.Height, s.ScrollbarGutter)
	}
	layout.ResolveScroll(s.Root)
	s.Input.Selection(s.Root)
	if s.CornerRadius != s.radius {
		s.tiles = paint.TileCache{}
		s.radius = s.CornerRadius
	}
	var img *image.NRGBA
	copied := 0
	s.tiles.Raster(s.canvas, s.Root, h, false, func(y, end, origin int) {
		if img == nil {
			img = image.NewNRGBA(image.Rect(0, 0, w, h))
		}
		if copied < y {
			copy(img.Pix[copied*img.Stride:y*img.Stride], s.previous.Pix[copied*img.Stride:y*img.Stride])
		}
		dst := img.Pix[y*img.Stride : end*img.Stride]
		if reader, ok := s.canvas.(interface{ ReadBGRA([]byte, int) }); ok {
			reader.ReadBGRA(dst, y-origin)
		} else {
			tile := s.canvas.Image()
			src := tile.Pix[(y-origin)*tile.Stride:][:len(dst)]
			for j := 0; j < len(dst); j += 4 {
				dst[j], dst[j+1], dst[j+2], dst[j+3] = src[j+2], src[j+1], src[j], src[j+3]
			}
		}
		copied = end
	})
	if img == nil {
		return s.previous, nil, active, nil
	}
	if copied < h {
		copy(img.Pix[copied*img.Stride:], s.previous.Pix[copied*img.Stride:])
	}
	if r := min(s.CornerRadius, float64(min(w, h))/2); r > 0 {
		for y := 0; float64(y) < r; y++ {
			for x := 0; float64(x) < r; x++ {
				a := min(1, max(0, r+.5-math.Hypot(r-float64(x)-.5, r-float64(y)-.5)))
				for _, xx := range []int{x, w - 1 - x} {
					for _, yy := range []int{y, h - 1 - y} {
						img.Pix[yy*img.Stride+xx*4+3] = byte(math.Round(255 * a))
					}
				}
			}
		}
	}
	f := term.Frame{Width: w, Height: h, Stride: img.Stride, Pix: img.Pix}
	damage := changed(s.previous, f)
	s.previous = f
	return f, damage, active, nil
}

// Coalesce changed scanlines into bands. Surface trims the individual rows
// and detects scroll moves against the last frame actually shown by Rex.
func changed(old, f term.Frame) []term.Rect {
	if old.Width != f.Width || old.Height != f.Height {
		return []term.Rect{{W: f.Width, H: f.Height}}
	}
	var out []term.Rect
	for y := range f.Height {
		row := y * f.Stride
		a, b := old.Pix[row:row+f.Stride], f.Pix[row:row+f.Stride]
		if bytes.Equal(a, b) {
			continue
		}
		left, right := 0, f.Width
		for bytes.Equal(a[left*4:left*4+4], b[left*4:left*4+4]) {
			left++
		}
		for bytes.Equal(a[right*4-4:right*4], b[right*4-4:right*4]) {
			right--
		}
		r := term.Rect{X: left, Y: y, W: right - left, H: 1}
		if i := len(out) - 1; i >= 0 && out[i].Y+out[i].H == y && out[i].H < 64 {
			out[i] = out[i].Union(r)
		} else {
			out = append(out, r)
		}
	}
	return out
}
