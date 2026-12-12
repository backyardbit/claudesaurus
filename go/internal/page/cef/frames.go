package cef

import (
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
)

type rect = term.Rect

// frameStore turns CEF paints into full frames for a consumer that reads them later (the
// terminal surface's writer goroutine).
//
// CEF's IOSurface (or OnPaint buffer) holds the whole current frame but is only valid during the
// paint callback, so each paint copies the whole frame into a buffer the consumer isn't reading
// (two or three rotate). The copy is whole on purpose: CEF's dirty rects miss pixels that change
// next to them, and a buffer caught up by damage alone drifts from what CEF painted.
type frameStore struct {
	mu   sync.Mutex
	emit func(Frame)
	// tap, if set, sees every paint's whole source (the IOSurface, still locked) next to the
	// frame made from it, before the frame is emitted. For verification only.
	tap    func(src []byte, width, height, stride int, f Frame)
	radius int
	scale  float64
	mask   []uint8 // corner coverage, radius×radius, top-left orientation

	width, height int
	bufs          []*frameBuf
	latest        *frameBuf
	whole         bool

	overlays   []overlay
	popupShown bool
	popupRect  rect // CSS pixels in the view

	count atomic.Int64
	last  atomic.Int64 // unix nanoseconds of the last paint
}

type frameBuf struct {
	pix  []byte
	busy bool
}

func newFrameStore(radius int, emit func(Frame)) *frameStore {
	fs := &frameStore{emit: emit, radius: radius, whole: true, scale: 1}
	fs.mask = cornerMask(radius)
	return fs
}

func (fs *frameStore) setScale(scale float64) {
	fs.mu.Lock()
	fs.scale = scale
	fs.mu.Unlock()
}

func (fs *frameStore) wholeNext() {
	fs.mu.Lock()
	fs.whole = true
	fs.mu.Unlock()
}

func (fs *frameStore) lastAt() time.Time {
	n := fs.last.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// acquire returns a free buffer of the current size, making one if all are in use.
func (fs *frameStore) acquire() *frameBuf {
	size := fs.width * fs.height * 4
	kept := fs.bufs[:0]
	for _, b := range fs.bufs {
		if b.busy || len(b.pix) == size { // free buffers of an old size go
			kept = append(kept, b)
		}
	}
	fs.bufs = kept
	for _, b := range fs.bufs {
		if !b.busy && len(b.pix) == size {
			return b
		}
	}
	b := &frameBuf{pix: make([]byte, size)}
	fs.bufs = append(fs.bufs, b)
	return b
}

func (fs *frameStore) resize(width, height int) {
	fs.width, fs.height = width, height
	kept := fs.bufs[:0]
	for _, b := range fs.bufs {
		if b.busy { // the consumer still reads it; acquire skips it, being the wrong size
			kept = append(kept, b)
		}
	}
	fs.bufs = kept
	fs.latest = nil
	fs.whole = true
}

func (fs *frameStore) paint(src []byte, width, height, stride int, damage []rect) {
	fs.count.Add(1)
	fs.last.Store(time.Now().UnixNano())
	fs.mu.Lock()
	if width != fs.width || height != fs.height {
		fs.resize(width, height)
	}
	if len(damage) == 0 && !fs.whole {
		fs.mu.Unlock()
		return // painted nothing (PixelGUI skips these too)
	}
	b := fs.acquire()
	bounds := rect{W: width, H: height}
	copyRect(b.pix, width*4, src, stride, bounds)
	fs.roundCorners(b.pix, src, stride, []rect{bounds})
	fs.drawOverlays(b.pix)
	b.busy = true
	fs.latest = b
	fs.whole = false
	// No damage: CEF's dirty rects are close but not exact (pixels next to them change too), so
	// the surface compares the whole frame with what the terminal shows and sends the difference.
	frame := Frame{Pix: b.pix, Width: width, Height: height, Release: fs.releaser(b)}
	fs.mu.Unlock()
	if fs.tap != nil {
		fs.tap(src, width, height, stride, frame)
	}
	fs.emit(frame)
}

func (fs *frameStore) releaser(b *frameBuf) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			fs.mu.Lock()
			b.busy = false
			fs.mu.Unlock()
		})
	}
}

func copyRect(dst []byte, dstStride int, src []byte, srcStride int, r rect) {
	n := r.W * 4
	for y := r.Y; y < r.Y+r.H; y++ {
		d := y*dstStride + r.X*4
		s := y*srcStride + r.X*4
		copy(dst[d:d+n], src[s:s+n])
	}
}

// snapshot copies the latest frame.
func (fs *frameStore) snapshot() ([]byte, int, int) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.latest == nil {
		return nil, 0, 0
	}
	return append([]byte(nil), fs.latest.pix...), fs.width, fs.height
}

// Overlays are drawn over the view: CEF's popup widgets (<select> pickers and the like when
// they aren't drawn in the page) and the host's context menu. Each is a premultiplied BGRA image
// at a place in device pixels, blended over the page.

type overlay struct {
	name          string
	pix           []byte
	x, y          int
	width, height int
}

// setOverlay shows (or replaces) an overlay and presents the view again with it.
func (fs *frameStore) setOverlay(o overlay) {
	fs.mu.Lock()
	replaced := false
	for i, old := range fs.overlays {
		if old.name == o.name {
			fs.overlays[i] = o
			replaced = true
		}
	}
	if !replaced {
		fs.overlays = append(fs.overlays, o)
	}
	if fs.latest == nil {
		fs.mu.Unlock()
		return
	}
	// Present again, starting from the latest frame (the IOSurface isn't available here).
	b := fs.acquire()
	if b != fs.latest {
		copy(b.pix, fs.latest.pix)
	}
	dmg := fs.drawOverlays(b.pix)
	b.busy = true
	fs.latest = b
	frame := Frame{Pix: b.pix, Width: fs.width, Height: fs.height, Damage: dmg, Release: fs.releaser(b)}
	fs.mu.Unlock()
	fs.emit(frame)
}

// removeOverlay takes an overlay away; the next paint must be whole (the caller invalidates).
func (fs *frameStore) removeOverlay(name string) {
	fs.mu.Lock()
	kept := fs.overlays[:0]
	for _, o := range fs.overlays {
		if o.name != name {
			kept = append(kept, o)
		}
	}
	fs.overlays = kept
	fs.whole = true
	fs.mu.Unlock()
}

func (fs *frameStore) showPopup(show bool) {
	fs.mu.Lock()
	fs.popupShown = show
	fs.mu.Unlock()
	if !show {
		fs.removeOverlay("popup")
	}
}

func (fs *frameStore) placePopup(r rect) {
	fs.mu.Lock()
	fs.popupRect = r
	fs.mu.Unlock()
}

func (fs *frameStore) paintPopup(src []byte, width, height, stride int) {
	fs.mu.Lock()
	shown, r, scale := fs.popupShown, fs.popupRect, fs.scale
	fs.mu.Unlock()
	if !shown {
		return
	}
	pix := make([]byte, width*height*4)
	copyRect(pix, width*4, src, stride, rect{W: width, H: height})
	fs.setOverlay(overlay{name: "popup", pix: pix, width: width, height: height,
		x: int(math.Round(float64(r.X) * scale)), y: int(math.Round(float64(r.Y) * scale))})
}

// drawOverlays blends the overlays over dst and returns the rects they cover.
func (fs *frameStore) drawOverlays(dst []byte) []rect {
	var out []rect
	bounds := rect{W: fs.width, H: fs.height}
	for _, o := range fs.overlays {
		r := rect{X: o.x, Y: o.y, W: o.width, H: o.height}.Intersect(bounds)
		if r.Empty() {
			continue
		}
		for row := 0; row < r.H; row++ {
			s := (r.Y-o.y+row)*o.width*4 + (r.X-o.x)*4
			d := (r.Y+row)*fs.width*4 + r.X*4
			blendRow(dst[d:d+r.W*4], o.pix[s:s+r.W*4])
		}
		out = append(out, r)
	}
	return out
}

// blendRow draws premultiplied src over dst.
func blendRow(dst, src []byte) {
	for i := 0; i < len(src); i += 4 {
		a := uint32(src[i+3])
		switch a {
		case 255:
			copy(dst[i:i+4], src[i:i+4])
		case 0:
		default:
			inv := 255 - a
			for k := 0; k < 4; k++ {
				dst[i+k] = uint8(uint32(src[i+k]) + (uint32(dst[i+k])*inv+127)/255)
			}
		}
	}
}

// Rounded corners: Rex shows PixelGUI's page box with rounded corners over a transparent clear
// colour. The frame's corners are faded to transparent with an anti-aliased quarter circle.

func cornerMask(radius int) []uint8 {
	if radius <= 0 {
		return nil
	}
	const sub = 4
	r := float64(radius)
	mask := make([]uint8, radius*radius)
	for y := 0; y < radius; y++ {
		for x := 0; x < radius; x++ {
			inside := 0
			for sy := 0; sy < sub; sy++ {
				for sx := 0; sx < sub; sx++ {
					px := float64(x) + (float64(sx)+0.5)/sub
					py := float64(y) + (float64(sy)+0.5)/sub
					dx, dy := r-px, r-py
					if dx*dx+dy*dy <= r*r {
						inside++
					}
				}
			}
			mask[y*radius+x] = uint8(inside * 255 / (sub * sub))
		}
	}
	return mask
}

func (fs *frameStore) roundCorners(dst, src []byte, srcStride int, copied []rect) {
	r := fs.radius
	if r <= 0 || fs.width < 2*r || fs.height < 2*r {
		return
	}
	corners := [4]rect{
		{X: 0, Y: 0, W: r, H: r},
		{X: fs.width - r, Y: 0, W: r, H: r},
		{X: 0, Y: fs.height - r, W: r, H: r},
		{X: fs.width - r, Y: fs.height - r, W: r, H: r},
	}
	stride := fs.width * 4
	for i, c := range corners {
		touched := false
		for _, d := range copied {
			if !d.Intersect(c).Empty() {
				touched = true
				break
			}
		}
		if !touched {
			continue
		}
		copyRect(dst, stride, src, srcStride, c)
		for y := 0; y < r; y++ {
			my := y
			if i >= 2 {
				my = r - 1 - y
			}
			for x := 0; x < r; x++ {
				mx := x
				if i%2 == 1 {
					mx = r - 1 - x
				}
				a := uint32(fs.mask[my*r+mx])
				if a == 255 {
					continue
				}
				p := (c.Y+y)*stride + (c.X+x)*4
				for k := 0; k < 4; k++ {
					dst[p+k] = uint8((uint32(dst[p+k])*a + 127) / 255)
				}
			}
		}
	}
}

// RoundCorners fades a whole BGRA premultiplied frame's corners to transparent, as frames are
// shown in Rex (for checking frames against CEF's own).
func RoundCorners(pix []byte, width, height, radius int) {
	fs := &frameStore{radius: radius, width: width, height: height, mask: cornerMask(radius)}
	src := append([]byte(nil), pix...)
	fs.roundCorners(pix, src, width*4, []rect{{W: width, H: height}})
}
