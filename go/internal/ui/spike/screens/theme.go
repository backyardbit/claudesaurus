//go:build skia && darwin

// Package screens builds the spike's two golden states as retained trees: the DOM the React
// components render, with styles.css transcribed rule by rule (each rule names its selector).
package screens

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/layout"
)

// Theme is :root's custom properties (styles.css, surfaces.css), light scheme.
type Theme struct {
	Bg, Fg, Red, Green, Yellow, Blue, Claude css.Color
	Accent, Muted, Faint, Line, Hover, Well  css.Color
	Mine, MineFg                             css.Color
}

func Light() Theme {
	t := Theme{
		Bg: css.Hex("#fafafa"), Fg: css.Hex("#1f2328"),
		Red: css.Hex("#cf222e"), Green: css.Hex("#1a7f37"), Yellow: css.Hex("#9a6700"), Blue: css.Hex("#0969da"),
		Claude: css.Hex("#d97757"),
	}
	t.Accent = t.Claude
	t.Muted = css.Mix(t.Fg, 0.62, t.Bg)
	t.Faint = css.Mix(t.Fg, 0.40, t.Bg)
	t.Line = css.Mix(t.Fg, 0.17, t.Bg)
	t.Hover = css.Mix(t.Fg, 0.09, t.Bg)
	t.Well = css.Mix(t.Fg, 0.05, t.Bg)
	t.Mine = css.Mix(t.Claude, 0.24, t.Bg)
	t.MineFg = t.Fg
	return t
}

// Fonts are the two bundled families.
type Fonts struct{ Sans, Mono *layout.Face }
