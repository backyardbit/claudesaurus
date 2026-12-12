package pixel

import "math"

// MenuItem is a row of PixelGUI's page context menu.
type MenuItem struct {
	ID, Label, Shortcut string
	Enabled             bool
}

// MenuParams is what the page's right-click reported (Electron's context-menu params).
type MenuParams struct {
	Editable, CanGoBack, CanGoForward, CanPaste bool
	LinkURL, SelectionText                      string
}

// MenuItems is WebView.openMenu's list on macOS, without devtools (page.ts turns them off).
func MenuItems(p MenuParams) []MenuItem {
	items := []MenuItem{
		{ID: "back", Label: "back", Enabled: p.CanGoBack},
		{ID: "forward", Label: "forward", Enabled: p.CanGoForward},
		{ID: "reload", Label: "reload", Enabled: true},
	}
	if trimmed(p.SelectionText) != "" {
		items = append(items, MenuItem{ID: "copy", Label: "copy", Enabled: true, Shortcut: "cmd+c"})
	}
	if p.Editable {
		items = append(items, MenuItem{ID: "paste", Label: "paste", Enabled: p.CanPaste, Shortcut: "cmd+v"})
	}
	if p.LinkURL != "" {
		items = append(items,
			MenuItem{ID: "open-link", Label: "open link", Enabled: true},
			MenuItem{ID: "copy-link", Label: "copy link address", Enabled: true})
	}
	return items
}

func trimmed(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}

// MenuGeometry is context-menu.js's layout, in pane pixels.
type MenuGeometry struct {
	Left, Top, Width, Height, RowHeight int
	Rem                                 float64
}

// LayOutMenu places the menu for a click at x, y (pane pixels) in a box of boundsW×boundsH,
// with rem the engine's base font size.
func LayOutMenu(items []MenuItem, x, y, boundsW, boundsH int, rem float64) MenuGeometry {
	rowH := int(roundJS(rem * 1.55))
	charW := rem * 0.82 * 0.6
	shortcutW := rem * 0.72 * 0.6
	widest := rem * 9
	for _, item := range items {
		row := rem*1.4 + float64(len(item.Label))*charW
		if item.Shortcut != "" {
			row += rem*0.6 + float64(len(item.Shortcut))*shortcutW
		}
		widest = math.Max(widest, row)
	}
	width := int(roundJS(widest))
	height := len(items) * rowH
	return MenuGeometry{
		Left:      max(2, min(x, boundsW-width-4)),
		Top:       max(2, min(y, boundsH-height-4)),
		Width:     width,
		Height:    height,
		RowHeight: rowH,
		Rem:       rem,
	}
}

// Row is the row under a point in the menu, or -1.
func (g MenuGeometry) Row(x, y int) int {
	if x < g.Left || x >= g.Left+g.Width || y < g.Top || y >= g.Top+g.Height || g.RowHeight <= 0 {
		return -1
	}
	return (y - g.Top) / g.RowHeight
}
