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
// paint callback, so each paint copies out just the damaged pixels, into a buffer the consumer
// isn't reading. Buffers rotate: each one remembers what changed since it was last brought up
// to date (its stale rects), and is caught up from the IOSurface when it is next used. In the
// steady state that is two or three buffers and one copy of the damage per paint.
type frameStore struct {
	mu     sync.Mutex
	emit   func(Frame)
	radius int
	scale  float64
	mask   []uint8 // corner coverage, radius×radius, top-left orientation

	width, height int
	bufs          []*frameBuf
	latest        *frameBuf
	whole         bool

	popupShown bool
	popupRect  rect // CSS pixels in the view
	popupPix   []byte
	popupW     int
	popupH     int

	count atomic.Int64
	last  atomic.Int64 // unix nanoseconds of the last paint
}

type frameBuf struct {
	pix   []byte
	stale []rect
	whole bool // stale everywhere
	busy  bool
}

// maxStale is how many stale rects a buffer keeps before it just copies everything.
const maxStale = 32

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
	for _, b := range fs.bufs {
		if !b.busy && len(b.pix) == size {
			return b
		}
	}
	b := &frameBuf{pix: make([]byte, size), whole: true}
	fs.bufs = append(fs.bufs, b)
	return b
}

func (fs *frameStore) resize(width, height int) {
	fs.width, fs.height = width, height
	kept := fs.bufs[:0]
	for _, b := range fs.bufs {
		if b.busy { // the consumer still reads it; drop it once released
			b.whole = true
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
	bounds := rect{X: 0, Y: 0, W: width, H: height}
	var dmg []rect
	for _, d := range damage {
		if d = d.Intersect(bounds); !d.Empty() {
			dmg = append(dmg, d)
		}
	}
	whole := fs.whole
	if len(dmg) == 0 && !whole {
		fs.mu.Unlock()
		return // painted nothing (PixelGUI skips these too)
	}
	b := fs.acquire()
	var copied []rect
	if whole || b.whole {
		copyRect(b.pix, width*4, src, stride, bounds)
		copied = []rect{bounds}
	} else {
		for _, r := range append(b.stale, dmg...) {
			copyRect(b.pix, width*4, src, stride, r)
		}
		copied = append(b.stale, dmg...)
	}
	fs.roundCorners(b.pix, src, stride, copied)
	if overlay, ok := fs.overlayPopup(b.pix); ok {
		dmg = append(dmg, overlay)
	}
	if whole {
		dmg = nil
	}
	for _, other := range fs.bufs {
		if other == b {
			continue
		}
		if dmg == nil || len(other.stale)+len(dmg) > maxStale {
			other.whole, other.stale = true, nil
		} else if !other.whole {
			other.stale = append(other.stale, dmg...)
		}
	}
	b.stale, b.whole, b.busy = nil, false, true
	fs.latest = b
	fs.whole = false
	frame := Frame{Pix: b.pix, Width: width, Height: height, Damage: dmg, Release: fs.releaser(b)}
	fs.mu.Unlock()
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

// Popups (<select> pickers and the like when they aren't drawn in the page) arrive as their own
// paints; they are drawn over the view at their place.

func (fs *frameStore) showPopup(show bool) {
	fs.mu.Lock()
	fs.popupShown = show
	if !show {
		fs.popupPix = nil
		fs.whole = true
	}
	fs.mu.Unlock()
}

func (fs *frameStore) placePopup(r rect) {
	fs.mu.Lock()
	fs.popupRect = r
	fs.mu.Unlock()
}

func (fs *frameStore) paintPopup(src []byte, width, height, stride int) {
	fs.mu.Lock()
	fs.popupW, fs.popupH = width, height
	fs.popupPix = make([]byte, width*height*4)
	copyRect(fs.popupPix, width*4, src, stride, rect{W: width, H: height})
	if fs.latest == nil || !fs.popupShown {
		fs.mu.Unlock()
		return
	}
	// Present the view again with the popup on it, starting from the latest frame.
	b := fs.acquire()
	if b != fs.latest {
		copy(b.pix, fs.latest.pix)
	}
	overlay, _ := fs.overlayPopup(b.pix)
	for _, other := range fs.bufs {
		if other != b && !other.whole {
			other.stale = append(other.stale, overlay)
		}
	}
	b.stale, b.whole, b.busy = nil, false, true
	fs.latest = b
	frame := Frame{Pix: b.pix, Width: fs.width, Height: fs.height, Damage: []rect{overlay}, Release: fs.releaser(b)}
	fs.mu.Unlock()
	fs.emit(frame)
}

// overlayPopup draws the popup over dst and returns the rect it covered, in device pixels.
func (fs *frameStore) overlayPopup(dst []byte) (rect, bool) {
	if !fs.popupShown || fs.popupPix == nil {
		return rect{}, false
	}
	x := int(math.Round(float64(fs.popupRect.X) * fs.scale))
	y := int(math.Round(float64(fs.popupRect.Y) * fs.scale))
	r := rect{X: x, Y: y, W: fs.popupW, H: fs.popupH}.Intersect(rect{W: fs.width, H: fs.height})
	if r.Empty() {
		return rect{}, false
	}
	for row := 0; row < r.H; row++ {
		s := (r.Y-y+row)*fs.popupW*4 + (r.X-x)*4
		d := (r.Y+row)*fs.width*4 + r.X*4
		copy(dst[d:d+r.W*4], fs.popupPix[s:s+r.W*4])
	}
	return r, true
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
