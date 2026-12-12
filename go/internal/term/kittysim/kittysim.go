// Package kittysim is a small model of a terminal's kitty graphics state, for checking what a
// program sends: feed it the bytes written to a terminal and it keeps the images and placements
// a terminal would, and renders the pane's pixels. It also answers queries like a terminal, so
// it can stand in for one in tests.
//
// It understands cursor moves (CSI H, ESC 7/8), tmux passthrough, and the graphics commands
// a=t/T/p/f/c/d/q with t=d (chunked, zlib), t=s, t=t, and f=24/32. Everything else is skipped.
package kittysim

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Screen is the simulated terminal.
type Screen struct {
	Cols, Rows   int
	CellW, CellH int
	// ReadShm reads and unlinks a shared memory object, as a terminal does for t=s.
	ReadShm func(name string) ([]byte, error)
	// ReadFile reads and deletes a t=t temp file; by default from disk.
	ReadFile func(path string) ([]byte, error)
	// Reply receives what the terminal would answer. Nil discards answers.
	Reply func([]byte)

	Images     map[int]*Image
	Placements []*Placement
	Commands   int // graphics commands seen
	Errors     []string

	col, row     int
	saved        [2]int
	buf          []byte
	chunkKeys    map[string]string
	chunkPayload []byte
	seq          int
}

// Image is a stored image, as straight-alpha RGBA.
type Image struct {
	ID, W, H int
	Pix      []byte
}

// Placement is an image shown at a cell, offset by pixels.
type Placement struct {
	ImageID, ID int
	Col, Row    int
	X, Y        int // pixel offset inside the cell
	Z           int
	Crop        image.Rectangle // source rectangle; empty means the whole image
	order       int
}

// New makes a screen.
func New(cols, rows, cellW, cellH int) *Screen {
	return &Screen{Cols: cols, Rows: rows, CellW: cellW, CellH: cellH, Images: map[int]*Image{}}
}

// Write feeds bytes the program wrote. Sequences may be split across writes.
func (s *Screen) Write(p []byte) (int, error) {
	s.buf = append(s.buf, p...)
	i := 0
	for i < len(s.buf) {
		b := s.buf[i:]
		if b[0] != 0x1b {
			i++
			continue
		}
		if len(b) < 2 {
			break
		}
		switch b[1] {
		case '7':
			s.saved = [2]int{s.col, s.row}
			i += 2
			continue
		case '8':
			s.col, s.row = s.saved[0], s.saved[1]
			i += 2
			continue
		case '[':
			j := 2
			for j < len(b) && (b[j] < 0x40 || b[j] > 0x7e) {
				j++
			}
			if j >= len(b) {
				goto wait
			}
			s.csi(string(b[2:j]), b[j])
			i += j + 1
			continue
		case '_', ']', 'P':
			end := stEnd(b)
			if end < 0 {
				goto wait
			}
			body := b[2:end]
			n := end + 2
			if b[1] == ']' && b[end] == 0x07 {
				n = end + 1
			}
			switch {
			case b[1] == '_' && len(body) > 0 && body[0] == 'G':
				s.graphics(string(body[1:]))
			case b[1] == 'P' && bytes.HasPrefix(body, []byte("tmux;")):
				inner := bytes.ReplaceAll(body[5:], []byte("\x1b\x1b"), []byte("\x1b"))
				rest := append([]byte(nil), s.buf[i+n:]...)
				s.buf = s.buf[:0]
				s.Write(inner)
				s.buf = append(s.buf[:0], rest...)
				i = 0
				continue
			case b[1] == ']':
				s.osc(string(body))
			}
			i += n
			continue
		}
		i += 2
	}
wait:
	s.buf = append(s.buf[:0], s.buf[i:]...)
	return len(p), nil
}

// stEnd finds the end of a string sequence: ESC \ or BEL. For tmux passthrough, doubled ESCs
// inside don't end it.
func stEnd(b []byte) int {
	for j := 2; j < len(b); j++ {
		if b[j] == 0x07 && b[1] == ']' {
			return j
		}
		if b[j] == 0x1b {
			if j+1 >= len(b) {
				return -1
			}
			if b[j+1] == 0x1b && b[1] == 'P' {
				j++
				continue
			}
			if b[j+1] == '\\' {
				return j
			}
		}
	}
	return -1
}

func (s *Screen) reply(format string, args ...any) {
	if s.Reply != nil {
		s.Reply([]byte(fmt.Sprintf(format, args...)))
	}
}

func (s *Screen) csi(params string, final byte) {
	switch {
	case final == 'H':
		f := strings.Split(params, ";")
		row, col := 1, 1
		if len(f) > 0 && f[0] != "" {
			row, _ = strconv.Atoi(f[0])
		}
		if len(f) > 1 && f[1] != "" {
			col, _ = strconv.Atoi(f[1])
		}
		s.row, s.col = row-1, col-1
	case final == 'c' && params == "":
		s.reply("\x1b[?62;22c")
	case final == 'u' && params == "?":
		s.reply("\x1b[?27u")
	case final == 'p' && strings.HasPrefix(params, "?") && strings.HasSuffix(params, "$"):
		mode := strings.TrimSuffix(params[1:], "$")
		value := 2
		if mode == "1016" {
			value = 1
		}
		if mode == "5522" {
			value = 0
		}
		s.reply("\x1b[?%s;%d$y", mode, value)
	case final == 't' && params == "16":
		s.reply("\x1b[6;%d;%dt", s.CellH, s.CellW)
	case final == 't' && params == "14":
		s.reply("\x1b[4;%d;%dt", s.Rows*s.CellH, s.Cols*s.CellW)
	case final == 'q' && params == ">0":
		s.reply("\x1bP>|kittysim\x1b\\")
	}
}

func (s *Screen) osc(body string) {
	switch {
	case body == "10;?":
		s.reply("\x1b]10;rgb:eeee/eeee/eeee\x1b\\")
	case body == "11;?":
		s.reply("\x1b]11;rgb:2020/2020/2020\x1b\\")
	case strings.HasPrefix(body, "4;") && strings.HasSuffix(body, ";?"):
		s.reply("\x1b]4;%s;rgb:8080/8080/8080\x1b\\", strings.TrimSuffix(body[2:], ";?"))
	}
}

func (s *Screen) graphics(body string) {
	keyText, payload, _ := strings.Cut(body, ";")
	keys := map[string]string{}
	for _, kv := range strings.Split(keyText, ",") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			keys[k] = v
		}
	}
	if s.chunkKeys != nil {
		// A continuation chunk carries only m (and q).
		s.chunkPayload = append(s.chunkPayload, payload...)
		if keys["m"] == "1" {
			return
		}
		keys, payload = s.chunkKeys, string(s.chunkPayload)
		s.chunkKeys, s.chunkPayload = nil, nil
	} else if keys["m"] == "1" {
		s.chunkKeys = keys
		s.chunkPayload = append(s.chunkPayload[:0], payload...)
		return
	}
	s.Commands++
	if err := s.run(keys, payload); err != nil {
		s.Errors = append(s.Errors, err.Error())
		if q := num(keys, "q", 0); q < 2 {
			s.reply("\x1b_Gi=%d;%s\x1b\\", num(keys, "i", 0), err.Error())
		}
		return
	}
	if q := num(keys, "q", 0); q == 0 && keys["a"] != "d" && keys["a"] != "p" {
		if keys["a"] == "f" {
			s.reply("\x1b_Gi=%d,r=1;OK\x1b\\", num(keys, "i", 0))
		} else {
			s.reply("\x1b_Gi=%d;OK\x1b\\", num(keys, "i", 0))
		}
	}
}

func num(keys map[string]string, k string, def int) int {
	v, ok := keys[k]
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

// data loads the pixels a command carries, as RGBA of w*h.
func (s *Screen) data(keys map[string]string, payload string, w, h int) ([]byte, error) {
	var raw []byte
	switch keys["t"] {
	case "", "d":
		d, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, fmt.Errorf("EINVAL: base64: %v", err)
		}
		raw = d
	case "s", "t":
		name, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, fmt.Errorf("EINVAL: name: %v", err)
		}
		if keys["t"] == "s" {
			if s.ReadShm == nil {
				return nil, fmt.Errorf("EBADF: no shared memory")
			}
			raw, err = s.ReadShm(string(name))
		} else {
			read := s.ReadFile
			if read == nil {
				read = func(path string) ([]byte, error) {
					defer os.Remove(path)
					return os.ReadFile(path)
				}
			}
			raw, err = read(string(name))
		}
		if err != nil {
			return nil, fmt.Errorf("EBADF: %v", err)
		}
		if off := num(keys, "O", 0); off > 0 && off <= len(raw) {
			raw = raw[off:]
		}
		if n := num(keys, "S", 0); n > 0 && n <= len(raw) {
			raw = raw[:n]
		}
	default:
		return nil, fmt.Errorf("EINVAL: medium %s", keys["t"])
	}
	if keys["o"] == "z" {
		r, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("EINVAL: zlib: %v", err)
		}
		raw, err = io.ReadAll(r)
		if err != nil {
			return nil, fmt.Errorf("EINVAL: zlib: %v", err)
		}
	}
	switch num(keys, "f", 32) {
	case 32:
		if len(raw) < w*h*4 {
			return nil, fmt.Errorf("ENODATA: %d bytes for %dx%d", len(raw), w, h)
		}
		return raw[:w*h*4], nil
	case 24:
		if len(raw) < w*h*3 {
			return nil, fmt.Errorf("ENODATA: %d bytes for %dx%d", len(raw), w, h)
		}
		out := make([]byte, w*h*4)
		for i := 0; i < w*h; i++ {
			copy(out[i*4:], raw[i*3:i*3+3])
			out[i*4+3] = 255
		}
		return out, nil
	}
	return nil, fmt.Errorf("EINVAL: format")
}

func (s *Screen) run(keys map[string]string, payload string) error {
	id := num(keys, "i", 0)
	switch keys["a"] {
	case "q":
		_, err := s.data(keys, payload, num(keys, "s", 0), num(keys, "v", 0))
		return err
	case "", "t", "T":
		w, h := num(keys, "s", 0), num(keys, "v", 0)
		pix, err := s.data(keys, payload, w, h)
		if err != nil {
			return err
		}
		// Retransmitting an id replaces the image; its placements go with it.
		s.removePlacements(id, -1)
		s.Images[id] = &Image{ID: id, W: w, H: h, Pix: append([]byte(nil), pix...)}
		if keys["a"] == "T" {
			s.place(id, keys)
		}
	case "p":
		if s.Images[id] == nil {
			return fmt.Errorf("ENOENT: no image %d", id)
		}
		s.place(id, keys)
	case "f":
		img := s.Images[id]
		if img == nil {
			return fmt.Errorf("ENOENT: no image %d", id)
		}
		if num(keys, "r", 0) != 1 {
			return fmt.Errorf("EINVAL: only the root frame is modelled")
		}
		x, y := num(keys, "x", 0), num(keys, "y", 0)
		w, h := num(keys, "s", img.W), num(keys, "v", img.H)
		if x < 0 || y < 0 || x+w > img.W || y+h > img.H {
			return fmt.Errorf("EINVAL: edit %dx%d+%d+%d outside %dx%d", w, h, x, y, img.W, img.H)
		}
		pix, err := s.data(keys, payload, w, h)
		if err != nil {
			return err
		}
		replace := num(keys, "X", 0) == 1
		for row := 0; row < h; row++ {
			dst := img.Pix[((y+row)*img.W+x)*4:][:w*4]
			src := pix[row*w*4:][:w*4]
			if replace {
				copy(dst, src)
			} else {
				blend(dst, src)
			}
		}
	case "c":
		// Compose a rectangle of the root frame onto itself, refusing overlap as Rex does.
		img := s.Images[id]
		if img == nil {
			return fmt.Errorf("ENOENT: no image %d", id)
		}
		if num(keys, "r", 1) != 1 || num(keys, "c", 1) != 1 {
			return fmt.Errorf("EINVAL: only the root frame is modelled")
		}
		// As the protocol says: X,Y is the source corner, x,y the destination's.
		at := image.Pt(num(keys, "X", 0), num(keys, "Y", 0))
		src := image.Rectangle{Min: at, Max: at.Add(image.Pt(num(keys, "w", img.W), num(keys, "h", img.H)))}
		dst := src.Sub(src.Min).Add(image.Pt(num(keys, "x", 0), num(keys, "y", 0)))
		bounds := image.Rect(0, 0, img.W, img.H)
		if !src.In(bounds) || !dst.In(bounds) {
			return fmt.Errorf("EINVAL: compose outside the image")
		}
		if src.Overlaps(dst) {
			return fmt.Errorf("EINVAL: source and destination rectangles overlap")
		}
		rowBytes := src.Dx() * 4
		replace := num(keys, "C", 0) == 1
		for row := 0; row < src.Dy(); row++ {
			d := img.Pix[((dst.Min.Y+row)*img.W+dst.Min.X)*4:][:rowBytes]
			from := img.Pix[((src.Min.Y+row)*img.W+src.Min.X)*4:][:rowBytes]
			if replace {
				copy(d, from)
			} else {
				blend(d, from) // the default: alpha blend onto the destination
			}
		}
	case "d":
		switch keys["d"] {
		case "", "a", "A":
			s.Placements = nil
			if keys["d"] == "A" {
				s.Images = map[int]*Image{}
			}
		case "i", "I":
			s.removePlacements(id, num(keys, "p", -1))
			if keys["d"] == "I" {
				delete(s.Images, id)
			}
		}
	default:
		return fmt.Errorf("EINVAL: action %s", keys["a"])
	}
	return nil
}

func (s *Screen) place(id int, keys map[string]string) {
	pid := num(keys, "p", 0)
	if pid > 0 {
		s.removePlacements(id, pid)
	}
	s.seq++
	p := &Placement{ImageID: id, ID: pid, Col: s.col, Row: s.row, X: num(keys, "X", 0),
		Y: num(keys, "Y", 0), Z: num(keys, "z", 0), order: s.seq}
	if w, h := num(keys, "w", 0), num(keys, "h", 0); w > 0 && h > 0 {
		x, y := num(keys, "x", 0), num(keys, "y", 0)
		p.Crop = image.Rect(x, y, x+w, y+h)
	}
	s.Placements = append(s.Placements, p)
}

func (s *Screen) removePlacements(id, pid int) {
	kept := s.Placements[:0]
	for _, p := range s.Placements {
		if p.ImageID == id && (pid < 0 || p.ID == pid) {
			continue
		}
		kept = append(kept, p)
	}
	s.Placements = kept
}

// Render draws every placement, lowest z first, onto a transparent pane-sized canvas.
func (s *Screen) Render() *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, s.Cols*s.CellW, s.Rows*s.CellH))
	ps := append([]*Placement(nil), s.Placements...)
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Z != ps[j].Z {
			return ps[i].Z < ps[j].Z
		}
		return ps[i].order < ps[j].order
	})
	for _, p := range ps {
		img := s.Images[p.ImageID]
		if img == nil {
			continue
		}
		src := image.Rect(0, 0, img.W, img.H)
		if !p.Crop.Empty() {
			src = p.Crop.Intersect(src)
		}
		ox, oy := p.Col*s.CellW+p.X, p.Row*s.CellH+p.Y
		for y := src.Min.Y; y < src.Max.Y; y++ {
			dy := oy + y - src.Min.Y
			if dy < 0 || dy >= out.Rect.Dy() {
				continue
			}
			for x := src.Min.X; x < src.Max.X; x++ {
				dx := ox + x - src.Min.X
				if dx < 0 || dx >= out.Rect.Dx() {
					continue
				}
				blend(out.Pix[out.PixOffset(dx, dy):][:4], img.Pix[(y*img.W+x)*4:][:4])
			}
		}
	}
	return out
}

// blend draws straight-alpha src over dst.
func blend(dst, src []byte) {
	for i := 0; i+4 <= len(src); i += 4 {
		a := uint32(src[i+3])
		switch a {
		case 255:
			copy(dst[i:i+4], src[i:i+4])
		case 0:
		default:
			for c := 0; c < 3; c++ {
				dst[i+c] = uint8((uint32(src[i+c])*a + uint32(dst[i+c])*(255-a)) / 255)
			}
			dst[i+3] = uint8(a + uint32(dst[i+3])*(255-a)/255)
		}
	}
}
