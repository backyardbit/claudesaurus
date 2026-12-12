package term

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func key(name string, kind KeyKind, text string, mods Mods) KeyEvent {
	return KeyEvent{Key: name, Kind: kind, Text: text, Mods: mods}
}

// keysOnly strips the protocol detail (codes) so expectations read like PixelGUI's onKey events.
func keysOnly(events []Event) []Event {
	out := make([]Event, 0, len(events))
	for _, e := range events {
		if k, ok := e.(KeyEvent); ok {
			k.Code, k.Shifted, k.Base = 0, 0, 0
			e = k
		}
		out = append(out, e)
	}
	return out
}

// TestRexRecording feeds the bytes Rex sent PixelGUI during a traced session (testdata, from
// go/cmd/term-trace), and expects the events PixelGUI reported for them (keys, pointer, wheel,
// focus), one byte at a time and all at once.
func TestRexRecording(t *testing.T) {
	data, err := os.ReadFile("testdata/rex-input.bin")
	if err != nil {
		t.Fatal(err)
	}
	none := Mods{}
	var palette []Event
	for i, c := range []RGBA{{0x1d, 0x1f, 0x21, 255}, {0xcc, 0x66, 0x66, 255}, {0xb5, 0xbd, 0x68, 255},
		{0xf0, 0xc6, 0x74, 255}, {0x81, 0xa2, 0xbe, 255}, {0xb2, 0x94, 0xbb, 255}, {0x8a, 0xbe, 0xb7, 255},
		{0xc5, 0xc8, 0xc6, 255}, {0x66, 0x66, 0x66, 255}, {0xd5, 0x4e, 0x53, 255}, {0xb9, 0xca, 0x4a, 255},
		{0xe7, 0xc5, 0x47, 255}, {0x7a, 0xa6, 0xda, 255}, {0xc3, 0x97, 0xd8, 255}, {0x70, 0xc0, 0xb1, 255},
		{0xea, 0xea, 0xea, 255}} {
		palette = append(palette, ColorReply{Index: i, Color: c})
	}
	want := []Event{
		WindowReport{Kind: 48, Params: []int{75, 200, 1200, 1600}},
		KeyboardFlagsReport{Flags: 1},
		ModeReport{Mode: 1016, Value: 1, Private: true},
		ModeReport{Mode: 5522, Value: 0, Private: true},
		ModeReport{Mode: 2031, Value: 2, Private: true},
		GraphicsReply{ID: 299, Message: "OK"},
		VersionReport{Version: "rex 1.0.1-preview.1"},
	}
	want = append(want, palette...)
	want = append(want,
		WindowReport{Kind: 6, Params: []int{16, 8}},
		// rex send "hi": plain text
		key("h", KeyPress, "h", none),
		key("i", KeyPress, "i", none),
		// rex send-key a, shift+a, ctrl+c, escape, enter, up, f5, alt+b, super+a,
		// ctrl+shift+left, backspace, tab, shift+tab, pagedown (kitty flags 27)
		key("a", KeyPress, "a", none), key("a", KeyRelease, "", none),
		key("a", KeyPress, "A", Mods{Shift: true}), key("a", KeyRelease, "", Mods{Shift: true}),
		key("c", KeyPress, "", Mods{Ctrl: true}), key("c", KeyRelease, "", Mods{Ctrl: true}),
		key("escape", KeyPress, "", none), key("escape", KeyRelease, "", none),
		key("enter", KeyPress, "", none), key("enter", KeyRelease, "", none),
		key("up", KeyPress, "", none), key("up", KeyRelease, "", none),
		key("f5", KeyPress, "", none), key("f5", KeyRelease, "", none),
		key("b", KeyPress, "", Mods{Alt: true}), key("b", KeyRelease, "", Mods{Alt: true}),
		key("a", KeyPress, "", Mods{Super: true}), key("a", KeyRelease, "", Mods{Super: true}),
		key("left", KeyPress, "", Mods{Ctrl: true, Shift: true}), key("left", KeyRelease, "", Mods{Ctrl: true, Shift: true}),
		key("backspace", KeyPress, "", none), key("backspace", KeyRelease, "", none),
		key("tab", KeyPress, "", none), key("tab", KeyRelease, "", none),
		key("tab", KeyPress, "", Mods{Shift: true}), key("tab", KeyRelease, "", Mods{Shift: true}),
		key("pagedown", KeyPress, "", none), key("pagedown", KeyRelease, "", none),
		// rex send "two\nlines": the newline arrives as ^J, as PixelGUI reports it
		key("t", KeyPress, "t", none), key("w", KeyPress, "w", none), key("o", KeyPress, "o", none),
		key("j", KeyPress, "", Mods{Ctrl: true}),
		key("l", KeyPress, "l", none), key("i", KeyPress, "i", none), key("n", KeyPress, "n", none),
		key("e", KeyPress, "e", none), key("s", KeyPress, "s", none),
		// SGR pixel mouse: press, release, wheel down, focus in/out, motion with no button
		MouseEvent{Kind: MouseDown, Button: ButtonLeft, X: 99, Y: 199, Col: 12, Row: 12},
		MouseEvent{Kind: MouseUp, Button: ButtonLeft, X: 99, Y: 199, Col: 12, Row: 12},
		WheelEvent{X: 299, Y: 399, DeltaY: 16},
		FocusEvent{Focused: true},
		FocusEvent{Focused: false},
		MouseEvent{Kind: MouseMove, Button: ButtonNone, X: 9, Y: 19, Col: 1, Row: 1},
	)

	t.Run("whole", func(t *testing.T) {
		p := NewParser(8, 16, true)
		got := keysOnly(append(p.Feed(data), p.Flush()...))
		compare(t, got, want)
	})
	t.Run("bytewise", func(t *testing.T) {
		p := NewParser(8, 16, true)
		var got []Event
		for i := range data {
			got = append(got, p.Feed(data[i:i+1])...)
		}
		compare(t, keysOnly(got), want)
	})
}

func compare(t *testing.T, got, want []Event) {
	t.Helper()
	for i := 0; i < max(len(got), len(want)); i++ {
		var g, w Event
		if i < len(got) {
			g = got[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if !reflect.DeepEqual(g, w) {
			t.Fatalf("event %d:\n got  %#v\n want %#v", i, g, w)
		}
	}
}

func TestParserSequences(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []Event
	}{
		{"kitty repeat", "\x1b[106;1:2u", []Event{KeyEvent{Key: "j", Code: 106, Kind: KeyRepeat, Text: "j"}}},
		{"kitty associated text, several codepoints", "\x1b[101;;101:769u", []Event{KeyEvent{Key: "e", Text: "e\u0301"}}},
		{"kitty text", "\x1b[101;;233u", []Event{KeyEvent{Key: "e", Code: 101, Text: "é"}}},
		{"kitty caps lock and num lock", "\x1b[97;193u", []Event{KeyEvent{Key: "a", Code: 97, Text: "a", Mods: Mods{CapsLock: true, NumLock: true}}}},
		{"kitty hyper meta", "\x1b[97;49u", []Event{KeyEvent{Key: "a", Code: 97, Mods: Mods{Hyper: true, Meta: true}, Text: "a"}}},
		{"space", "\x1b[32u", []Event{KeyEvent{Key: " ", Code: 32, Text: " "}}},
		{"legacy arrows", "\x1b[A\x1bOB\x1b[1;5C", []Event{
			KeyEvent{Key: "up"}, KeyEvent{Key: "down"}, KeyEvent{Key: "right", Mods: Mods{Ctrl: true}}}},
		{"legacy f1-f4", "\x1bOP\x1b[1;2Q\x1b[13~\x1bOS", []Event{
			KeyEvent{Key: "f1"}, KeyEvent{Key: "f2", Mods: Mods{Shift: true}}, KeyEvent{Key: "f3"}, KeyEvent{Key: "f4"}}},
		{"legacy tilde keys", "\x1b[3~\x1b[5;3~\x1b[24~", []Event{
			KeyEvent{Key: "delete"}, KeyEvent{Key: "pageup", Mods: Mods{Alt: true}}, KeyEvent{Key: "f12"}}},
		{"backtab", "\x1b[Z", []Event{KeyEvent{Key: "tab", Code: 9, Mods: Mods{Shift: true}}}},
		{"legacy alt+key", "\x1bx", []Event{KeyEvent{Key: "x", Code: 'x', Mods: Mods{Alt: true}}}},
		{"legacy ctrl", "\x01\x1a\x00", []Event{
			KeyEvent{Key: "a", Code: 'a', Mods: Mods{Ctrl: true}},
			KeyEvent{Key: "z", Code: 'z', Mods: Mods{Ctrl: true}},
			KeyEvent{Key: " ", Code: ' ', Mods: Mods{Ctrl: true}}}},
		{"legacy enter tab backspace", "\r\t\x7f", []Event{
			KeyEvent{Key: "enter", Code: 13}, KeyEvent{Key: "tab", Code: 9}, KeyEvent{Key: "backspace", Code: 127}}},
		{"uppercase", "Q", []Event{KeyEvent{Key: "q", Code: 'q', Text: "Q", Mods: Mods{Shift: true}}}},
		{"utf8", "é漢🙂", []Event{
			KeyEvent{Key: "é", Code: 'é', Text: "é"}, KeyEvent{Key: "漢", Code: '漢', Text: "漢"}, KeyEvent{Key: "🙂", Code: '🙂', Text: "🙂"}}},
		{"paste", "\x1b[200~hello\nworld\x1b[201~", []Event{PasteEvent{Text: "hello\nworld"}}},
		{"paste with escapes inside", "\x1b[200~a\x1b[Ab\x1b[201~x", []Event{PasteEvent{Text: "a\x1b[Ab"}, KeyEvent{Key: "x", Code: 'x', Text: "x"}}},
		{"mouse right drag", "\x1b[<34;50;60M", []Event{MouseEvent{Kind: MouseMove, Button: ButtonRight, X: 49, Y: 59, Col: 6, Row: 3}}},
		{"mouse modifiers", "\x1b[<28;1;1M", []Event{MouseEvent{Kind: MouseDown, Button: ButtonLeft, Mods: Mods{Shift: true, Alt: true, Ctrl: true}}}},
		{"mouse back button", "\x1b[<128;5;5M", []Event{MouseEvent{Kind: MouseDown, Button: ButtonBack, X: 4, Y: 4}}},
		{"wheel up, left, right", "\x1b[<64;1;1M\x1b[<66;1;1M\x1b[<67;1;1M", []Event{
			WheelEvent{DeltaY: -16}, WheelEvent{DeltaX: -16}, WheelEvent{DeltaX: 16}}},
		{"wheel with shift", "\x1b[<69;1;1M", []Event{WheelEvent{DeltaY: 16, Mods: Mods{Shift: true}}}},
		{"colour scheme", "\x1b[?997;1n\x1b[?997;2n", []Event{ColorSchemeEvent{Dark: true}, ColorSchemeEvent{Dark: false}}},
		{"osc colours, BEL and ST", "\x1b]11;rgb:2020/2020/2020\x07\x1b]10;#eeeeee\x1b\\", []Event{
			ColorReply{Index: ColorBackground, Color: RGBA{0x20, 0x20, 0x20, 255}},
			ColorReply{Index: ColorForeground, Color: RGBA{0xee, 0xee, 0xee, 255}}}},
		{"osc 52", "\x1b]52;c;aGVsbG8=\x1b\\", []Event{ClipboardEvent{Text: "hello"}}},
		{"graphics reply with frame", "\x1b_Gi=500,r=1;OK\x1b\\", []Event{GraphicsReply{ID: 500, Frame: 1, Message: "OK"}}},
		{"graphics error", "\x1b_Gi=503;EBADF: a file transmission must be a PNG (f=100)\x1b\\", []Event{
			GraphicsReply{ID: 503, Message: "EBADF: a file transmission must be a PNG (f=100)"}}},
		{"window reports", "\x1b[4;1120;1440t\x1b[8;70;180t", []Event{
			WindowReport{Kind: 4, Params: []int{1120, 1440}}, WindowReport{Kind: 8, Params: []int{70, 180}}}},
		{"DA1", "\x1b[?62;22c", []Event{DeviceAttributes{Params: []int{62, 22}}}},
		{"cursor position report is not F3", "\x1b[12;40R", []Event{UnknownEvent{Bytes: []byte("\x1b[12;40R")}}},
		{"unknown CSI", "\x1b[5x", []Event{UnknownEvent{Bytes: []byte("\x1b[5x")}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := NewParser(8, 16, true)
			got := append(p.Feed([]byte(c.in)), p.Flush()...)
			compare(t, keysOnly(got), keysOnly(c.want))
		})
	}
}

// TestKittyCodes checks the protocol detail keysOnly hides.
func TestKittyCodes(t *testing.T) {
	p := NewParser(8, 16, true)
	got := p.Feed([]byte("\x1b[57441;2u\x1b[97:65;2u\x1b[57376u\x1b[0;;101u"))
	want := []Event{
		KeyEvent{Key: "leftshift", Code: 57441, Mods: Mods{Shift: true}},
		KeyEvent{Key: "a", Code: 97, Shifted: 65, Text: "A", Mods: Mods{Shift: true}},
		KeyEvent{Key: "f13", Code: 57376},
		// code 0 is no key; it stays unknown rather than inventing one
		UnknownEvent{Bytes: []byte("\x1b[0;;101u")},
	}
	compare(t, got, want)
}

func TestParserSplitsAndEscape(t *testing.T) {
	p := NewParser(8, 16, true)
	if got := p.Feed([]byte("\x1b")); len(got) != 0 {
		t.Fatalf("lone ESC decided too early: %#v", got)
	}
	if got := p.Flush(); !reflect.DeepEqual(got, []Event{KeyEvent{Key: "escape", Code: 27}}) {
		t.Fatalf("flushed ESC: %#v", got)
	}
	// A sequence split mid-way waits for its rest.
	if got := p.Feed([]byte("\x1b[1;5")); len(got) != 0 {
		t.Fatalf("partial CSI: %#v", got)
	}
	if got := p.Feed([]byte("A")); !reflect.DeepEqual(got, []Event{KeyEvent{Key: "up", Mods: Mods{Ctrl: true}}}) {
		t.Fatalf("joined CSI: %#v", got)
	}
	// A paste split across reads, including its end marker.
	p.Feed([]byte("\x1b[200~one "))
	if got := p.Feed([]byte("two\x1b[20")); len(got) != 0 {
		t.Fatalf("paste ended early: %#v", got)
	}
	if got := p.Feed([]byte("1~")); !reflect.DeepEqual(got, []Event{PasteEvent{Text: "one two"}}) {
		t.Fatalf("paste: %#v", got)
	}
	// A large paste.
	big := strings.Repeat("x", 1<<20)
	got := p.Feed([]byte("\x1b[200~" + big + "\x1b[201~"))
	if len(got) != 1 || got[0].(PasteEvent).Text != big {
		t.Fatal("large paste lost")
	}
	// A split UTF-8 character.
	if got := p.Feed([]byte{0xe6, 0xbc}); len(got) != 0 {
		t.Fatalf("partial utf8: %#v", got)
	}
	if got := p.Feed([]byte{0xa2}); !reflect.DeepEqual(got, []Event{KeyEvent{Key: "漢", Code: '漢', Text: "漢"}}) {
		t.Fatalf("utf8: %#v", got)
	}
	// alt+escape and ESC followed by a sequence.
	if got := p.Feed([]byte("\x1b\x1b[A")); !reflect.DeepEqual(got, []Event{KeyEvent{Key: "escape", Code: 27}, KeyEvent{Key: "up"}}) {
		t.Fatalf("ESC then CSI: %#v", got)
	}
}

func TestCellMouse(t *testing.T) {
	p := NewParser(10, 20, false)
	got := p.Feed([]byte("\x1b[<0;3;2M"))
	want := []Event{MouseEvent{Kind: MouseDown, Button: ButtonLeft, X: 25, Y: 30, Col: 2, Row: 1}}
	compare(t, got, want)
}

func TestParseColor(t *testing.T) {
	for in, want := range map[string]RGBA{
		"rgb:ffff/0000/8080": {255, 0, 128, 255},
		"rgb:f/0/8":          {255, 0, 136, 255},
		"rgb:ff/00/80":       {255, 0, 128, 255},
		"rgba:ff/00/80/40":   {255, 0, 128, 64},
		"#102030":            {0x10, 0x20, 0x30, 255},
	} {
		got, ok := parseColor(in)
		if !ok || got != want {
			t.Errorf("%s: got %v %v, want %v", in, got, ok, want)
		}
	}
	if _, ok := parseColor("blue"); ok {
		t.Error("named colours are not reported by terminals")
	}
}
