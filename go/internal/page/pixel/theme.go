package pixel

import (
	"fmt"

	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// Theme is the terminal theme the page gets through window.pixel.theme() and the "pixel:theme"
// channel (ViewRegistry.theme), and the TerminalTheme of src/shared/prFrame.ts.
type Theme struct {
	Background [3]int      `json:"background"`
	Foreground [3]int      `json:"foreground"`
	ANSI       [16]*[3]int `json:"ansi"`
}

func rgb(c *term.RGBA) *[3]int {
	if c == nil {
		return nil
	}
	return &[3]int{int(c[0]), int(c[1]), int(c[2])}
}

// ThemeOf is ViewRegistry.theme (and main/theme.ts themeFromEngineColors): nil until the
// terminal has reported both its background and foreground.
func ThemeOf(c term.Colors) *Theme {
	if c.Background == nil || c.Foreground == nil {
		return nil
	}
	t := &Theme{Background: *rgb(c.Background), Foreground: *rgb(c.Foreground)}
	for i, p := range c.Palette {
		t.ANSI[i] = rgb(p)
	}
	return t
}

// Background is ViewRegistry.background: the terminal background as #rrggbb, or PixelGUI's
// fallback grey.
func Background(c term.Colors) string {
	r, g, b := 30, 32, 38
	if c.Background != nil {
		r, g, b = int(c.Background[0]), int(c.Background[1]), int(c.Background[2])
	}
	return fmt.Sprintf("#%02x%02x%02x", r, g, b)
}

// Dark is PageHost.emulateColorScheme's test of a #rrggbb background: prefers-color-scheme is
// dark when its luminance is under 128.
func Dark(hex string) bool {
	var r, g, b int
	if _, err := fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return false
	}
	return 0.2126*float64(r)+0.7152*float64(g)+0.0722*float64(b) < 128
}

// ARGB packs a theme background as an opaque ARGB colour (the browser's background, page.ts
// browserWindowOptions.backgroundColor).
func (t *Theme) ARGB() uint32 {
	return 0xff000000 | uint32(t.Background[0])<<16 | uint32(t.Background[1])<<8 | uint32(t.Background[2])
}

// RGB is a colour channel triple.
type RGB [3]int

// CSS writes the colour as rgb(r g b).
func (c RGB) CSS() string { return fmt.Sprintf("rgb(%d %d %d)", c[0], c[1], c[2]) }

// EngineTheme is PixelGUI's makeTheme (theme.js): the colours its own widgets, such as the
// context menu, are drawn in.
type EngineTheme struct {
	Bg, Fg, Accent, Muted, Disabled, Field, FieldBorder, Hover, HoverStrong, Hairline, Selection RGB
}

func mix(base, toward RGB, t float64) RGB {
	ch := func(b, w int) int { return int(roundJS(float64(b) + float64(w-b)*t)) }
	return RGB{ch(base[0], toward[0]), ch(base[1], toward[1]), ch(base[2], toward[2])}
}

func roundJS(v float64) float64 {
	f := float64(int64(v))
	if v-f >= 0.5 {
		return f + 1
	}
	return f
}

// MakeTheme is theme.js makeTheme for the terminal's colours.
func MakeTheme(c term.Colors) EngineTheme {
	pick := func(col *term.RGBA, fallback RGB) RGB {
		if col == nil {
			return fallback
		}
		return RGB{int(col[0]), int(col[1]), int(col[2])}
	}
	bg := pick(c.Background, RGB{30, 32, 38})
	fg := pick(c.Foreground, RGB{235, 237, 242})
	accent := RGB{93, 156, 255}
	if c.Palette[12] != nil {
		accent = pick(c.Palette[12], accent)
	} else if c.Palette[4] != nil {
		accent = pick(c.Palette[4], accent)
	}
	return EngineTheme{
		Bg: bg, Fg: fg, Accent: accent,
		Muted: mix(fg, bg, 0.35), Disabled: mix(fg, bg, 0.7),
		Field: mix(bg, fg, 0.06), FieldBorder: mix(bg, fg, 0.16),
		Hover: mix(bg, fg, 0.12), HoverStrong: mix(bg, fg, 0.26),
		Hairline: mix(bg, fg, 0.12), Selection: mix(bg, accent, 0.35),
	}
}
