//go:build darwin && skia

package tools

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

func Notice(r state.Row) *ui.Node {
	icon := "Info"
	switch r.Severity {
	case "error":
		icon = "CircleAlert"
	case "warning":
		icon = "TriangleAlert"
	}
	body := ui.El("div", "")
	if r.Kind == "error" {
		body.Add(ui.Text(r.Text))
	} else {
		title := ui.El("strong", "", ui.Text(r.Label))
		title.Inline = map[string]string{"font-weight": "700"}
		body.Add(ui.El("anon", "", title))
		if r.Text != "" {
			body.Add(ui.El("div", "", ui.Text(r.Text)))
		}
	}
	return ui.El("div", "notice "+r.Severity, Icon(icon, 15, ""), body)
}

func Background(rows []state.AgentRow) *ui.Node {
	if len(rows) == 0 {
		return nil
	}
	n := ui.El("div", "subagent-update")
	for _, r := range rows {
		item := ui.El("div", "subagent-update-row", Icon("SquareTerminal", 13, ""), ui.El("span", "", ui.Text(r.Verb+" "), ui.El("strong", "", ui.Text(r.Title))))
		item.Key = r.ID
		item.Attr = map[string]string{"data-status": r.Status}
		if r.ExitCode != nil {
			item.Add(span("dim", r.Label))
		}
		n.Add(item)
	}
	return n
}
func Toast(text string) *ui.Node {
	if text == "" {
		return nil
	}
	return ui.El("div", "toast", ui.Text(text))
}
func UpdateToast(chat *state.Chat, label string) *ui.Node {
	if label == "" {
		return nil
	}
	restart := button("chip update-toast-action", chat.Restart, ui.Text("/restart"))
	restart.Attr["title"] = "Restart Claudesaurus to apply update and resume this chat (/restart)"
	dismiss := button("icon-button", chat.DismissUpdate, Icon("X", 13, ""))
	dismiss.Attr["title"] = "Dismiss"
	dismiss.Attr["aria-label"] = "Dismiss update notification"
	caption := span("update-toast-label", label)
	if label == "v"+chat.UpdateVersion+" ready" {
		caption = ui.El("span", "update-toast-label", ui.Text("v"), ui.Text(chat.UpdateVersion), ui.Text(" ready"))
	}
	return ui.El("output", "update-toast", Icon("RefreshCw", 14, "update-toast-icon"), caption, restart, dismiss)
}
