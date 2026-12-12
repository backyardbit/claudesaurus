package state

import (
	"cmp"
	"strings"
)

// Glyph indices and colors from src/shared/projectIcons.ts.
var glyphs = map[string]rune{"Projects": 57545,
	"Folder":        57458,
	"Code":          57416,
	"Database":      57436,
	"HandHeart":     57478,
	"Beaker":        57371,
	"Wrench":        57613,
	"Activity":      57344,
	"Chart":         57391,
	"Team":          57586,
	"Users":         57606,
	"Book":          57373,
	"Box":           57376,
	"Note":          57523,
	"File":          57452,
	"Lightbulb":     57495,
	"Palette":       57528,
	"Star":          57575,
	"Flag":          57457,
	"Home":          57482,
	"Sun":           57582,
	"Clock":         57411,
	"Calendar":      57380,
	"Scroll":        57554,
	"Moon":          57520,
	"MoonStars":     57522,
	"SunHorizon":    57584,
	"Owl":           57527,
	"Atom":          57368,
	"DNA":           57435,
	"Orbit":         57618,
	"Globe":         57474,
	"Cloud":         57412,
	"Hammer":        57637,
	"Key":           57489,
	"Lock":          57505,
	"Camera":        57381,
	"Microphone":    57515,
	"CoffeeCup":     57420,
	"Gift":          57463,
	"Ghost":         57461,
	"GraduationCap": 57475,
	"Library":       57494,
	"Spreadsheet":   57574,
	"Slides":        57570,
	"Checklist":     57407,
	"Clipboard":     57409,
	"Image":         57484,
	"Bookmark":      57623,
	"Bank":          57644,
	"Signpost":      57568,
	"MapPin":        57510,
	"Mailbox":       57509,
	"Heart":         57639,
	"Lightning":     57496,
	"Shapes":        57559,
	"Goal":          57645,
	"Scale":         57640,
	"Eye":           57449,
	"Binoculars":    57372,
	"Bullhorn":      57378,
	"PaperPlane":    57530,
	"ChartLine":     57392,
	"Timer":         57597}
var colors = map[string]string{"red": "#d4574a",
	"orange":  "#d97757",
	"yellow":  "#b98a1d",
	"green":   "#5a9148",
	"aqua":    "#2f9486",
	"blue":    "#5f84d8",
	"violet":  "#8e74cc",
	"magenta": "#c9638f"}

func ProjectLogo(icon, color string, loaded bool) (rune, string) {
	var glyph rune
	if loaded {
		glyph = glyphs[cmp.Or(icon, "Projects")]
	}
	return glyph, cmp.Or(colors[color], "var(--muted)")
}

type Logo struct {
	Asset, Initial string
	Mask           bool
}

var logoSuffix = rx(`-(?:acp|build|code)$`)

func AgentLogo(id, name string) Logo {
	asset := logoSuffix.ReplaceAllString(id, "")
	switch asset {
	case "grok", "cursor", "opencode", "pi":
		return Logo{Asset: asset, Mask: true}
	case "claude", "antigravity", "codex", "kiro", "muse":
		return Logo{Asset: asset}
	}
	for _, r := range name {
		return Logo{Initial: strings.ToUpper(string(r))}
	}
	return Logo{}
}
