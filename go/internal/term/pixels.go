package term

import "encoding/binary"

// Rect is a pixel rectangle.
type Rect struct{ X, Y, W, H int }

// Empty reports whether r covers no pixels.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }

// Area is r's size in pixels.
func (r Rect) Area() int {
	if r.Empty() {
		return 0
	}
	return r.W * r.H
}

// Union is the smallest rectangle covering both.
func (r Rect) Union(o Rect) Rect {
	if r.Empty() {
		return o
	}
	if o.Empty() {
		return r
	}
	x0, y0 := min(r.X, o.X), min(r.Y, o.Y)
	x1, y1 := max(r.X+r.W, o.X+o.W), max(r.Y+r.H, o.Y+o.H)
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Intersect is the overlap of both, empty if none.
func (r Rect) Intersect(o Rect) Rect {
	x0, y0 := max(r.X, o.X), max(r.Y, o.Y)
	x1, y1 := min(r.X+r.W, o.X+o.W), min(r.Y+r.H, o.Y+o.H)
	if x1 <= x0 || y1 <= y0 {
		return Rect{}
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Overlaps reports whether the two share a pixel.
func (r Rect) Overlaps(o Rect) bool { return !r.Intersect(o).Empty() }

// copyBGRAToRGBA copies rectangle r of a BGRA image (rows stride bytes apart) into dst as tightly
// packed RGBA, the only 32-bit layout the kitty protocol takes. With premultiplied set, colour is
// divided back out of alpha for pixels that aren't opaque or clear.
func copyBGRAToRGBA(dst, src []byte, stride int, r Rect, premultiplied bool) {
	rowBytes := r.W * 4
	for y := 0; y < r.H; y++ {
		s := src[(r.Y+y)*stride+r.X*4:][:rowBytes]
		d := dst[y*rowBytes:][:rowBytes]
		i := 0
		for ; i+8 <= rowBytes; i += 8 {
			v := binary.LittleEndian.Uint64(s[i:])
			// Swap bytes 0 and 2 of each pixel: B G R A -> R G B A.
			v = v&0xff00ff00ff00ff00 | (v&0x00ff000000ff0000)>>16 | (v&0x000000ff000000ff)<<16
			binary.LittleEndian.PutUint64(d[i:], v)
		}
		for ; i < rowBytes; i += 4 {
			d[i], d[i+1], d[i+2], d[i+3] = s[i+2], s[i+1], s[i], s[i+3]
		}
		if premultiplied {
			unpremultiply(d)
		}
	}
}

func unpremultiply(rgba []byte) {
	for i := 0; i+4 <= len(rgba); i += 4 {
		a := uint32(rgba[i+3])
		if a == 255 || a == 0 {
			continue
		}
		rgba[i] = uint8(min(uint32(rgba[i])*255/a, 255))
		rgba[i+1] = uint8(min(uint32(rgba[i+1])*255/a, 255))
		rgba[i+2] = uint8(min(uint32(rgba[i+2])*255/a, 255))
	}
}
