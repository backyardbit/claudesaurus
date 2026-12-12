package term

import (
	"encoding/base64"
	"strconv"
)

// Kitty graphics protocol encoding (https://sw.kovidgoyal.net/kitty/graphics-protocol/).
//
// Every command is APC G keys ; payload ST. Pixels are always f=32 (RGBA, straight alpha).

// Medium is how pixel data reaches the terminal.
type Medium byte

const (
	// MediumShm names a POSIX shared memory object (t=s); the terminal reads and unlinks it.
	MediumShm Medium = 's'
	// MediumTempFile names a file whose name contains tty-graphics-protocol (t=t); the terminal
	// reads and deletes it.
	MediumTempFile Medium = 't'
	// MediumDirect sends base64 pixels in the escape sequence itself (t=d), in 4096-byte chunks.
	MediumDirect Medium = 'd'
)

func (m Medium) String() string {
	switch m {
	case MediumShm:
		return "shared memory"
	case MediumTempFile:
		return "temp file"
	}
	return "direct"
}

// Quiet levels: q=0 answers every command, q=1 only errors, q=2 nothing.
const (
	QuietNone   = 0
	QuietErrors = 1
	QuietAll    = 2
)

const directChunk = 4096

// kittyCmd builds one graphics command. keys is the comma-separated key list without payload
// keys; payload is either a medium name/path (already raw, base64-encoded here) or pixel bytes for
// MediumDirect.
type kittyCmd struct {
	buf []byte
}

func (k *kittyCmd) key(name byte, v int) {
	if len(k.buf) > 0 {
		k.buf = append(k.buf, ',')
	}
	k.buf = append(k.buf, name, '=')
	k.buf = strconv.AppendInt(k.buf, int64(v), 10)
}

func (k *kittyCmd) keyByte(name, v byte) {
	if len(k.buf) > 0 {
		k.buf = append(k.buf, ',')
	}
	k.buf = append(k.buf, name, '=', v)
}

// graphicsWriter appends kitty commands to a byte slice, optionally wrapped for tmux passthrough.
type graphicsWriter struct {
	out  []byte
	tmux bool
	tmp  []byte
}

func (g *graphicsWriter) emit(keys []byte, payload []byte) {
	if !g.tmux {
		g.out = append(g.out, "\x1b_G"...)
		g.out = append(g.out, keys...)
		if len(payload) > 0 {
			g.out = append(g.out, ';')
			g.out = append(g.out, payload...)
		}
		g.out = append(g.out, "\x1b\\"...)
		return
	}
	// tmux passthrough: DCS tmux; <sequence with every ESC doubled> ST.
	g.out = append(g.out, "\x1bPtmux;\x1b\x1b_G"...)
	g.out = append(g.out, keys...)
	if len(payload) > 0 {
		g.out = append(g.out, ';')
		g.out = append(g.out, payload...)
	}
	g.out = append(g.out, "\x1b\x1b\\\x1b\\"...)
}

// command emits keys with the data. For MediumShm and MediumTempFile data is the object's name;
// for MediumDirect it is the pixels, sent in chunks with m=1 on all but the last.
func (g *graphicsWriter) command(keys *kittyCmd, medium Medium, data []byte, quiet int) {
	keys.keyByte('t', byte(medium))
	keys.key('q', quiet)
	if medium != MediumDirect {
		g.tmp = base64.StdEncoding.AppendEncode(g.tmp[:0], data)
		g.emit(keys.buf, g.tmp)
		return
	}
	g.tmp = base64.StdEncoding.AppendEncode(g.tmp[:0], data)
	encoded := g.tmp
	if len(encoded) <= directChunk {
		g.emit(keys.buf, encoded)
		return
	}
	first := append(keys.buf, ",m=1"...)
	g.emit(first, encoded[:directChunk])
	var more kittyCmd
	for off := directChunk; off < len(encoded); off += directChunk {
		end := min(off+directChunk, len(encoded))
		more.buf = more.buf[:0]
		more.key('q', quiet)
		if end < len(encoded) {
			more.key('m', 1)
		} else {
			more.key('m', 0)
		}
		g.emit(more.buf, encoded[off:end])
	}
}

// transmitAndPlace sends a whole image and shows it at the cursor (a=T), without moving the
// cursor (C=1). xOff/yOff are pixel offsets inside the cursor's cell.
func (g *graphicsWriter) transmitAndPlace(id, placement, width, height, xOff, yOff, z int, medium Medium, data []byte, quiet int) {
	var k kittyCmd
	k.keyByte('a', 'T')
	k.key('f', 32)
	k.key('s', width)
	k.key('v', height)
	k.key('i', id)
	k.key('p', placement)
	if xOff > 0 {
		k.key('X', xOff)
	}
	if yOff > 0 {
		k.key('Y', yOff)
	}
	k.key('C', 1)
	k.key('z', z)
	g.command(&k, medium, data, quiet)
}

// editFrame replaces a rectangle of the image's root frame (a=f, r=1) with new pixels,
// overwriting rather than blending (X=1).
func (g *graphicsWriter) editFrame(id int, r Rect, medium Medium, data []byte, quiet int) {
	var k kittyCmd
	k.keyByte('a', 'f')
	k.key('f', 32)
	k.key('i', id)
	k.key('r', 1)
	k.key('X', 1)
	k.key('x', r.X)
	k.key('y', r.Y)
	k.key('s', r.W)
	k.key('v', r.H)
	g.command(&k, medium, data, quiet)
}

// compose copies a rectangle of the image's root frame onto itself (a=c). The terminal refuses
// overlapping rectangles, so callers move content in bands no taller than the shift.
//
// In the protocol X,Y is the source rectangle's corner and x,y the destination's, and C=1
// replaces pixels where the default would alpha-blend them.
func (g *graphicsWriter) compose(id int, src Rect, dstX, dstY int) {
	var k kittyCmd
	k.keyByte('a', 'c')
	k.key('i', id)
	k.key('r', 1)
	k.key('c', 1)
	k.key('X', src.X)
	k.key('Y', src.Y)
	k.key('w', src.W)
	k.key('h', src.H)
	k.key('x', dstX)
	k.key('y', dstY)
	k.key('C', 1)
	k.key('q', QuietErrors)
	g.emit(k.buf, nil)
}

// deleteImage removes an image and frees its data (d=I).
func (g *graphicsWriter) deleteImage(id int) {
	var k kittyCmd
	k.keyByte('a', 'd')
	k.keyByte('d', 'I')
	k.key('i', id)
	k.key('q', QuietAll)
	g.emit(k.buf, nil)
}

// deleteAll removes every image this program placed and frees them (d=A).
func (g *graphicsWriter) deleteAll() {
	var k kittyCmd
	k.keyByte('a', 'd')
	k.keyByte('d', 'A')
	k.key('q', QuietAll)
	g.emit(k.buf, nil)
}

// moveTo positions the cursor at a 0-based cell.
func (g *graphicsWriter) moveTo(col, row int) {
	g.out = append(g.out, "\x1b["...)
	g.out = strconv.AppendInt(g.out, int64(row+1), 10)
	g.out = append(g.out, ';')
	g.out = strconv.AppendInt(g.out, int64(col+1), 10)
	g.out = append(g.out, 'H')
}
