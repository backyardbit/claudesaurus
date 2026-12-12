package term

import "strconv"

// Kitty keyboard protocol flags (https://sw.kovidgoyal.net/kitty/keyboard-protocol/).
const (
	KittyDisambiguate   = 1
	KittyEventTypes     = 2
	KittyAlternateKeys  = 4
	KittyAllKeysAsCodes = 8
	KittyAssociatedText = 16
)

// PixelGUI pushes flags 1 without key event types, and 27 (1|2|8|16) with them, which is what
// Claudesaurus asks for.
const (
	kittyFlagsBasic      = KittyDisambiguate
	kittyFlagsEventTypes = KittyDisambiguate | KittyEventTypes | KittyAllKeysAsCodes | KittyAssociatedText
)

// kittyNames maps the kitty protocol's key codes to PixelGUI's key names. Codes above 57343 are
// kitty's private-use functional keys.
var kittyNames = map[rune]string{
	9: "tab", 13: "enter", 27: "escape", 127: "backspace",
	57358: "capslock", 57359: "scrolllock", 57360: "numlock", 57361: "printscreen", 57362: "pause",
	57363: "menu",
	57399: "kp0", 57400: "kp1", 57401: "kp2", 57402: "kp3", 57403: "kp4", 57404: "kp5",
	57405: "kp6", 57406: "kp7", 57407: "kp8", 57408: "kp9", 57409: "kpdecimal", 57410: "kpdivide",
	57411: "kpmultiply", 57412: "kpsubtract", 57413: "kpadd", 57414: "kpenter", 57415: "kpequal",
	57416: "kpseparator", 57417: "kpleft", 57418: "kpright", 57419: "kpup", 57420: "kpdown",
	57421: "kppageup", 57422: "kppagedown", 57423: "kphome", 57424: "kpend", 57425: "kpinsert",
	57426: "kpdelete", 57427: "kpbegin",
	57428: "mediaplay", 57429: "mediapause", 57430: "mediaplaypause", 57431: "mediareverse",
	57432: "mediastop", 57433: "mediafastforward", 57434: "mediarewind", 57435: "mediatracknext",
	57436: "mediatrackprevious", 57437: "mediarecord", 57438: "volumedown", 57439: "volumeup",
	57440: "volumemute",
	57441: "leftshift", 57442: "leftcontrol", 57443: "leftalt", 57444: "leftsuper",
	57445: "lefthyper", 57446: "leftmeta", 57447: "rightshift", 57448: "rightcontrol",
	57449: "rightalt", 57450: "rightsuper", 57451: "righthyper", 57452: "rightmeta",
	57453: "isolevel3shift", 57454: "isolevel5shift",
}

// tildeKeys maps CSI number ~ to key names (legacy xterm numbers, which kitty keeps).
var tildeKeys = map[int]string{
	2: "insert", 3: "delete", 5: "pageup", 6: "pagedown", 7: "home", 8: "end",
	11: "f1", 12: "f2", 13: "f3", 14: "f4", 15: "f5", 17: "f6", 18: "f7", 19: "f8", 20: "f9",
	21: "f10", 23: "f11", 24: "f12", 25: "f13", 26: "f14", 28: "f15", 29: "f16", 31: "f17",
	32: "f18", 33: "f19", 34: "f20", 57427: "kpbegin",
}

// letterKeys maps the final byte of CSI 1;mods X and SS3 X to key names.
var letterKeys = map[byte]string{
	'A': "up", 'B': "down", 'C': "right", 'D': "left", 'E': "kpbegin", 'F': "end", 'H': "home",
	'P': "f1", 'Q': "f2", 'R': "f3", 'S': "f4",
}

// keyName names a kitty key code.
func keyName(code rune) string {
	if name, ok := kittyNames[code]; ok {
		return name
	}
	if code >= 57376 && code <= 57398 {
		return "f" + strconv.Itoa(int(code-57376+13))
	}
	if code >= 0xE000 && code <= 0xF8FF {
		return "unknown"
	}
	if code >= 'A' && code <= 'Z' {
		code += 'a' - 'A'
	}
	return string(code)
}

// printable reports whether a key code types its own character.
func printable(code rune) bool {
	return code >= 32 && code != 127 && !(code >= 0xE000 && code <= 0xF8FF)
}

// decodeMods turns the protocol's modifier parameter (1 + bits) into Mods.
func decodeMods(param int) Mods {
	if param < 1 {
		param = 1
	}
	bits := param - 1
	return Mods{
		Shift:    bits&1 != 0,
		Alt:      bits&2 != 0,
		Ctrl:     bits&4 != 0,
		Super:    bits&8 != 0,
		Hyper:    bits&16 != 0,
		Meta:     bits&32 != 0,
		CapsLock: bits&64 != 0,
		NumLock:  bits&128 != 0,
	}
}
