//go:build darwin && skia

package composer

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

// Composer.tsx interpolates an empty modifier after the separator. Keep
// the literal class attribute for strict DOM comparison.
func menuClass(base, modifier string, active bool) string {
	if !active {
		modifier = ""
	}
	return base + " " + modifier
}

func (w *Widget) menu(v state.ComposerView) *node {
	c := w.chat
	m := div(menuClass("command-menu", "sessions", v.Menu != "" && v.Menu != "model"))
	m.Key = "menu-" + v.Menu
	if v.Title != "" {
		m.Add(div("menu-title", text(v.Title)))
	}
	items := m
	if v.Menu == "agent" {
		items = div("agent-tiles")
		items.Inline = attrs{"grid-template-columns": "repeat(3, minmax(0, 1fr))"}
		m.Add(items)
	}
	for i, entry := range v.Entries {
		pick := func() { c.Composer.Pick(c.State, i, false); w.Focus() }
		var b *node
		if v.Menu == "agent" {
			label := span("agent-tile-name", entry.Name)
			if entry.Current {
				label.Add(span("agent-tile-current", "Current"))
			}
			b = button(menuClass("agent-tile", "selected", entry.Selected), "", pick, mark(entry.Key, entry.Name), label)
		} else {
			label := el("span", menuClass("menu-name", "mono", entry.Mono))
			if a := entry.Logo; a != nil {
				color := ""
				if a.Color != nil {
					color = *a.Color
				}
				_, color = state.ProjectLogo("", color, false)
				logo := el("span", "project-logo", icon("folder-kanban", 12.32))
				logo.Inline = attrs{"width": "22px", "height": "22px", "font-size": "12.76px", "color": color}
				label.Add(logo)
				if a.HasUnread {
					label.Add(el("span", "project-unread"))
				}
			}
			label.Add(text(entry.Name))
			if entry.Current {
				label.Add(span("agent-tile-current", " Current"))
			}
			b = button(menuClass("menu-item", "selected", entry.Selected), "", pick, label, span("menu-description", entry.Detail))
		}
		b.Key = entry.Key
		items.Add(b)
	}
	if v.Menu == "agent" {
		w.connectors(m, true)
	}
	return m
}

func (w *Widget) connectors(parent *node, menu bool) {
	c := w.chat
	v := c.ConnectorUpdates(menu, c.DismissedConnectors)
	if !menu && len(v.Rows) == 0 {
		return
	}
	area := el("section", "connector-banner")
	parent.Add(area)
	if menu {
		area.Cls = "connector-list"
		label := "Check for updates"
		if v.Checking {
			label = "Checking…"
		}
		check := button("chip", "", c.CheckConnectors, icon("refresh-cw", 12), text(label))
		if v.Checking {
			check.Attr["disabled"] = ""
		}
		heading := el("strong", "", text("Connectors"))
		heading.Inline = attrs{"font-weight": "700"}
		area.Add(div("connector-header", heading, check))
		if v.Problem != "" {
			area.Add(div("connector-error", text(v.Problem)))
		}
	}
	rows := div("connector-rows")
	// An empty final block collapses the header margin through the section.
	if menu && len(v.Rows) == 0 && v.Problem == "" {
		rows.Inline = attrs{"margin-bottom": "-0.3rem"}
	}
	area.Add(rows)
	for _, r := range v.Rows {
		info := div("connector-info", el("strong", "", text(r.Name)), text(" "), span("dim", r.Detail))
		if r.Problem != nil && *r.Problem != "" {
			info.Add(div("connector-error", text(*r.Problem)))
		}
		row := div("connector-row", mark(r.ID, r.Name), info)
		row.Key = r.ID
		rows.Add(row)
		if r.Label != "" {
			row.Add(span("", r.Label))
		}
		if r.Action != "" {
			name := "download"
			if r.Status == "reconnect" {
				name = "refresh-cw"
			}
			action := button("chip update-toast-action", r.Title, func() { c.UpdateConnector(r.ID) }, icon(name, 12), text(r.Action))
			if r.Disabled {
				action.Attr["disabled"] = ""
			}
			row.Add(action)
		}
	}
	if !menu {
		area.Add(button("icon-button", "Dismiss · review in /agent", func() { c.DismissedConnectors = v.Key }, icon("x", 14)))
	}
}
