package pixel

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// keyInfo is what Chromium gets for a key: the DOM key (unshifted and shifted), the DOM code and
// the Windows virtual key code.
type keyInfo struct {
	key, shiftedKey string
	code            string
	vk              int
	location        int // 1 left, 2 right (modifier keys)
}

// electronNamed are the key names Electron's sendInputEvent understands (KeyboardCodeFromStr),
// keyed by the names PixelGUI's electronKey produces.
var electronNamed = map[string]keyInfo{
	"return":             {key: "Enter", code: "Enter", vk: 13},
	"backspace":          {key: "Backspace", code: "Backspace", vk: 8},
	"delete":             {key: "Delete", code: "Delete", vk: 46},
	"escape":             {key: "Escape", code: "Escape", vk: 27},
	"tab":                {key: "Tab", code: "Tab", vk: 9},
	"up":                 {key: "ArrowUp", code: "ArrowUp", vk: 38},
	"down":               {key: "ArrowDown", code: "ArrowDown", vk: 40},
	"left":               {key: "ArrowLeft", code: "ArrowLeft", vk: 37},
	"right":              {key: "ArrowRight", code: "ArrowRight", vk: 39},
	"home":               {key: "Home", code: "Home", vk: 36},
	"end":                {key: "End", code: "End", vk: 35},
	"insert":             {key: "Insert", code: "Insert", vk: 45},
	"pageup":             {key: "PageUp", code: "PageUp", vk: 33},
	"pagedown":           {key: "PageDown", code: "PageDown", vk: 34},
	"shift":              {key: "Shift", code: "ShiftLeft", vk: 16},
	"control":            {key: "Control", code: "ControlLeft", vk: 17},
	"alt":                {key: "Alt", code: "AltLeft", vk: 18},
	"meta":               {key: "Meta", code: "MetaLeft", vk: 91},
	"capslock":           {key: "CapsLock", code: "CapsLock", vk: 20},
	"numlock":            {key: "NumLock", code: "NumLock", vk: 144},
	"scrolllock":         {key: "ScrollLock", code: "ScrollLock", vk: 145},
	"printscreen":        {key: "PrintScreen", code: "PrintScreen", vk: 44},
	"pause":              {key: "Pause", code: "Pause", vk: 19},
	"volumeup":           {key: "AudioVolumeUp", code: "AudioVolumeUp", vk: 175},
	"volumedown":         {key: "AudioVolumeDown", code: "AudioVolumeDown", vk: 174},
	"volumemute":         {key: "AudioVolumeMute", code: "AudioVolumeMute", vk: 173},
	"mediaplaypause":     {key: "MediaPlayPause", code: "MediaPlayPause", vk: 179},
	"mediastop":          {key: "MediaStop", code: "MediaStop", vk: 178},
	"mediatracknext":     {key: "MediaTrackNext", code: "MediaTrackNext", vk: 176},
	"mediatrackprevious": {key: "MediaTrackPrevious", code: "MediaTrackPrevious", vk: 177},
	" ":                  {key: " ", code: "Space", vk: 32},
}

// usPunctuation is the US layout's punctuation keys: unshifted, shifted, code, VK.
var usPunctuation = []struct {
	plain, shifted rune
	code           string
	vk             int
}{
	{';', ':', "Semicolon", 186}, {'=', '+', "Equal", 187}, {',', '<', "Comma", 188},
	{'-', '_', "Minus", 189}, {'.', '>', "Period", 190}, {'/', '?', "Slash", 191},
	{'`', '~', "Backquote", 192}, {'[', '{', "BracketLeft", 219}, {'\\', '|', "Backslash", 220},
	{']', '}', "BracketRight", 221}, {'\'', '"', "Quote", 222},
}

const shiftedDigits = ")!@#$%^&*("

// lookupKey resolves an Electron keyCode string as Electron does: named keys, function keys,
// and single characters on a US layout. shifted reports that the character itself implies shift
// ("A", "?"). ok is false for keys Chromium can't name (VKEY_UNKNOWN).
func lookupKey(keyCode string) (info keyInfo, shifted bool, ok bool) {
	if info, ok := electronNamed[keyCode]; ok {
		if info.shiftedKey == "" {
			info.shiftedKey = info.key
		}
		return info, false, true
	}
	if len(keyCode) >= 2 && keyCode[0] == 'f' {
		if n, err := strconv.Atoi(keyCode[1:]); err == nil && n >= 1 && n <= 24 {
			name := "F" + strconv.Itoa(n)
			return keyInfo{key: name, shiftedKey: name, code: name, vk: 111 + n}, false, true
		}
	}
	r, size := utf8.DecodeRuneInString(keyCode)
	if size != len(keyCode) || r == utf8.RuneError {
		return keyInfo{}, false, false
	}
	switch {
	case r >= 'a' && r <= 'z':
		up := strings.ToUpper(string(r))
		return keyInfo{key: string(r), shiftedKey: up, code: "Key" + up, vk: int(r - 'a' + 'A')}, false, true
	case r >= 'A' && r <= 'Z':
		return keyInfo{key: strings.ToLower(string(r)), shiftedKey: string(r), code: "Key" + string(r), vk: int(r)}, true, true
	case r >= '0' && r <= '9':
		d := int(r - '0')
		return keyInfo{key: string(r), shiftedKey: string(shiftedDigits[d]), code: "Digit" + string(r), vk: int(r)}, false, true
	}
	if i := strings.IndexRune(shiftedDigits, r); i >= 0 {
		d := string(rune('0' + i))
		return keyInfo{key: d, shiftedKey: string(r), code: "Digit" + d, vk: '0' + i}, true, true
	}
	for _, p := range usPunctuation {
		if r == p.plain || r == p.shifted {
			return keyInfo{key: string(p.plain), shiftedKey: string(p.shifted), code: p.code, vk: p.vk}, r == p.shifted, true
		}
	}
	return keyInfo{}, false, false
}

// electronKey is web/input.js electronKey: PixelGUI's key names to Electron keyCode strings. ""
// means "unknown" (no key code; the text, if any, is inserted).
func electronKey(key string) string {
	switch key {
	case "unknown":
		return ""
	case "enter":
		return "return"
	case "leftshift", "rightshift":
		return "shift"
	case "leftcontrol", "rightcontrol":
		return "control"
	case "leftalt", "rightalt":
		return "alt"
	case "leftsuper", "rightsuper":
		return "meta"
	}
	return key
}

// editingKeyInfo is web/input.js EDITING_KEY_INFO.
var editingKeyInfo = map[string]keyInfo{
	"backspace": {key: "Backspace", code: "Backspace", vk: 8},
	"left":      {key: "ArrowLeft", code: "ArrowLeft", vk: 37},
	"right":     {key: "ArrowRight", code: "ArrowRight", vk: 39},
	"up":        {key: "ArrowUp", code: "ArrowUp", vk: 38},
	"down":      {key: "ArrowDown", code: "ArrowDown", vk: 40},
	"a":         {key: "a", code: "KeyA", vk: 65},
	"b":         {key: "b", code: "KeyB", vk: 66},
	"c":         {key: "c", code: "KeyC", vk: 67},
	"d":         {key: "d", code: "KeyD", vk: 68},
	"e":         {key: "e", code: "KeyE", vk: 69},
	"f":         {key: "f", code: "KeyF", vk: 70},
	"k":         {key: "k", code: "KeyK", vk: 75},
	"u":         {key: "u", code: "KeyU", vk: 85},
	"w":         {key: "w", code: "KeyW", vk: 87},
	"x":         {key: "x", code: "KeyX", vk: 88},
	"z":         {key: "z", code: "KeyZ", vk: 90},
}
