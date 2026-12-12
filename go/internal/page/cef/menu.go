//go:build darwin

package cef

import (
	"fmt"
	"html"
	"math"
	"net/url"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// The page's context menu. PixelGUI draws it with its own engine (context-menu.js) over the
// page; here a small transparent browser draws the same box, rows and colours, and the frame
// store blends it over the page's frames.
type menuState struct {
	items   []pixel.MenuItem
	geo     pixel.MenuGeometry
	params  ContextMenu
	browser *Browser
	hover   int
}

// onContextMenu runs on CEF's UI thread.
func (h *Host) onContextMenu(p ContextMenu) {
	go h.openMenu(p)
}

func (h *Host) openMenu(p ContextMenu) {
	h.mu.Lock()
	if h.menu != nil {
		h.mu.Unlock()
		return
	}
	scale, layout, rem := h.layout.Scale, h.layout, h.basePx
	params := pixel.MenuParams{Editable: p.Editable, CanGoBack: h.canBack, CanGoForward: h.canForward,
		LinkURL: p.LinkURL, SelectionText: p.SelectionText}
	theme := pixel.MakeTheme(h.colors)
	h.mu.Unlock()
	params.CanPaste = p.Editable && ReadPasteboard() != ""
	items := pixel.MenuItems(params)
	// The click is in the view's DIPs (as Electron's params): × scale to pane pixels.
	x := int(math.Round(float64(p.X) * scale))
	y := int(math.Round(float64(p.Y) * scale))
	geo := pixel.LayOutMenu(items, x, y, layout.Width, layout.Height, rem)
	m := &menuState{items: items, geo: geo, params: p, hover: -1}
	cssW := int(math.Ceil(float64(geo.Width) / scale))
	cssH := int(math.Ceil(float64(geo.Height) / scale))
	m.browser = NewBrowser(BrowserConfig{
		URL:        "data:text/html;charset=utf-8," + url.PathEscape(menuHTML(items, geo, theme, scale)),
		Width:      cssW,
		Height:     cssH,
		Scale:      scale,
		Background: 0, // transparent
		FrameRate:  h.hz,
	}, Events{
		OnFrame: func(f Frame) {
			pix := append([]byte(nil), f.Pix...)
			f.Release()
			h.mu.Lock()
			open := h.menu == m
			h.mu.Unlock()
			if open {
				h.browser.frames.setOverlay(overlay{name: "menu", pix: pix, x: geo.Left, y: geo.Top, width: f.Width, height: f.Height})
			}
		},
	})
	h.mu.Lock()
	h.menu = m
	h.mu.Unlock()
}

// closeMenu takes the menu away.
func (h *Host) closeMenu() {
	h.mu.Lock()
	m := h.menu
	h.menu = nil
	h.mu.Unlock()
	if m == nil {
		return
	}
	m.browser.Close()
	h.browser.frames.removeOverlay("menu")
	h.browser.Invalidate()
}

func (h *Host) menuOpen() *menuState {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.menu
}

// menuPointer handles a pointer event while the menu is open and reports whether it was used
// up: rows take hovers and clicks; elsewhere a press closes the menu and only releases reach
// the page (WebView's onPointer with a menu open).
func (h *Host) menuPointer(e term.MouseEvent) bool {
	m := h.menuOpen()
	if m == nil {
		return false
	}
	row := m.geo.Row(e.X, e.Y)
	if row >= 0 {
		scale := h.layout.Scale
		m.browser.MouseMove(int(float64(e.X-m.geo.Left)/scale), int(float64(e.Y-m.geo.Top)/scale), 0, false)
		if e.Kind == term.MouseUp && e.Button == term.ButtonLeft && m.items[row].Enabled {
			h.closeMenu()
			h.runMenu(m, m.items[row].ID)
		}
		return true
	}
	if e.Kind == term.MouseDown {
		h.closeMenu()
	}
	return e.Kind != term.MouseUp
}

func (h *Host) runMenu(m *menuState, id string) {
	switch id {
	case "back":
		h.browser.CDPSend("Runtime.evaluate", map[string]any{"expression": "history.back()"})
	case "forward":
		h.browser.CDPSend("Runtime.evaluate", map[string]any{"expression": "history.forward()"})
	case "reload":
		h.browser.CDPSend("Page.reload", nil)
	case "copy":
		h.t.SetClipboard(strings.TrimSpace(m.params.SelectionText))
	case "paste":
		h.input.Paste(ReadPasteboard())
	case "open-link":
		h.browser.Load(m.params.LinkURL)
	case "copy-link":
		h.t.SetClipboard(m.params.LinkURL)
	}
}

// menuHTML draws context-menu.js's ContextMenu: a field-coloured box with a 1 px border and
// rounded corners, rows of label and shortcut, and a hover background on enabled rows.
func menuHTML(items []pixel.MenuItem, g pixel.MenuGeometry, t pixel.EngineTheme, scale float64) string {
	px := func(v float64) string { return fmt.Sprintf("%.3fpx", v/scale) }
	var rows strings.Builder
	for i, item := range items {
		cls := "row"
		if item.Enabled {
			cls += " on"
		}
		radius := math.Max(2, g.Rem*0.45-1)
		style := ""
		if i == 0 {
			style += fmt.Sprintf("border-top-left-radius:%s;border-top-right-radius:%s;", px(radius), px(radius))
		}
		if i == len(items)-1 {
			style += fmt.Sprintf("border-bottom-left-radius:%s;border-bottom-right-radius:%s;", px(radius), px(radius))
		}
		fmt.Fprintf(&rows, `<div class="%s" style="%s"><span class="label">%s</span>`, cls, style, html.EscapeString(item.Label))
		if item.Shortcut != "" {
			fmt.Fprintf(&rows, `<span class="key">%s</span>`, html.EscapeString(item.Shortcut))
		}
		rows.WriteString("</div>")
	}
	return fmt.Sprintf(`<!doctype html><meta charset="utf-8"><style>
html,body{margin:0;background:transparent;overflow:hidden;cursor:default;-webkit-user-select:none;user-select:none}
.menu{box-sizing:border-box;width:%s;height:%s;background:%s;border:%s solid %s;border-radius:%s;overflow:hidden;font-family:system-ui,-apple-system,sans-serif}
.row{display:flex;align-items:center;height:%s;padding:0 %s;box-sizing:border-box;color:%s}
.row.on{color:%s}
.row.on:hover{background:%s}
.label{flex:1 1 0;font-size:%s;white-space:nowrap}
.key{font-size:%s;white-space:nowrap;color:%s}
.row:not(.on) .key{color:%s}
</style><div class="menu">%s</div>`,
		px(float64(g.Width)), px(float64(g.Height)), t.Field.CSS(), px(1), t.FieldBorder.CSS(), px(g.Rem*0.45),
		px(float64(g.RowHeight)), px(g.Rem*0.7), t.Disabled.CSS(), t.Fg.CSS(), t.Hover.CSS(),
		px(g.Rem*0.82), px(g.Rem*0.72), t.Muted.CSS(), t.Disabled.CSS(), rows.String())
}
