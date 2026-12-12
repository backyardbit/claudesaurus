package term

// Event is anything the terminal tells the program: input, size, colours, and replies to queries.
type Event interface{ event() }

// Mods are the modifier keys held during a key, mouse or wheel event.
type Mods struct {
	Shift, Alt, Ctrl, Super, Hyper, Meta, CapsLock, NumLock bool
}

// KeyKind says whether a key went down, repeated, or came up. Releases and repeats arrive only
// when the terminal speaks the kitty keyboard protocol with event types turned on.
type KeyKind uint8

const (
	KeyPress KeyKind = iota
	KeyRepeat
	KeyRelease
)

func (k KeyKind) String() string {
	switch k {
	case KeyRepeat:
		return "repeat"
	case KeyRelease:
		return "release"
	}
	return "press"
}

// KeyEvent is one key. Key is PixelGUI's key name: the unshifted character for printable keys
// ("a", "1", "/"), or a name such as "enter", "escape", "up", "f5", "pagedown", "leftshift".
// Text is what the key types, empty for keys that type nothing (and for releases).
type KeyEvent struct {
	Key     string
	Code    rune // kitty key code: the unicode codepoint, or the kitty functional-key number
	Shifted rune // kitty alternate key: the shifted codepoint, when reported
	Base    rune // kitty alternate key: the key on a US layout, when reported
	Kind    KeyKind
	Text    string
	Mods    Mods
}

// MouseKind is what the pointer did.
type MouseKind uint8

const (
	MouseDown MouseKind = iota
	MouseUp
	MouseMove
)

func (k MouseKind) String() string {
	switch k {
	case MouseUp:
		return "up"
	case MouseMove:
		return "move"
	}
	return "down"
}

// MouseButton is the button involved in a mouse event, or held during a move.
type MouseButton uint8

const (
	ButtonNone MouseButton = iota
	ButtonLeft
	ButtonMiddle
	ButtonRight
	ButtonBack
	ButtonForward
)

func (b MouseButton) String() string {
	return [...]string{"none", "left", "middle", "right", "back", "forward"}[b]
}

// MouseEvent is a pointer press, release or motion. X and Y are pixels from the pane's top left
// (0-based); with a terminal that reports only cells they are the centre of the cell. Col and Row
// are the 0-based cell.
type MouseEvent struct {
	Kind     MouseKind
	Button   MouseButton
	X, Y     int
	Col, Row int
	Mods     Mods
}

// WheelEvent is a scroll. Deltas are in pixels, positive to the right and down, one notch being
// a cell height (as PixelGUI reports it). Precise is set for trackpad-style deltas.
type WheelEvent struct {
	X, Y           int
	DeltaX, DeltaY float64
	Precise        bool
	Mods           Mods
}

// FocusEvent reports the pane gaining or losing focus (mode 1004).
type FocusEvent struct{ Focused bool }

// PasteEvent carries bracketed-paste text (mode 2004).
type PasteEvent struct{ Text string }

// ResizeEvent is the pane's size in cells and pixels.
type ResizeEvent struct {
	Cols, Rows            int
	Width, Height         int // pixels, 0 if the terminal doesn't say
	CellWidth, CellHeight int
}

// ColorSchemeEvent is the terminal's report that its colours changed (mode 2031). Colours are
// re-queried after it, and a ColorsEvent follows.
type ColorSchemeEvent struct{ Dark bool }

// ColorsEvent carries the terminal's default foreground, background and 16-colour palette.
type ColorsEvent struct{ Colors Colors }

// ClipboardEvent is the terminal's answer to RequestClipboard (OSC 52).
type ClipboardEvent struct{ Text string }

// UnknownEvent holds bytes the parser didn't understand, so nothing is silently dropped.
type UnknownEvent struct{ Bytes []byte }

// Replies to queries. Most are consumed by probing; they are events so the parser stays simple.

// GraphicsReply is a kitty graphics protocol answer: "OK" or an error such as "ENOENT:...".
type GraphicsReply struct {
	ID, Number, Placement, Frame int
	Message                      string
}

// OK reports whether the reply is a success.
func (g GraphicsReply) OK() bool { return g.Message == "OK" }

// ModeReport answers DECRQM: Value 0 not recognised, 1 set, 2 reset, 3 permanently set, 4
// permanently reset.
type ModeReport struct {
	Mode, Value int
	Private     bool
}

// KeyboardFlagsReport answers CSI ? u with the active kitty keyboard flags.
type KeyboardFlagsReport struct{ Flags int }

// DeviceAttributes answers DA1 (CSI c).
type DeviceAttributes struct{ Params []int }

// VersionReport answers XTVERSION (CSI > 0 q), e.g. "rex 1.0.1".
type VersionReport struct{ Version string }

// ColorReply answers OSC 4/10/11/12. Index is the palette index, or ColorForeground,
// ColorBackground, ColorCursor.
type ColorReply struct {
	Index int
	Color RGBA
}

const (
	ColorForeground = -1
	ColorBackground = -2
	ColorCursor     = -3
)

// WindowReport answers CSI 14t (Kind 4, pixels), 16t (Kind 6, cell pixels), 18t (Kind 8, cells),
// and is the in-band resize report of mode 2048 (Kind 48: rows, cols, height px, width px).
type WindowReport struct {
	Kind   int
	Params []int
}

func (KeyEvent) event()            {}
func (MouseEvent) event()          {}
func (WheelEvent) event()          {}
func (FocusEvent) event()          {}
func (PasteEvent) event()          {}
func (ResizeEvent) event()         {}
func (ColorSchemeEvent) event()    {}
func (ColorsEvent) event()         {}
func (ClipboardEvent) event()      {}
func (UnknownEvent) event()        {}
func (GraphicsReply) event()       {}
func (ModeReport) event()          {}
func (KeyboardFlagsReport) event() {}
func (DeviceAttributes) event()    {}
func (VersionReport) event()       {}
func (ColorReply) event()          {}
func (WindowReport) event()        {}
