// Package pixel ports what PixelGUI (@zenbu-labs/pixel 0.3.3) does on the page's side, as plain
// Go that any page renderer can use: how big the page is in a pane and how far it is zoomed
// (scale.js, web/types.js, web/zoom.js, page.ts), how terminal input becomes browser input
// (web/input.js, registry.js), the terminal theme (registry.js, theme.js) and pointer shapes
// (web/cursor.js). Nothing here talks to a browser or a terminal.
package pixel

import "math"

// BasePxPerCellHeight is how PixelGUI's engine derives its base font size from the terminal's
// cell height: basePx = cellHeight / 1.32 (read from the engine in a Rex pane: a 16 px cell
// gives 12.1212 px).
const BasePxPerCellHeight = 1.32

// PageBasePx is the font size the chat page is designed at; page.ts zooms the page by
// basePx / displayScale / PageBasePx so its text matches the terminal's.
const PageBasePx = 13

// BasePx is the engine's base font size in pane pixels for a cell height.
func BasePx(cellHeight int) float64 {
	if cellHeight <= 0 {
		return 16
	}
	return float64(float32(float64(cellHeight) / BasePxPerCellHeight))
}

// PageZoom is the zoom factor page.ts sets once the page has loaded.
func PageZoom(basePx, displayScale float64) float64 {
	return basePx / displayScale / PageBasePx
}

// CSSSize is the page's viewport in CSS pixels for a box of width×height pane pixels
// (web/types.js cssSize).
func CSSSize(width, height int, scale float64) (int, int) {
	return max(1, int(math.Floor(float64(width)/scale))), max(1, int(math.Floor(float64(height)/scale)))
}

// SnapToCSSGrid is the box PixelGUI gives the page: the pane rounded down to whole CSS pixels
// (web/types.js snapToCssGrid).
func SnapToCSSGrid(width, height int, scale float64) (int, int) {
	w, h := CSSSize(width, height, scale)
	return int(math.Round(float64(w) * scale)), int(math.Round(float64(h) * scale))
}

// ZoomLevel converts a zoom factor to Chromium's zoom level, as Electron's setZoomFactor does.
func ZoomLevel(factor float64) float64 { return math.Log(factor) / math.Log(1.2) }

// ZoomFactor converts a Chromium zoom level back to a factor.
func ZoomFactor(level float64) float64 { return math.Pow(1.2, level) }

// ZoomPresets are the steps ctrl+= and ctrl+- move between (web/zoom.js).
var ZoomPresets = []float64{0.25, 0.33, 0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3, 4, 5}

// StepZoom is web/zoom.js stepZoom: direction 1 is the next larger preset, -1 the next
// smaller, 0 resets to 1.
func StepZoom(current float64, direction int) float64 {
	switch {
	case direction == 0:
		return 1
	case direction > 0:
		for _, p := range ZoomPresets {
			if p > current*1.001 {
				return p
			}
		}
		return ZoomPresets[len(ZoomPresets)-1]
	default:
		for i := len(ZoomPresets) - 1; i >= 0; i-- {
			if ZoomPresets[i] < current*0.999 {
				return ZoomPresets[i]
			}
		}
		return ZoomPresets[0]
	}
}

// ScaleZoom is web/zoom.js scaleZoom: the zoom multiplied by ratio, rounded to 3 places and
// kept within the presets' range.
func ScaleZoom(current, ratio float64) float64 {
	exact := current * ratio
	return min(ZoomPresets[len(ZoomPresets)-1], max(ZoomPresets[0], math.Round(exact*1000)/1000))
}

// CellZoomFollower is scale.js CellZoomFollower: when the terminal's font size changes (the
// base size changes and so does the number of rows), the page zooms by the same ratio.
type CellZoomFollower struct {
	seen   bool
	rows   int
	basePx float64
}

// Ratio takes the pane's new height and cell metrics and returns the zoom ratio to apply, if any.
func (c *CellZoomFollower) Ratio(height, cellHeight int, basePx float64) (float64, bool) {
	rows := 0
	if cellHeight > 0 {
		rows = int(math.Round(float64(height) / float64(cellHeight)))
	}
	prevSeen, prevRows, prevBase := c.seen, c.rows, c.basePx
	c.seen, c.rows, c.basePx = true, rows, basePx
	if !prevSeen || prevBase == 0 || prevRows == 0 || rows == 0 {
		return 0, false
	}
	ratio := basePx / prevBase
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 || math.Abs(ratio-1) < 0.01 {
		return 0, false
	}
	if rows == prevRows {
		return 0, false
	}
	return ratio, true
}

// Layout is where the page sits in the pane and at what scale, in pane pixels.
type Layout struct {
	X, Y, Width, Height int
	Scale               float64
}

// PageLayout is the page's box for a pane of width×height pixels: the whole pane, snapped to
// the CSS pixel grid (webview.js with no devtools open).
func PageLayout(width, height int, scale float64) Layout {
	w, h := SnapToCSSGrid(width, height, scale)
	return Layout{Width: w, Height: h, Scale: scale}
}

// ViewSize is the browser's view size in CSS pixels for a layout (PageHost.contentSize).
func (l Layout) ViewSize() (int, int) { return CSSSize(l.Width, l.Height, l.Scale) }
