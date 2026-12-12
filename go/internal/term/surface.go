package term

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"sync"
	"time"
)

// Frame is a BGRA image from any renderer.
type Frame struct {
	Pix           []byte // BGRA, rows Stride bytes apart
	Width, Height int
	Stride        int  // 0 means Width*4
	Premultiplied bool // colour is premultiplied by alpha (Chromium's output); kitty wants straight
	// Release, if set, is called once the surface no longer needs Pix: after its pixels are
	// copied out, or when a newer frame replaces it before it was sent.
	Release func()
}

func (f *Frame) stride() int {
	if f.Stride > 0 {
		return f.Stride
	}
	return f.Width * 4
}

func (f *Frame) release() {
	if f.Release != nil {
		f.Release()
		f.Release = nil
	}
}

// Strategy is how a surface updates the terminal.
type Strategy uint8

const (
	// StrategyAuto uses frame edits when the terminal has them, and tiles otherwise.
	StrategyAuto Strategy = iota
	// StrategyFrameEdits keeps one image and rewrites only the damaged rectangles with a=f.
	StrategyFrameEdits
	// StrategyTiles cuts the frame into tiles, each its own image, and resends damaged tiles
	// whole, as PixelGUI does in Rex.
	StrategyTiles
)

func (s Strategy) String() string {
	return [...]string{"auto", "frame edits", "tiles"}[s]
}

// SurfaceOptions place and pace a surface.
type SurfaceOptions struct {
	Col, Row int // top-left cell
	Z        int // stacking order; PixelGUI draws its pages at z=1
	MaxFPS   int // presents beyond this rate coalesce; default 60
	Strategy Strategy
	TileSize int // pixels, for StrategyTiles; default 256 as PixelGUI
	Quiet    int // kitty q=: QuietErrors by default; QuietNone to count every ack
	// FullFraction: when the damage covers more than this fraction of the frame, send it whole.
	// Default 0.5.
	FullFraction float64
	// NoDiff trusts the damage as given. By default the surface keeps a copy of what it sent
	// and trims damage to the pixels that changed, skipping presents that changed nothing.
	NoDiff bool
}

// SurfaceStats count what a surface did.
type SurfaceStats struct {
	Submitted  int64         // Present calls
	Coalesced  int64         // frames replaced by a newer one before they were sent
	Presented  int64         // frames sent
	Unchanged  int64         // frames skipped because no pixel in their damage changed
	Scrolls    int64         // shifts done inside the terminal instead of resending rows
	Transmits  int64         // graphics commands carrying pixels
	PixelBytes int64         // RGBA bytes handed to the terminal (in shm, a file, or inline)
	TTYBytes   int64         // bytes written to the tty
	EncodeTime time.Duration // time spent copying pixels and writing
	Acks       int64         // OK replies (only with Quiet below QuietAll)
	Errors     int64
	LastError  string
	Strategy   Strategy
	Medium     Medium
}

// imageIDSpan is how many kitty image ids each surface owns: its image and its tiles.
const imageIDSpan = 10000

// Surface shows frames in the terminal. Present never blocks on the terminal: a goroutine sends
// the newest frame at most MaxFPS times a second, and frames that arrive meanwhile coalesce.
type Surface struct {
	t    *Terminal
	opts SurfaceOptions
	id   int // image id; tiles use id+1+index

	mu      sync.Mutex
	pending *Frame
	damage  []Rect
	whole   bool
	reset   bool
	sending bool
	wake    chan struct{}
	quit    chan struct{}
	done    chan struct{}
	stopped bool
	stats   SurfaceStats

	// writer-goroutine state
	shownW, shownH int
	shownAt        [2]int // col, row the image was placed at
	tiles          int    // number of tile images placed
	leftovers      []string
	shadow         []byte // BGRA copy of what the terminal shows, for trimming damage
	g              graphicsWriter
	stage          []byte
}

// NewSurface makes a surface. Close it, or close the terminal, to remove its images.
func (t *Terminal) NewSurface(opts SurfaceOptions) *Surface {
	if opts.MaxFPS <= 0 {
		opts.MaxFPS = 60
	}
	if opts.TileSize <= 0 {
		opts.TileSize = 256
	}
	if opts.FullFraction <= 0 {
		opts.FullFraction = 0.5
	}
	if opts.Strategy == StrategyAuto {
		if t.caps.FrameEdits {
			opts.Strategy = StrategyFrameEdits
		} else {
			opts.Strategy = StrategyTiles
		}
	}
	s := &Surface{
		t:    t,
		opts: opts,
		id:   int(t.nextImage.Add(imageIDSpan)),
		wake: make(chan struct{}, 1),
		quit: make(chan struct{}),
		done: make(chan struct{}),
	}
	s.stats.Strategy = opts.Strategy
	s.stats.Medium = t.caps.Medium
	s.g.tmux = t.opts.Tmux
	t.surfaces.Store(s.id, s)
	go s.run()
	return s
}

// Present queues a frame. damage lists the rectangles that changed since the previous frame;
// none means the whole frame. Present returns at once.
func (s *Surface) Present(f Frame, damage ...Rect) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		f.release()
		return
	}
	s.stats.Submitted++
	if s.pending != nil {
		s.stats.Coalesced++
		old := s.pending
		defer old.release()
		if old.Width != f.Width || old.Height != f.Height {
			s.whole = true
		}
	}
	bounds := Rect{0, 0, f.Width, f.Height}
	if len(damage) == 0 {
		s.whole = true
	}
	for _, d := range damage {
		if d = d.Intersect(bounds); !d.Empty() {
			s.damage = append(s.damage, d)
		}
	}
	s.pending = &f
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Flush waits until every queued frame has been written to the terminal, or the timeout passes.
// It reports whether the surface caught up.
func (s *Surface) Flush(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		s.mu.Lock()
		idle := s.pending == nil && !s.sending
		s.mu.Unlock()
		if idle {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Millisecond)
	}
}

// Stats reports what the surface has done so far.
func (s *Surface) Stats() SurfaceStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Close removes the surface's images.
func (s *Surface) Close() {
	s.stop()
	var g graphicsWriter
	g.tmux = s.t.opts.Tmux
	s.deleteImages(&g)
	s.t.Write(g.out)
	s.unlinkLeftovers()
	s.t.surfaces.Delete(s.id)
}

func (s *Surface) stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	if s.pending != nil {
		s.pending.release()
		s.pending = nil
	}
	s.mu.Unlock()
	close(s.quit)
	<-s.done
}

// invalidate makes the next frame go out whole and newly placed (after a resume, say).
func (s *Surface) invalidate() {
	s.mu.Lock()
	s.whole, s.reset = true, true
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// owns reports whether a kitty image id is this surface's (its image or one of its tiles).
func (s *Surface) owns(id int) bool { return id >= s.id && id < s.id+imageIDSpan }

func (s *Surface) ack(r GraphicsReply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.OK() {
		s.stats.Acks++
	} else {
		s.stats.Errors++
		s.stats.LastError = r.Message
	}
}

func (s *Surface) deleteImages(g *graphicsWriter) {
	if s.shownW > 0 {
		g.deleteImage(s.id)
	}
	for i := 0; i < s.tiles; i++ {
		g.deleteImage(s.id + 1 + i)
	}
}

func (s *Surface) unlinkLeftovers() {
	for _, name := range s.leftovers {
		unlinkShm(name)
	}
	s.leftovers = nil
}

func (s *Surface) run() {
	defer close(s.done)
	interval := time.Second / time.Duration(s.opts.MaxFPS)
	var last time.Time
	for {
		select {
		case <-s.wake:
		case <-s.quit:
			return
		}
		if wait := interval - time.Since(last); wait > 0 {
			select {
			case <-time.After(wait):
			case <-s.quit:
				return
			}
		}
		s.mu.Lock()
		f := s.pending
		damage := s.damage
		whole := s.whole
		if s.reset {
			s.shownW, s.shownH, s.reset = 0, 0, false
		}
		s.pending, s.damage, s.whole = nil, nil, false
		s.sending = f != nil
		s.mu.Unlock()
		if f == nil {
			continue
		}
		last = time.Now()
		s.send(f, damage, whole)
		f.release()
		s.mu.Lock()
		s.sending = false
		s.mu.Unlock()
	}
}

// send encodes one frame and writes it in a single synchronized update.
func (s *Surface) send(f *Frame, damage []Rect, whole bool) {
	start := time.Now()
	moved := s.shownAt != [2]int{s.opts.Col, s.opts.Row}
	fresh := f.Width != s.shownW || f.Height != s.shownH || moved
	full := Rect{0, 0, f.Width, f.Height}
	if fresh || whole {
		whole = true
		damage = []Rect{full}
	}
	g := &s.g
	g.out = append(g.out[:0], "\x1b[?2026h\x1b7"...)
	var scrollRegion Rect
	if !s.opts.NoDiff {
		// Trim the damage to the pixels that really changed, as PixelGUI skips unchanged tiles:
		// renderers often repaint more than changed (a whole layer for a blinking caret).
		if fresh {
			s.remember(f, full)
		} else {
			if s.opts.Strategy == StrategyFrameEdits && s.t.caps.Compose {
				scrollRegion = s.tryScroll(g, f, damage)
				if !scrollRegion.Empty() {
					// Compose moves the bounding box of all changes, including
					// gaps between damage rectangles. Diff the entire box so
					// edits also restore previously unchanged pixels it moved.
					damage = []Rect{scrollRegion}
				}
			}
			damage = s.changed(f, damage)
			whole = false
		}
		if len(damage) == 0 && scrollRegion.Empty() {
			s.mu.Lock()
			s.stats.Unchanged++
			s.mu.Unlock()
			return
		}
	}
	if !fresh {
		damage = mergeRects(damage)
		total := 0
		for _, d := range damage {
			total += d.Area()
		}
		whole = float64(total) > s.opts.FullFraction*float64(f.Width*f.Height)
	}
	var pixels, transmits int64

	switch s.opts.Strategy {
	case StrategyFrameEdits:
		switch {
		case whole && (f.Width != s.shownW || f.Height != s.shownH || moved):
			if s.shownW > 0 {
				g.deleteImage(s.id)
			}
			g.moveTo(s.opts.Col, s.opts.Row)
			n := s.transmit(f, full, func(m Medium, data []byte) {
				g.transmitAndPlace(s.id, 1, f.Width, f.Height, 0, 0, s.opts.Z, m, data, s.opts.Quiet)
			})
			pixels += n
			transmits++
			s.shownW, s.shownH = f.Width, f.Height
			s.shownAt = [2]int{s.opts.Col, s.opts.Row}
		case whole:
			n := s.transmit(f, full, func(m Medium, data []byte) {
				g.editFrame(s.id, full, m, data, s.opts.Quiet)
			})
			pixels += n
			transmits++
		default:
			for _, d := range damage {
				n := s.transmit(f, d, func(m Medium, data []byte) {
					g.editFrame(s.id, d, m, data, s.opts.Quiet)
				})
				pixels += n
				transmits++
			}
		}
	case StrategyTiles:
		size := s.t.Size()
		cw, ch := max(size.CellWidth, 1), max(size.CellHeight, 1)
		ts := s.opts.TileSize
		cols, rows := (f.Width+ts-1)/ts, (f.Height+ts-1)/ts
		if whole && s.tiles > cols*rows {
			for i := cols * rows; i < s.tiles; i++ {
				g.deleteImage(s.id + 1 + i)
			}
		}
		for ty := 0; ty < rows; ty++ {
			for tx := 0; tx < cols; tx++ {
				tile := Rect{tx * ts, ty * ts, ts, ts}.Intersect(full)
				if !whole && !overlapsAny(tile, damage) {
					continue
				}
				id := s.id + 1 + ty*cols + tx
				g.moveTo(s.opts.Col+tile.X/cw, s.opts.Row+tile.Y/ch)
				n := s.transmit(f, tile, func(m Medium, data []byte) {
					g.transmitAndPlace(id, 1, tile.W, tile.H, tile.X%cw, tile.Y%ch, s.opts.Z, m, data, s.opts.Quiet)
				})
				pixels += n
				transmits++
			}
		}
		if whole {
			s.tiles = cols * rows
		}
		s.shownW, s.shownH = f.Width, f.Height
		s.shownAt = [2]int{s.opts.Col, s.opts.Row}
	}
	g.out = append(g.out, "\x1b8\x1b[?2026l"...)
	n, err := s.t.Write(g.out)

	s.mu.Lock()
	s.stats.Presented++
	s.stats.Transmits += transmits
	s.stats.PixelBytes += pixels
	s.stats.TTYBytes += int64(n)
	s.stats.EncodeTime += time.Since(start)
	if err != nil {
		s.stats.LastError = err.Error()
	}
	s.mu.Unlock()
}

// transmit copies rectangle r of the frame out as RGBA through the terminal's medium and calls
// emit with the medium and what to put in the command (a name, or the pixels). It falls back to
// sending pixels inline when shared memory or a temp file can't be made.
func (s *Surface) transmit(f *Frame, r Rect, emit func(Medium, []byte)) int64 {
	size := r.W * r.H * 4
	switch s.t.caps.Medium {
	case MediumShm:
		name := fmt.Sprintf("/ct-%d-%d", os.Getpid(), s.t.shmSeq.Add(1))
		seg, err := createShm(name, size)
		if err == nil {
			copyBGRAToRGBA(seg.data, f.Pix, f.stride(), r, f.Premultiplied)
			seg.unmap()
			s.keepName(name)
			emit(MediumShm, []byte(name))
			return int64(size)
		}
	case MediumTempFile:
		file, err := os.CreateTemp("", "tty-graphics-protocol-ct-*.rgba")
		if err == nil {
			s.stage = grow(s.stage, size)
			copyBGRAToRGBA(s.stage, f.Pix, f.stride(), r, f.Premultiplied)
			_, werr := file.Write(s.stage)
			file.Close()
			if werr == nil {
				emit(MediumTempFile, []byte(file.Name()))
				return int64(size)
			}
			os.Remove(file.Name())
		}
	}
	s.stage = grow(s.stage, size)
	copyBGRAToRGBA(s.stage, f.Pix, f.stride(), r, f.Premultiplied)
	emit(MediumDirect, s.stage)
	return int64(size)
}

// keepName keeps the last shm names sent, so Close can unlink any the terminal never consumed.
func (s *Surface) keepName(name string) {
	const keep = 64
	if len(s.leftovers) >= keep {
		s.leftovers = append(s.leftovers[:0], s.leftovers[1:]...)
	}
	s.leftovers = append(s.leftovers, name)
}

// remember copies rectangle r of the frame into the shadow of what the terminal shows.
func (s *Surface) remember(f *Frame, r Rect) {
	if len(s.shadow) != f.Width*f.Height*4 {
		s.shadow = make([]byte, f.Width*f.Height*4)
	}
	stride := f.stride()
	for y := r.Y; y < r.Y+r.H; y++ {
		copy(s.shadow[(y*f.Width+r.X)*4:][:r.W*4], f.Pix[y*stride+r.X*4:][:r.W*4])
	}
}

// changed compares each damaged rectangle with the shadow, returns the bounding boxes of runs of
// changed rows, and brings the shadow up to date.
func (s *Surface) changed(f *Frame, damage []Rect) []Rect { return s.diff(f, damage, true) }

// diff is changed, optionally leaving the shadow alone.
func (s *Surface) diff(f *Frame, damage []Rect, update bool) []Rect {
	stride := f.stride()
	var out []Rect
	for _, r := range damage {
		run := Rect{}
		for y := r.Y; y < r.Y+r.H; y++ {
			src := f.Pix[y*stride+r.X*4:][:r.W*4]
			dst := s.shadow[(y*f.Width+r.X)*4:][:r.W*4]
			lo, hi := diffSpan(src, dst)
			if lo < 0 {
				if !run.Empty() {
					out = append(out, run)
					run = Rect{}
				}
				continue
			}
			if update {
				copy(dst[lo:hi], src[lo:hi])
			}
			row := Rect{r.X + lo/4, y, (hi - lo) / 4, 1}
			if run.Empty() {
				run = row
			} else {
				run = run.Union(row)
			}
		}
		if !run.Empty() {
			out = append(out, run)
		}
	}
	return out
}

// diffSpan returns the byte range [lo, hi) of a and b that differs, rounded out to whole pixels,
// or -1 if they are equal.
func diffSpan(a, b []byte) (lo, hi int) {
	if bytes.Equal(a, b) {
		return -1, -1
	}
	n := len(a)
	lo = 0
	for lo+8 <= n && binary.LittleEndian.Uint64(a[lo:]) == binary.LittleEndian.Uint64(b[lo:]) {
		lo += 8
	}
	for lo < n && a[lo] == b[lo] {
		lo++
	}
	hi = n
	for hi-8 >= lo && binary.LittleEndian.Uint64(a[hi-8:]) == binary.LittleEndian.Uint64(b[hi-8:]) {
		hi -= 8
	}
	for hi > lo && a[hi-1] == b[hi-1] {
		hi--
	}
	return lo &^ 3, (hi + 3) &^ 3
}

func grow(b []byte, n int) []byte {
	if cap(b) < n {
		return make([]byte, n)
	}
	return b[:n]
}

func overlapsAny(r Rect, list []Rect) bool {
	for _, d := range list {
		if r.Overlaps(d) {
			return true
		}
	}
	return false
}

// mergeRects folds overlapping (or touching) rectangles together, and folds the list down to 16,
// so a busy frame turns into a few commands, not hundreds.
func mergeRects(in []Rect) []Rect {
	out := append([]Rect(nil), in...)
	for changed := true; changed; {
		changed = false
		for i := 0; i < len(out) && !changed; i++ {
			for j := i + 1; j < len(out); j++ {
				a, b := out[i], out[j]
				grown := Rect{a.X - 1, a.Y - 1, a.W + 2, a.H + 2}
				if grown.Overlaps(b) || len(out) > 16 {
					out[i] = a.Union(b)
					out = append(out[:j], out[j+1:]...)
					changed = true
					break
				}
			}
		}
	}
	return out
}
