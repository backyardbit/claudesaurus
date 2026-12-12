package term

import (
	"bytes"
	"encoding/base64"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// maxPending caps how much of an unterminated sequence the parser keeps before giving it up as
// unknown bytes. Pastes are exempt: they are collected until their end marker.
const maxPending = 4 << 20

var pasteEnd = []byte("\x1b[201~")

// Parser turns the bytes a terminal sends into events. It is a streaming parser: a sequence split
// across reads is kept until the rest arrives. Feed it every read; call Flush when input has been
// quiet for a moment, so that a lone ESC becomes the escape key.
type Parser struct {
	buf   []byte
	paste *bytes.Buffer
	// Set from other goroutines (a resize, the end of probing) while parsing runs.
	cellW, cellH atomic.Int32
	pixelMs      atomic.Bool
}

// NewParser makes a parser. Cell size converts cell-based mouse reports to pixels and sets the
// size of a wheel notch; pixelMouse says the terminal reports mouse positions in pixels (1016).
func NewParser(cellW, cellH int, pixelMouse bool) *Parser {
	p := &Parser{}
	p.SetCellSize(cellW, cellH)
	p.pixelMs.Store(pixelMouse)
	return p
}

// SetCellSize updates the cell size used for mouse and wheel events.
func (p *Parser) SetCellSize(w, h int) {
	if w <= 0 {
		w = 8
	}
	if h <= 0 {
		h = 16
	}
	p.cellW.Store(int32(w))
	p.cellH.Store(int32(h))
}

// SetPixelMouse says whether mouse reports are in pixels.
func (p *Parser) SetPixelMouse(on bool) { p.pixelMs.Store(on) }

// Pending reports whether bytes are waiting for the rest of a sequence.
func (p *Parser) Pending() bool { return len(p.buf) > 0 }

// Feed parses b and returns the events it completes.
func (p *Parser) Feed(b []byte) []Event {
	p.buf = append(p.buf, b...)
	return p.parse(false)
}

// Flush gives up waiting: a lone ESC becomes the escape key, and an unfinished sequence is
// reported as unknown bytes. An unfinished paste is kept.
func (p *Parser) Flush() []Event {
	return p.parse(true)
}

func (p *Parser) parse(flush bool) []Event {
	var out []Event
	i := 0
	for i < len(p.buf) {
		if p.paste != nil {
			rest := p.buf[i:]
			if end := bytes.Index(rest, pasteEnd); end >= 0 {
				p.paste.Write(rest[:end])
				out = append(out, PasteEvent{Text: p.paste.String()})
				p.paste = nil
				i += end + len(pasteEnd)
				continue
			}
			// Keep a possible partial end marker for the next read.
			keep := min(len(rest), len(pasteEnd)-1)
			for keep > 0 && !bytes.HasPrefix(pasteEnd, rest[len(rest)-keep:]) {
				keep--
			}
			p.paste.Write(rest[:len(rest)-keep])
			i = len(p.buf) - keep
			break
		}
		n, events := p.next(p.buf[i:], flush)
		if n == 0 {
			if len(p.buf)-i > maxPending {
				out = append(out, UnknownEvent{Bytes: append([]byte(nil), p.buf[i:]...)})
				i = len(p.buf)
			}
			break
		}
		out = append(out, events...)
		i += n
	}
	p.buf = append(p.buf[:0], p.buf[i:]...)
	return out
}

// next parses one item from the start of b. It returns 0 bytes consumed when b holds only the
// beginning of a sequence (unless flush is set).
func (p *Parser) next(b []byte, flush bool) (int, []Event) {
	c := b[0]
	if c != 0x1b {
		return p.plain(b, flush)
	}
	if len(b) == 1 {
		if flush {
			return 1, []Event{KeyEvent{Key: "escape", Code: 27}}
		}
		return 0, nil
	}
	var end, bodyStart int
	switch b[1] {
	case '[':
		return p.csi(b, flush)
	case ']', '_', 'P':
		bodyStart = 2
		end = stringEnd(b, bodyStart, b[1] == ']')
		if end < 0 {
			if flush {
				return len(b), []Event{UnknownEvent{Bytes: append([]byte(nil), b...)}}
			}
			return 0, nil
		}
		body := string(b[bodyStart:end])
		n := end + 2
		if end < len(b) && b[end] == 0x07 {
			n = end + 1
		}
		switch b[1] {
		case ']':
			return n, p.osc(body, b[:n])
		case '_':
			return n, apc(body, b[:n])
		default:
			return n, dcs(body, b[:n])
		}
	case 'O':
		if len(b) < 3 {
			if flush {
				return 2, []Event{KeyEvent{Key: "o", Code: 'o', Text: "O", Mods: Mods{Alt: true, Shift: true}}}
			}
			return 0, nil
		}
		if name, ok := letterKeys[b[2]]; ok {
			return 3, []Event{KeyEvent{Key: name, Code: functionalCode(name)}}
		}
		return 3, []Event{UnknownEvent{Bytes: append([]byte(nil), b[:3]...)}}
	case 0x1b:
		// ESC ESC: alt+escape, unless the second ESC starts a sequence.
		if len(b) >= 3 && (b[2] == '[' || b[2] == 'O') {
			return 1, []Event{KeyEvent{Key: "escape", Code: 27}}
		}
		if len(b) == 2 && !flush {
			return 0, nil
		}
		return 2, []Event{KeyEvent{Key: "escape", Code: 27, Mods: Mods{Alt: true}}}
	}
	// ESC followed by a key: that key with alt.
	n, events := p.plain(b[1:], flush)
	if n == 0 {
		return 0, nil
	}
	for i, e := range events {
		if k, ok := e.(KeyEvent); ok {
			k.Mods.Alt = true
			k.Text = ""
			events[i] = k
		}
	}
	return n + 1, events
}

// stringEnd finds the terminator of an OSC/APC/DCS body starting at from: ST (ESC \), or BEL for
// OSC. It returns the index of the terminator, or -1.
func stringEnd(b []byte, from int, bel bool) int {
	for j := from; j < len(b); j++ {
		if b[j] == 0x1b && j+1 < len(b) && b[j+1] == '\\' {
			return j
		}
		if bel && b[j] == 0x07 {
			return j
		}
	}
	return -1
}

// plain parses a key typed without an escape sequence: a character or a C0 control.
func (p *Parser) plain(b []byte, flush bool) (int, []Event) {
	c := b[0]
	switch {
	case c == 0x0d:
		return 1, []Event{KeyEvent{Key: "enter", Code: 13}}
	case c == 0x09:
		return 1, []Event{KeyEvent{Key: "tab", Code: 9}}
	case c == 0x7f:
		return 1, []Event{KeyEvent{Key: "backspace", Code: 127}}
	case c == 0x1b:
		return 1, []Event{KeyEvent{Key: "escape", Code: 27}}
	case c == 0:
		return 1, []Event{KeyEvent{Key: " ", Code: ' ', Mods: Mods{Ctrl: true}}}
	case c < 0x1b:
		r := rune(c) + 'a' - 1
		return 1, []Event{KeyEvent{Key: string(r), Code: r, Mods: Mods{Ctrl: true}}}
	case c < 0x20:
		r := rune(c) + '@'
		return 1, []Event{KeyEvent{Key: string(r), Code: r, Mods: Mods{Ctrl: true}}}
	}
	if !utf8.FullRune(b) {
		if !flush {
			return 0, nil
		}
		return len(b), []Event{UnknownEvent{Bytes: append([]byte(nil), b...)}}
	}
	r, n := utf8.DecodeRune(b)
	key := KeyEvent{Key: keyName(r), Code: r, Text: string(r)}
	if r >= 'A' && r <= 'Z' {
		key.Mods.Shift = true
		key.Code = r + 'a' - 'A'
	}
	return n, []Event{key}
}

// functionalCode is the kitty code for a named key, for keys that arrive as legacy sequences.
func functionalCode(name string) rune { return kittyCodes[name] }

var kittyCodes = func() map[string]rune {
	m := make(map[string]rune, len(kittyNames))
	for code, name := range kittyNames {
		m[name] = code
	}
	return m
}()

func (p *Parser) csi(b []byte, flush bool) (int, []Event) {
	j := 2
	for j < len(b) && b[j] >= 0x30 && b[j] <= 0x3f {
		j++
	}
	paramsEnd := j
	for j < len(b) && b[j] >= 0x20 && b[j] <= 0x2f {
		j++
	}
	if j >= len(b) {
		if flush {
			return len(b), []Event{UnknownEvent{Bytes: append([]byte(nil), b...)}}
		}
		return 0, nil
	}
	final := b[j]
	if final < 0x40 || final > 0x7e {
		return j + 1, []Event{UnknownEvent{Bytes: append([]byte(nil), b[:j+1]...)}}
	}
	params := string(b[2:paramsEnd])
	inter := string(b[paramsEnd:j])
	n := j + 1
	raw := b[:n]
	unknown := []Event{UnknownEvent{Bytes: append([]byte(nil), raw...)}}

	var prefix byte
	if params != "" && (params[0] == '?' || params[0] == '<' || params[0] == '>' || params[0] == '=') {
		prefix = params[0]
		params = params[1:]
	}
	switch {
	case prefix == '<' && (final == 'M' || final == 'm') && inter == "":
		if e, ok := p.sgrMouse(params, final == 'M'); ok {
			return n, []Event{e}
		}
		return n, unknown
	case prefix == '?' && final == 'u':
		return n, []Event{KeyboardFlagsReport{Flags: atoi(params)}}
	case prefix == '?' && final == 'y' && inter == "$":
		f := ints(params, ';')
		if len(f) == 2 {
			return n, []Event{ModeReport{Mode: f[0], Value: f[1], Private: true}}
		}
	case prefix == 0 && final == 'y' && inter == "$":
		f := ints(params, ';')
		if len(f) == 2 {
			return n, []Event{ModeReport{Mode: f[0], Value: f[1]}}
		}
	case prefix == '?' && final == 'c':
		return n, []Event{DeviceAttributes{Params: ints(params, ';')}}
	case prefix == '?' && final == 'n':
		f := ints(params, ';')
		if len(f) == 2 && f[0] == 997 {
			return n, []Event{ColorSchemeEvent{Dark: f[1] == 1}}
		}
	case prefix == 0 && final == 't' && inter == "":
		f := ints(params, ';')
		if len(f) > 0 {
			return n, []Event{WindowReport{Kind: f[0], Params: f[1:]}}
		}
	case prefix == 0 && inter == "" && params == "" && final == 'I':
		return n, []Event{FocusEvent{Focused: true}}
	case prefix == 0 && inter == "" && params == "" && final == 'O':
		return n, []Event{FocusEvent{Focused: false}}
	case prefix == 0 && inter == "" && final == 'u':
		if e, ok := kittyKey(params); ok {
			return n, []Event{e}
		}
	case prefix == 0 && inter == "" && final == '~':
		if params == "200" {
			p.paste = &bytes.Buffer{}
			return n, nil
		}
		if params == "201" {
			return n, nil
		}
		if e, ok := tildeKey(params); ok {
			return n, []Event{e}
		}
	case prefix == 0 && inter == "" && final == 'Z':
		return n, []Event{KeyEvent{Key: "tab", Code: 9, Mods: Mods{Shift: true}}}
	case prefix == 0 && inter == "" && letterKeys[final] != "":
		// CSI R with two plain numbers is a cursor position report, not F3.
		if final == 'R' && !strings.HasPrefix(params, "1;") {
			break
		}
		if e, ok := letterKey(params, final); ok {
			return n, []Event{e}
		}
	}
	return n, unknown
}

// kittyKey parses the parameters of CSI code[:shifted[:base]] ; mods[:event] ; text u.
func kittyKey(params string) (KeyEvent, bool) {
	fields := strings.Split(params, ";")
	codes := ints(fields[0], ':')
	if len(codes) == 0 || codes[0] <= 0 {
		return KeyEvent{}, false
	}
	k := KeyEvent{Code: rune(codes[0]), Key: keyName(rune(codes[0]))}
	if len(codes) > 1 {
		k.Shifted = rune(codes[1])
	}
	if len(codes) > 2 {
		k.Base = rune(codes[2])
	}
	if len(fields) > 1 {
		applyModsEvent(&k, fields[1])
	}
	if len(fields) > 2 && fields[2] != "" {
		var text []rune
		for _, cp := range ints(fields[2], ':') {
			if cp > 0 {
				text = append(text, rune(cp))
			}
		}
		k.Text = string(text)
	} else if k.Kind != KeyRelease && printable(k.Code) && !k.Mods.Ctrl && !k.Mods.Alt && !k.Mods.Super {
		r := k.Code
		if k.Mods.Shift {
			if k.Shifted > 0 {
				r = k.Shifted
			} else if r >= 'a' && r <= 'z' {
				r -= 'a' - 'A'
			}
		}
		k.Text = string(r)
	}
	return k, true
}

func applyModsEvent(k *KeyEvent, field string) {
	parts := strings.SplitN(field, ":", 2)
	k.Mods = decodeMods(atoi(parts[0]))
	if len(parts) == 2 {
		switch atoi(parts[1]) {
		case 2:
			k.Kind = KeyRepeat
		case 3:
			k.Kind = KeyRelease
		}
	}
}

func tildeKey(params string) (KeyEvent, bool) {
	fields := strings.Split(params, ";")
	name, ok := tildeKeys[atoi(fields[0])]
	if !ok {
		return KeyEvent{}, false
	}
	k := KeyEvent{Key: name, Code: functionalCode(name)}
	if len(fields) > 1 {
		applyModsEvent(&k, fields[1])
	}
	return k, true
}

func letterKey(params string, final byte) (KeyEvent, bool) {
	name := letterKeys[final]
	k := KeyEvent{Key: name, Code: functionalCode(name)}
	fields := strings.Split(params, ";")
	if len(fields) > 1 {
		applyModsEvent(&k, fields[1])
	} else if params != "" && params != "1" {
		return KeyEvent{}, false
	}
	return k, true
}

// sgrMouse parses CSI < b ; x ; y M/m.
func (p *Parser) sgrMouse(params string, press bool) (Event, bool) {
	f := ints(params, ';')
	if len(f) != 3 {
		return nil, false
	}
	code, x, y := f[0], f[1], f[2]
	mods := Mods{Shift: code&4 != 0, Alt: code&8 != 0, Ctrl: code&16 != 0}
	var px, py, col, row int
	cw, ch := int(p.cellW.Load()), int(p.cellH.Load())
	if p.pixelMs.Load() {
		px, py = max(x-1, 0), max(y-1, 0)
		col, row = px/cw, py/ch
	} else {
		col, row = max(x-1, 0), max(y-1, 0)
		px, py = col*cw+cw/2, row*ch+ch/2
	}
	if code&64 != 0 && code&128 == 0 {
		w := WheelEvent{X: px, Y: py, Mods: mods}
		notch := float64(ch)
		switch code & 3 {
		case 0:
			w.DeltaY = -notch
		case 1:
			w.DeltaY = notch
		case 2:
			w.DeltaX = -notch
		case 3:
			w.DeltaX = notch
		}
		return w, true
	}
	var button MouseButton
	switch {
	case code&128 != 0:
		button = [...]MouseButton{ButtonBack, ButtonForward, ButtonNone, ButtonNone}[code&3]
	default:
		button = [...]MouseButton{ButtonLeft, ButtonMiddle, ButtonRight, ButtonNone}[code&3]
	}
	kind := MouseDown
	switch {
	case code&32 != 0:
		kind = MouseMove
	case !press:
		kind = MouseUp
	}
	return MouseEvent{Kind: kind, Button: button, X: px, Y: py, Col: col, Row: row, Mods: mods}, true
}

func (p *Parser) osc(body string, raw []byte) []Event {
	num, rest, _ := strings.Cut(body, ";")
	switch num {
	case "10", "11", "12":
		if c, ok := parseColor(rest); ok {
			return []Event{ColorReply{Index: map[string]int{"10": ColorForeground, "11": ColorBackground, "12": ColorCursor}[num], Color: c}}
		}
	case "4":
		idx, spec, ok := strings.Cut(rest, ";")
		if c, good := parseColor(spec); ok && good {
			return []Event{ColorReply{Index: atoi(idx), Color: c}}
		}
	case "52":
		_, data, ok := strings.Cut(rest, ";")
		if ok {
			if text, err := base64.StdEncoding.DecodeString(data); err == nil {
				return []Event{ClipboardEvent{Text: string(text)}}
			}
		}
	}
	return []Event{UnknownEvent{Bytes: append([]byte(nil), raw...)}}
}

// apc parses a kitty graphics reply: G key=value,... ; message.
func apc(body string, raw []byte) []Event {
	if !strings.HasPrefix(body, "G") {
		return []Event{UnknownEvent{Bytes: append([]byte(nil), raw...)}}
	}
	keys, msg, _ := strings.Cut(body[1:], ";")
	r := GraphicsReply{Message: msg}
	for kv := range strings.SplitSeq(keys, ",") {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "i":
			r.ID = atoi(v)
		case "I":
			r.Number = atoi(v)
		case "p":
			r.Placement = atoi(v)
		case "r":
			r.Frame = atoi(v)
		}
	}
	return []Event{r}
}

func dcs(body string, raw []byte) []Event {
	if v, ok := strings.CutPrefix(body, ">|"); ok {
		return []Event{VersionReport{Version: v}}
	}
	return []Event{UnknownEvent{Bytes: append([]byte(nil), raw...)}}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func ints(s string, sep byte) []int {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, string(sep))
	out := make([]int, len(parts))
	for i, p := range parts {
		out[i] = atoi(p)
	}
	return out
}
