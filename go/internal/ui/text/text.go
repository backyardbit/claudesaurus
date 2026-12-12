//go:build skia && darwin

// Package text lays out the spike's Latin runs and isolated emoji.
package text

import (
	"image"
	"math"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/skia"
)

type Run struct {
	Text                string
	Bold, Italic, Emoji bool
}

type Line struct {
	ID, Family   string
	Size, Weight int
	Runs         []Run
}

func round(x float32) float32 { return float32(math.Round(float64(x))) }
func unit(x float32) float32  { return float32(int(x*64)) / 64 }

func (l Line) Draw(dst *image.RGBA, dir string, i int, zoom float32, gray byte) {
	// Full Chromium uses device units throughout layout on a forced 2x screen.
	scale := 2 * zoom
	size := float32(int(float32(l.Size)*scale*100)) / 100
	prefix := dir + "/" + l.Family + "-latin-wght-"
	path := prefix + "normal.ttf"
	_, diff := skia.Run(nil, path, "", size, l.Weight, 0, 0, 0)
	start := unit(12 * scale)
	x := start
	height := unit(28 * scale)
	top := unit(float32(i*60) * scale)
	// Round the line top, then add ascent plus floored half-leading.
	baseline := float32(math.Floor(float64(height+diff) / 2))
	add := func(p, s string, w int) {
		a, _ := skia.Run(dst, p, s, size, w, x, round(top)+baseline, gray)
		x += float32(math.Ceil(float64(a*64))) / 64
	}
	if len(l.Runs) == 1 {
		// Only plain Latin paragraphs wrap in these fixtures.
		line := ""
		for _, word := range strings.Fields(l.Runs[0].Text) {
			next := strings.TrimSpace(line + " " + word)
			width, _ := skia.Run(nil, path, next, size, l.Weight, 0, 0, 0)
			if line != "" && width > unit(360*scale) {
				add(path, line, l.Weight)
				line = word
				x = start
				top += height
			} else {
				line = next
			}
		}
		add(path, line, l.Weight)
		return
	}
	for _, run := range l.Runs {
		p, w := path, l.Weight
		if run.Italic {
			p = prefix + "italic.ttf"
		}
		if run.Emoji {
			p = ""
		}
		if run.Bold {
			w = 700
		}
		add(p, run.Text, w)
	}
}
