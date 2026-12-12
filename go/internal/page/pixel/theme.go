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
