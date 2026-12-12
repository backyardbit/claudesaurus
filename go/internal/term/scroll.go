package term

import "hash/maphash"

// Scrolling without resending pixels.
//
// PixelGUI scrolls cheaply by reading Chromium's scroll tree and moving layers. A renderer-agnostic
// surface can't see a scroll tree, so it detects one: when much of a frame changed, it hashes the
// changed rows of the new frame and of the shadow (what the terminal shows), looks for a vertical
// shift that lines many of them up, and moves those rows inside the terminal with kitty's compose
// command (a=c). The ordinary diff then sends whatever still differs, usually the newly exposed
// rows. Correctness never depends on the guess: terminal and shadow move together, and the diff
// catches every pixel the shift didn't explain.

const (
	minScrollRows = 32  // regions shorter than this are cheaper to resend
	maxBands      = 128 // a shift of |dy| rows takes region height / |dy| compose commands
)

var rowSeed = maphash.MakeSeed()

// detectScroll finds dy such that row y of the new frame equals row y-dy of the shadow for most
// rows of region. ok is false when no shift explains enough rows.
func (s *Surface) detectScroll(f *Frame, region Rect) (dy int, ok bool) {
	if region.H < minScrollRows || region.W < 16 {
		return 0, false
	}
	stride := f.stride()
	newRows := make([]uint64, region.H)
	oldRows := make([]uint64, region.H)
	where := make(map[uint64][]int, region.H)
	for i := range region.H {
		y := region.Y + i
		newRows[i] = maphash.Bytes(rowSeed, f.Pix[y*stride+region.X*4:][:region.W*4])
		oldRows[i] = maphash.Bytes(rowSeed, s.shadow[(y*f.Width+region.X)*4:][:region.W*4])
		if list := where[oldRows[i]]; len(list) < 4 {
			where[oldRows[i]] = append(list, i)
		}
	}
	// Vote with a sample of rows, then check the winner against every row.
	votes := map[int]int{}
	step := max(region.H/48, 1)
	for i := 0; i < region.H; i += step {
		if newRows[i] == oldRows[i] {
			continue
		}
		for _, j := range where[newRows[i]] {
			if j != i {
				votes[i-j]++
			}
		}
	}
	best, bestVotes := 0, 0
	for d, v := range votes {
		if v > bestVotes || v == bestVotes && abs(d) < abs(best) {
			best, bestVotes = d, v
		}
	}
	if bestVotes < 3 || region.H/abs(best) > maxBands {
		return 0, false
	}
	matched := 0
	for i := range region.H {
		if j := i - best; j >= 0 && j < region.H && newRows[i] == oldRows[j] {
			matched++
		}
	}
	if matched < minScrollRows/2 || matched*2 < region.H-abs(best) {
		return 0, false
	}
	return best, true
}

// scroll moves the rows of region by dy inside the terminal's image and in the shadow, in bands
// no taller than |dy| so no compose copies onto its own source.
func (s *Surface) scroll(g *graphicsWriter, f *Frame, region Rect, dy int) {
	a := abs(dy)
	rowBytes := region.W * 4
	moveShadow := func(dst, src, rows int) {
		for i := range rows {
			d, sr := dst+i, src+i
			if dy > 0 {
				d, sr = dst+rows-1-i, src+rows-1-i
			}
			copy(s.shadow[(d*f.Width+region.X)*4:][:rowBytes], s.shadow[(sr*f.Width+region.X)*4:][:rowBytes])
		}
	}
	if dy < 0 {
		// Content moves up: row y takes row y+a, top band first.
		end := region.Y + region.H - a
		for y := region.Y; y < end; y += a {
			h := min(a, end-y)
			g.compose(s.id, Rect{region.X, y + a, region.W, h}, region.X, y)
			moveShadow(y, y+a, h)
		}
	} else {
		// Content moves down: row y takes row y-a, bottom band first.
		for hi := region.Y + region.H; hi > region.Y+a; hi -= a {
			lo := max(hi-a, region.Y+a)
			g.compose(s.id, Rect{region.X, lo - a, region.W, hi - lo}, region.X, lo)
			moveShadow(lo, lo-a, hi-lo)
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// tryScroll looks for a scroll when a large part of the frame changed, and does it.
func (s *Surface) tryScroll(g *graphicsWriter, f *Frame, damage []Rect) bool {
	spans := s.diff(f, damage, false)
	var region Rect
	area := 0
	for _, r := range spans {
		region = region.Union(r)
		area += r.Area()
	}
	if area*8 < f.Width*f.Height {
		return false // under an eighth of the frame: just send it
	}
	dy, ok := s.detectScroll(f, region)
	if !ok {
		return false
	}
	s.scroll(g, f, region, dy)
	s.mu.Lock()
	s.stats.Scrolls++
	s.mu.Unlock()
	return true
}
