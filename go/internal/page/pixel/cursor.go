package pixel

// cefCursorNames are Chromium's cursor types in cef_cursor_type_t order, by the names Electron's
// "cursor-changed" event uses.
var cefCursorNames = []string{
	"pointer", "crosshair", "hand", "text", "wait", "help", "e-resize", "n-resize", "ne-resize",
	"nw-resize", "s-resize", "se-resize", "sw-resize", "w-resize", "ns-resize", "ew-resize",
	"nesw-resize", "nwse-resize", "col-resize", "row-resize", "m-panning", "e-panning",
	"n-panning", "ne-panning", "nw-panning", "s-panning", "se-panning", "sw-panning",
	"w-panning", "move", "vertical-text", "cell", "context-menu", "alias", "progress", "nodrop",
	"copy", "none", "not-allowed", "zoom-in", "zoom-out", "grab", "grabbing",
	"middle-panning-vertical", "middle-panning-horizontal", "custom", "dnd-none", "dnd-move",
	"dnd-copy", "dnd-link",
}

// CursorName is the Electron name of a CEF cursor type.
func CursorName(cefType int) string {
	if cefType < 0 || cefType >= len(cefCursorNames) {
		return "default"
	}
	return cefCursorNames[cefType]
}

var cssCursors = map[string]bool{
	"default": true, "crosshair": true, "text": true, "wait": true, "help": true, "progress": true,
	"cell": true, "vertical-text": true, "context-menu": true, "alias": true, "copy": true,
	"move": true, "no-drop": true, "not-allowed": true, "grab": true, "grabbing": true,
	"zoom-in": true, "zoom-out": true, "e-resize": true, "n-resize": true, "ne-resize": true,
	"nw-resize": true, "s-resize": true, "se-resize": true, "sw-resize": true, "w-resize": true,
	"ns-resize": true, "ew-resize": true, "nesw-resize": true, "nwse-resize": true,
}

// CursorShape is web/cursor.js cursorShapeFor: an Electron cursor name to the CSS name the
// terminal's pointer-shape protocol (OSC 22) takes.
func CursorShape(name string) string {
	switch {
	case name == "hand":
		return "pointer" // Chromium's "pointer" is the arrow; CSS pointer is its "hand"
	case cssCursors[name]:
		return name
	case name == "col-resize":
		return "ew-resize"
	case name == "row-resize":
		return "ns-resize"
	case name == "nodrop":
		return "no-drop"
	case len(name) > 8 && name[len(name)-8:] == "-panning":
		return "all-scroll"
	}
	return "default"
}
