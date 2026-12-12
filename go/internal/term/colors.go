package term

import (
	"strconv"
	"strings"
)

// RGBA is an 8-bit colour.
type RGBA [4]uint8

// Colors are the terminal's default colours, as PixelGUI's TerminalColors: nil where the terminal
// didn't answer.
type Colors struct {
	Foreground *RGBA
	Background *RGBA
	Palette    [16]*RGBA
}

func (c *Colors) set(index int, color RGBA) {
	switch {
	case index == ColorForeground:
		c.Foreground = &color
	case index == ColorBackground:
		c.Background = &color
	case index >= 0 && index < 16:
		c.Palette[index] = &color
	}
}

// colorQuery asks for the foreground, background and the 16 palette colours.
func colorQuery() string {
	var b strings.Builder
	b.WriteString("\x1b]10;?\x1b\\\x1b]11;?\x1b\\")
	for i := range 16 {
		b.WriteString("\x1b]4;")
		b.WriteString(strconv.Itoa(i))
		b.WriteString(";?\x1b\\")
	}
	return b.String()
}

// parseColor reads an X11 colour spec as terminals report it: rgb:R/G/B with 1-4 hex digits per
// channel, rgba:R/G/B/A, or #RGB / #RRGGBB.
func parseColor(spec string) (RGBA, bool) {
	channel := func(s string) (uint8, bool) {
		if len(s) == 0 || len(s) > 4 {
			return 0, false
		}
		v, err := strconv.ParseUint(s, 16, 16)
		if err != nil {
			return 0, false
		}
		max := uint64(1)<<(4*len(s)) - 1
		return uint8((v*255 + max/2) / max), true
	}
	var parts []string
	switch {
	case strings.HasPrefix(spec, "rgb:"):
		parts = strings.Split(spec[4:], "/")
		if len(parts) != 3 {
			return RGBA{}, false
		}
	case strings.HasPrefix(spec, "rgba:"):
		parts = strings.Split(spec[5:], "/")
		if len(parts) != 4 {
			return RGBA{}, false
		}
	case strings.HasPrefix(spec, "#") && (len(spec) == 4 || len(spec) == 7 || len(spec) == 13):
		n := (len(spec) - 1) / 3
		parts = []string{spec[1 : 1+n], spec[1+n : 1+2*n], spec[1+2*n:]}
	default:
		return RGBA{}, false
	}
	out := RGBA{0, 0, 0, 255}
	for i, p := range parts {
		v, ok := channel(p)
		if !ok {
			return RGBA{}, false
		}
		out[i] = v
	}
	return out, true
}
