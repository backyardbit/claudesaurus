package pixel

import (
	"math"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// MouseButton is a browser mouse button.
type MouseButton int

const (
	ButtonLeft MouseButton = iota
	ButtonMiddle
	ButtonRight
)

// Event flags, as Chromium (and CEF's cef_event_flags_t) number them.
const (
	FlagShift        = 1 << 1
	FlagControl      = 1 << 2
	FlagAlt          = 1 << 3
	FlagLeftButton   = 1 << 4
	FlagMiddleButton = 1 << 5
	FlagRightButton  = 1 << 6
	FlagCommand      = 1 << 7
)

// Mouse is a pointer event for the page, in CSS pixels (Electron sendInputEvent mouseDown,
// mouseUp, mouseMove).
type Mouse struct {
	Kind       term.MouseKind
	X, Y       int
	Button     MouseButton
	HasButton  bool
	ClickCount int
	Flags      int
}

// Wheel is an Electron mouseWheel input event.
type Wheel struct {
	X, Y                     int
	DeltaX, DeltaY           float64 // DIPs, positive scrolls left/up (Chromium's wheel sign)
	WheelTicksX, WheelTicksY float64
	Precise                  bool
	Flags                    int
}

// Key is a DevTools protocol Input.dispatchKeyEvent: what PixelGUI sends with sendInputEvent
// (which Electron turns into the same NativeWebKeyboardEvent) and over CDP.
type Key struct {
	Type                  string   `json:"type"` // rawKeyDown, keyUp, char
	Modifiers             int      `json:"modifiers,omitempty"`
	Text                  string   `json:"text,omitempty"`
	UnmodifiedText        string   `json:"unmodifiedText,omitempty"`
	Key                   string   `json:"key,omitempty"`
	Code                  string   `json:"code,omitempty"`
	WindowsVirtualKeyCode int      `json:"windowsVirtualKeyCode,omitempty"`
	NativeVirtualKeyCode  int      `json:"nativeVirtualKeyCode,omitempty"`
	AutoRepeat            bool     `json:"autoRepeat,omitempty"`
	Location              int      `json:"location,omitempty"`
	Commands              []string `json:"commands,omitempty"`
}

// CDP modifier bits.
const (
	cdpAlt   = 1
	cdpCtrl  = 2
	cdpMeta  = 4
	cdpShift = 8
)

// Target is the browser end of PageInput.
type Target interface {
	// Scale is the layout's device scale (pane pixels per CSS pixel).
	Scale() float64
	// Focus focuses the page if it isn't (PageHost.focusContent).
	Focus()
	Mouse(Mouse)
	Wheel(Wheel)
	Key(Key)
	InsertText(text string)
	// WritePasteboard and ReadPasteboard are Electron's clipboard.writeText / readText.
	WritePasteboard(text string)
	ReadPasteboard() string
}

// WheelDetentPx is one wheel notch on macOS (web/input.js WHEEL_DETENT_PX).
const WheelDetentPx = 40

// Input is web/input.js PageInput: it turns the terminal's pointer, wheel and key events into
// browser input, as PixelGUI does for an Electron page.
type Input struct {
	target Target
	now    func() time.Time

	lastX, lastY int
	pressed      map[MouseButton]bool
	click        struct {
		button MouseButton
		set    bool
		at     time.Time
		x, y   int
		count  int
	}
	activeClickCount int
	wheelRemX        float64
	wheelRemY        float64
	sentKeys         map[string]bool
	superHeld        bool
}

// NewInput makes the input mapper for a target.
func NewInput(target Target) *Input {
	return &Input{
		target:           target,
		now:              time.Now,
		pressed:          map[MouseButton]bool{},
		sentKeys:         map[string]bool{},
		activeClickCount: 1,
	}
}

// ReleaseModifiers forgets a held super key (PageInput.releaseModifiers).
func (in *Input) ReleaseModifiers() { in.superHeld = false }

func (in *Input) rememberModifiers(e term.KeyEvent) {
	if e.Key == "leftsuper" || e.Key == "rightsuper" {
		in.superHeld = e.Kind != term.KeyRelease
	} else {
		in.superHeld = e.Mods.Super
	}
}

func flagsOf(m term.Mods) int {
	f := 0
	if m.Shift {
		f |= FlagShift
	}
	if m.Alt {
		f |= FlagAlt
	}
	if m.Ctrl {
		f |= FlagControl
	}
	if m.Super {
		f |= FlagCommand
	}
	return f
}

func (in *Input) pointerFlags(m term.Mods) int {
	if in.superHeld && !m.Super {
		m.Super = true
	}
	return flagsOf(m)
}

func buttonOf(b term.MouseButton) (MouseButton, bool) {
	switch b {
	case term.ButtonLeft:
		return ButtonLeft, true
	case term.ButtonMiddle:
		return ButtonMiddle, true
	case term.ButtonRight:
		return ButtonRight, true
	}
	return 0, false
}

// Pointer sends a mouse event; x and y are pane pixels relative to the page's box.
func (in *Input) Pointer(e term.MouseEvent) {
	in.target.Focus()
	scale := in.target.Scale()
	x := max(0, int(math.Round(float64(e.X)/scale)))
	y := max(0, int(math.Round(float64(e.Y)/scale)))
	in.lastX, in.lastY = x, y
	button, hasButton := buttonOf(e.Button)
	if e.Kind == term.MouseDown && hasButton {
		in.pressed[button] = true
		in.activeClickCount = in.nextClickCount(button, x, y)
	}
	if e.Kind == term.MouseUp && hasButton {
		delete(in.pressed, button)
	}
	flags := in.pointerFlags(e.Mods)
	for b := range in.pressed {
		flags |= []int{FlagLeftButton, FlagMiddleButton, FlagRightButton}[b]
	}
	count := in.activeClickCount
	if e.Kind != term.MouseDown && e.Kind != term.MouseUp {
		count = 0
	}
	in.target.Mouse(Mouse{Kind: e.Kind, X: x, Y: y, Button: button, HasButton: hasButton, ClickCount: count, Flags: flags})
}

func (in *Input) nextClickCount(button MouseButton, x, y int) int {
	now := in.now()
	close := abs(x-in.click.x) <= 4 && abs(y-in.click.y) <= 4
	count := 1
	if in.click.set && in.click.button == button && now.Sub(in.click.at) <= 500*time.Millisecond && close {
		count = min(in.click.count+1, 3)
	}
	in.click.button, in.click.set, in.click.at, in.click.x, in.click.y, in.click.count = button, true, now, x, y, count
	return count
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Wheel sends a scroll: notches of WheelDetentPx, or precise deltas scaled to CSS pixels, or a
// pinch for ctrl with precise deltas.
func (in *Input) Wheel(e term.WheelEvent) {
	in.target.Focus()
	if e.Mods.Ctrl && e.Precise {
		pinch := 1 - e.DeltaY/100
		if pinch <= 0 {
			return
		}
		ticks := -1.0
		if pinch > 1 {
			ticks = 1
		}
		in.target.Wheel(Wheel{X: in.lastX, Y: in.lastY, DeltaY: 100 * math.Log(pinch), WheelTicksY: ticks, Precise: true, Flags: FlagControl})
		return
	}
	if !e.Precise {
		tx, ty := -sign(e.DeltaX), -sign(e.DeltaY)
		if tx == 0 && ty == 0 {
			return
		}
		in.target.Wheel(Wheel{X: in.lastX, Y: in.lastY, DeltaX: tx * WheelDetentPx, DeltaY: ty * WheelDetentPx,
			WheelTicksX: tx, WheelTicksY: ty, Flags: in.pointerFlags(e.Mods)})
		return
	}
	scale := in.target.Scale()
	in.wheelRemX += -e.DeltaX / scale
	in.wheelRemY += -e.DeltaY / scale
	dx, dy := whole(in.wheelRemX), whole(in.wheelRemY)
	in.wheelRemX -= dx
	in.wheelRemY -= dy
	if dx == 0 && dy == 0 {
		return
	}
	in.target.Wheel(Wheel{X: in.lastX, Y: in.lastY, DeltaX: dx, DeltaY: dy, WheelTicksX: dx / 40, WheelTicksY: dy / 40,
		Precise: true, Flags: in.pointerFlags(e.Mods)})
}

func sign(v float64) float64 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

func whole(v float64) float64 {
	if v < 0 {
		return math.Ceil(v)
	}
	return math.Floor(v)
}

func cdpModifiers(m term.Mods) int {
	f := 0
	if m.Alt {
		f |= cdpAlt
	}
	if m.Ctrl {
		f |= cdpCtrl
	}
	if m.Super {
		f |= cdpMeta
	}
	if m.Shift {
		f |= cdpShift
	}
	return f
}

// Key sends a key, as PageInput.key: Enter and macOS editing shortcuts as DevTools key events
// with editing commands, other keys as a raw key down plus a char for printable text, and text
// with no key code inserted.
func (in *Input) Key(e term.KeyEvent) {
	in.rememberModifiers(e)
	if e.Key == "enter" {
		in.enter(e)
		return
	}
	if commands := EditingCommands(e); commands != nil {
		in.editing(e, commands)
		return
	}
	keyCode := electronKey(e.Key)
	if e.Kind == term.KeyRelease {
		if keyCode == "" || !in.sentKeys[e.Key] {
			return
		}
		delete(in.sentKeys, e.Key)
		in.target.Key(in.keyEvent("keyUp", e.Key, keyCode, e.Mods, false))
		return
	}
	in.target.Focus()
	if keyCode == "" {
		if e.Text != "" {
			in.target.InsertText(e.Text)
		}
		return
	}
	in.sentKeys[e.Key] = true
	down := in.keyEvent("rawKeyDown", e.Key, keyCode, e.Mods, e.Kind == term.KeyRepeat)
	in.target.Key(down)
	if e.Text != "" && !e.Mods.Ctrl && !e.Mods.Super && !e.Mods.Alt {
		char := down
		char.Type = "char"
		char.Text = e.Text
		char.UnmodifiedText = e.Text
		in.target.Key(char)
	}
}

// keyEvent is what Electron's sendInputEvent builds from {type, keyCode, modifiers}.
func (in *Input) keyEvent(kind, name, keyCode string, mods term.Mods, repeat bool) Key {
	info, shifted, ok := lookupKey(keyCode)
	modifiers := cdpModifiers(mods)
	if shifted {
		modifiers |= cdpShift
	}
	k := Key{Type: kind, Modifiers: modifiers, AutoRepeat: repeat}
	if !ok {
		k.Key = "Unidentified"
		return k
	}
	k.Key, k.Code, k.WindowsVirtualKeyCode = info.key, info.code, info.vk
	if modifiers&cdpShift != 0 && info.shiftedKey != "" {
		k.Key = info.shiftedKey
	}
	// PixelGUI adds Electron's "left"/"right" modifier for every key whose name starts so,
	// arrows included.
	switch {
	case strings.HasPrefix(name, "left"):
		k.Location = 1
	case strings.HasPrefix(name, "right"):
		k.Location = 2
	}
	if k.Location == 2 && name != "right" {
		k.Code = strings.Replace(k.Code, "Left", "Right", 1)
		if k.WindowsVirtualKeyCode == 91 {
			k.WindowsVirtualKeyCode = 92
		}
	}
	return k
}

func (in *Input) enter(e term.KeyEvent) {
	base := Key{Key: "Enter", Code: "Enter", WindowsVirtualKeyCode: 13, NativeVirtualKeyCode: 13, Modifiers: cdpModifiers(e.Mods)}
	if e.Kind == term.KeyRelease {
		base.Type = "keyUp"
		in.target.Key(base)
		return
	}
	in.target.Focus()
	down := base
	down.Type = "rawKeyDown"
	down.AutoRepeat = e.Kind == term.KeyRepeat
	in.target.Key(down)
	if !e.Mods.Ctrl && !e.Mods.Super && !e.Mods.Alt {
		char := base
		char.Type = "char"
		char.Text = "\r"
		in.target.Key(char)
	}
}

func (in *Input) editing(e term.KeyEvent, commands []string) {
	info, ok := editingKeyInfo[e.Key]
	if !ok {
		return
	}
	base := Key{Key: info.key, Code: info.code, WindowsVirtualKeyCode: info.vk, NativeVirtualKeyCode: info.vk, Modifiers: cdpModifiers(e.Mods)}
	if e.Kind == term.KeyRelease {
		base.Type = "keyUp"
		in.target.Key(base)
		return
	}
	in.target.Focus()
	base.Type = "rawKeyDown"
	base.AutoRepeat = e.Kind == term.KeyRepeat
	base.Commands = commands
	in.target.Key(base)
}

// Paste puts text on the pasteboard and pastes it, as PageInput.pasteText does on macOS.
func (in *Input) Paste(text string) {
	if in.target.ReadPasteboard() != text {
		in.target.WritePasteboard(text)
	}
	in.target.Focus()
	base := Key{Key: "v", Code: "KeyV", WindowsVirtualKeyCode: 86, NativeVirtualKeyCode: 86, Modifiers: cdpMeta}
	down := base
	down.Type = "rawKeyDown"
	down.Commands = []string{"Paste"}
	in.target.Key(down)
	up := base
	up.Type = "keyUp"
	in.target.Key(up)
}

// ReleaseKeys sends a key up for every key still down (PageInput.releaseKeys, on blur).
func (in *Input) ReleaseKeys() {
	for name := range in.sentKeys {
		keyCode := electronKey(name)
		if keyCode == "" {
			continue
		}
		in.target.Key(in.keyEvent("keyUp", name, keyCode, term.Mods{}, false))
	}
	clear(in.sentKeys)
}

// EditingCommands is web/input.js editingCommands (macOS text editing shortcuts).
func EditingCommands(e term.KeyEvent) []string {
	key, m := e.Key, e.Mods
	if m.Ctrl {
		if m.Super || m.Alt {
			return nil
		}
		sel := ""
		if m.Shift {
			sel = "AndModifySelection"
		}
		switch key {
		case "a":
			return []string{"moveToLeftEndOfLine" + sel}
		case "e":
			return []string{"moveToRightEndOfLine" + sel}
		case "b":
			return []string{"moveLeft" + sel}
		case "f":
			return []string{"moveRight" + sel}
		case "d":
			return []string{"deleteForward"}
		case "k":
			return []string{"deleteToEndOfLine"}
		case "w":
			return []string{"deleteWordBackward"}
		case "u":
			return []string{"deleteToBeginningOfLine"}
		}
		return nil
	}
	sel := ""
	if m.Shift {
		sel = "AndModifySelection"
	}
	switch {
	case key == "backspace":
		if m.Super {
			return []string{"deleteToBeginningOfLine"}
		}
		if m.Alt {
			return []string{"deleteWordBackward"}
		}
		return nil
	case key == "b" && m.Alt && !m.Super:
		return []string{"moveWordLeft" + sel}
	case key == "f" && m.Alt && !m.Super:
		return []string{"moveWordRight" + sel}
	case key == "left" || key == "right":
		end, word := "moveToRightEndOfLine", "moveWordRight"
		if key == "left" {
			end, word = "moveToLeftEndOfLine", "moveWordLeft"
		}
		if m.Super {
			return []string{end + sel}
		}
		if m.Alt {
			return []string{word + sel}
		}
		return nil
	case key == "up" || key == "down":
		edge := "moveToEndOfDocument"
		if key == "up" {
			edge = "moveToBeginningOfDocument"
		}
		if m.Super && !m.Alt {
			return []string{edge + sel}
		}
		return nil
	case m.Super && !m.Alt && !m.Shift && key == "a":
		return []string{"selectAll"}
	case m.Super && !m.Alt && key == "z":
		if m.Shift {
			return []string{"redo"}
		}
		return []string{"undo"}
	case m.Super && !m.Alt && !m.Shift && key == "c":
		return []string{"Copy"}
	case m.Super && !m.Alt && !m.Shift && key == "x":
		return []string{"Cut"}
	}
	return nil
}

// SelectionSnippet is the script PixelGUI runs to read the selection for cmd+c and cmd+x.
const SelectionSnippet = `(() => {
  const el = document.activeElement;
  try {
    if (el && "selectionStart" in el && el.selectionStart !== el.selectionEnd) {
      return el.value.slice(el.selectionStart, el.selectionEnd);
    }
  } catch {}
  return String(getSelection() ?? "");
})()`

// ClipboardHeld is ViewRegistry.clipboardHeld on macOS: cmd, or alt when the terminal has no
// kitty keyboard (so no super key).
func ClipboardHeld(e term.KeyEvent, kittyKeyboard bool) bool {
	return e.Mods.Super || (!kittyKeyboard && e.Mods.Alt)
}

// CopiesSelection reports whether a key press should copy the page's selection to the
// terminal clipboard (ViewRegistry.clipboardKeys: cmd+c, cmd+x).
func CopiesSelection(e term.KeyEvent, kittyKeyboard bool) bool {
	return e.Kind == term.KeyPress && ClipboardHeld(e, kittyKeyboard) && (e.Key == "c" || e.Key == "x")
}
