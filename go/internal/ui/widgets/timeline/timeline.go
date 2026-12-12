//go:build darwin && skia

// Package timeline maps state rows to keyed native chat children.
package timeline

import (
	"cmp"
	"strconv"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code/icons"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
)

type Slots struct {
	Notice         func(state.Row) *ui.Node
	Background     func([]state.AgentRow) *ui.Node
	SubagentUpdate func([]state.AgentRow) *ui.Node
	Tool           func(state.Row, func([]state.Row) []*ui.Node) *ui.Node
	Agent          func(state.Row) *ui.Node
	Permission     func(state.PermissionView) *ui.Node
}
type Renderer struct {
	markdown.Renderer
	Slots
}

var el = ui.El
var text = ui.Text

func div(cls string, kids ...*ui.Node) *ui.Node { return el("div", cls, kids...) }
func click(n *ui.Node, fn func()) *ui.Node {
	n.Handler = func(e *ui.Event) {
		if e.Type == "click" {
			fn()
		}
	}
	return n
}

func (r Renderer) Rows(rows []state.Row) []*ui.Node {
	var out []*ui.Node
	var run *ui.Node
	for _, row := range rows {
		n := r.row(row)
		if n == nil {
			continue
		}
		n.Key = row.Key
		if row.RunKey != "" {
			if run == nil || run.Key != row.RunKey {
				run = div("run")
				run.Key = row.RunKey
				out = append(out, run)
			}
			run.Add(n)
		} else {
			out = append(out, n)
		}
	}
	return out
}

func (r Renderer) row(row state.Row) *ui.Node {
	toggle := func() { r.Chat.Open.Toggle(row.Key) }
	label := text(row.Label)
	body := func() *ui.Node { return r.Normalized(row.ID, row.Text, row.Streaming) }
	switch row.Kind {
	case "user":
		bubble := div("bubble")
		for i, image := range row.Images {
			src := "data:" + image.MimeType + ";base64," + image.Data
			attachment := r.Attachment(row.ID+":"+strconv.Itoa(i), src)
			// Apply the bubble's 16rem x 12rem limits before measuring
			// shrink-to-fit width. Inline Markdown images keep intrinsic size.
			if attachment.Replaced && attachment.IW > 0 && attachment.IH > 0 {
				scale := min(1, 240/attachment.IW, 180/attachment.IH)
				attachment.IW *= scale
				attachment.IH *= scale
			}
			bubble.Add(attachment)
		}
		if len(row.Images) > 0 {
			return div("user", bubble.Add(el("anon", "", text(row.Text))))
		}
		return div("user", bubble.Add(text(row.Text)))
	case "assistant":
		return body()
	case "parent":
		return div("parent-message", div("parent-message-label", icons.New("corner-down-left", 13, ""), text(" "), label), body())
	case "subagent-update", "background-update":
		if len(row.Agents) == 0 {
			return nil
		}
		if row.Kind == "background-update" && r.Background != nil {
			return r.Background(row.Agents)
		}
		if row.Kind == "subagent-update" && r.SubagentUpdate != nil {
			return r.SubagentUpdate(row.Agents)
		}
		updates := div("subagent-update")
		for _, a := range row.Agents {
			tag, icon := "button", cmp.Or(map[string]string{"blocked": "hand", "asking": "circle-question-mark"}[a.Status], "corner-down-left")
			if row.Kind == "background-update" {
				tag, icon = "div", "square-terminal"
			}
			n := el(tag, "subagent-update-row", icons.New(icon, 13, ""), el("span", "", text(a.Verb), text(" "), el("strong", "", text(a.Title))))
			n.Key = a.ID
			n.Attr = map[string]string{"data-status": a.Status}
			if tag == "button" {
				if a.Disabled {
					n.Attr["disabled"] = ""
				} else {
					click(n, func() { r.Chat.FocusSubagent(a.ID) })
				}
				if a.Question != "" {
					n.Add(el("span", "subagent-question", text(a.Question)))
				} else {
					n.Add(el("span", "dim", text(a.AgentName), text(" · "), text(a.Label)))
				}
			} else if a.ExitCode != nil {
				n.Add(el("span", "dim", text(a.Label)))
			}
			updates.Add(n)
		}
		return updates
	case "run":
		cls := "chevron"
		if row.Expanded {
			cls += " flipped"
		}
		return click(el("button", "run-more", icons.New("chevron-down", 13, cls), label), toggle)
	case "fold", "thought":
		cls := "chevron"
		if row.Expanded {
			cls += " open"
		}
		b := click(el("button", ""), toggle)
		b.Add(label)
		if row.Kind == "thought" {
			b.Cls = "thought-row"
		}
		b.Add(icons.New("chevron-right", 13, cls))
		if row.Kind == "fold" {
			b.Attr = map[string]string{"aria-expanded": strconv.FormatBool(row.Expanded)}
			return div("turn-fold", b)
		}
		n := div("thought", el("anon", "", b))
		if row.Expanded {
			n.Add(div("thought-body", body()))
		}
		return n
	case "edits":
		noun := "files"
		if row.Edits.Files == 1 {
			noun = "file"
		}
		summary := el("anon", "", text(strconv.Itoa(row.Edits.Files)), text(" "), text(noun), text(" changed"))
		return div("turn-edits", icons.New("file-diff", 13, ""), summary, el("span", "added", text("+"), text(strconv.Itoa(row.Edits.Added))), el("span", "removed", text("−"), text(strconv.Itoa(row.Edits.Removed))))
	case "notice", "error":
		if r.Notice != nil {
			return r.Notice(row)
		}
		icon := cmp.Or(map[string]string{"warning": "triangle-exclamation-point", "error": "circle-exclamation-point"}[row.Severity], "info")
		content := div("")
		if row.Kind == "error" {
			content.Add(text(row.Text))
		} else {
			content.Add(el("strong", "", label))
			if row.Text != "" {
				content.Add(div("", text(row.Text)))
			}
		}
		return div("notice "+row.Severity, icons.New(icon, 15, ""), content)
	case "compaction":
		n := div("compaction", div("compaction-line", label))
		if row.Severity == "error" {
			n.Cls += " failed"
		}
		if row.Text != "" {
			n.Add(div("compaction-line", text(row.Text)))
		}
		for _, c := range row.Children {
			summary := click(el("summary", "", text(c.Label)), toggle)
			summary.Content = disclosure(row.Expanded)
			d := el("details", "", summary)
			content := div("compaction-summary", r.Normalized(row.ID, c.Text, c.Streaming))
			d.Add(content)
			if row.Expanded {
				d.Attr = map[string]string{"open": ""}
			} else {
				// Retain the hidden details subtree for reflow, but exclude it
				// from scroll extent, interaction and the main flow.
				d.Inline = map[string]string{"position": "relative", "overflow": "hidden"}
				content.Inline = map[string]string{"position": "absolute", "visibility": "hidden", "width": "100%", "top": "calc(100% + 0.3rem)", "left": "0"}
			}
			n.Add(d)
		}
		return n
	default:
		wrap := div("")
		wrap.Attr = map[string]string{"data-tool": row.ID}
		if row.Kind != "permission" {
			if row.Tool == nil && r.Agent != nil {
				if card := r.Agent(row); card != nil {
					wrap.Add(card)
				}
			} else if r.Tool != nil && row.Tool != nil {
				if card := r.Tool(row, r.Rows); card != nil {
					wrap.Add(card)
				}
			} else {
				if len(row.Agents) > 0 {
					a := row.Agents[0]
					b := el("button", "subagent-update-row", text(a.Verb+" "), el("strong", "", text(a.Title)), el("span", "dim", text(cmp.Or(a.Question, a.Label))))
					b.Attr = map[string]string{"data-status": a.Status}
					if a.Disabled {
						b.Attr["disabled"] = ""
					} else {
						click(b, func() { r.Chat.FocusSubagent(a.ID) })
					}
					wrap.Add(b)
				} else {
					wrap.Add(div("tool", text(row.Label)))
				}
			}
		}
		if r.Permission != nil {
			for _, p := range row.Permissions {
				if n := r.Permission(p); n != nil {
					if row.Kind == "permission" {
						return n
					}
					wrap.Add(n)
				}
			}
		}
		return wrap
	}
}

type disclosure bool

func (open disclosure) Paint(c paint.Canvas, n *ui.Node) {
	if len(n.Kids[0].Frags) == 0 {
		return
	}
	f := n.Kids[0].Frags[0]
	em := float32(n.S.FontSize * layout.Zoom)
	col := gfx.Color(n.S.Color.Float32())
	side := .66 * em
	c.Concat([6]float32{side, 0, 0, side, float32(f.X - layout.D(n.S.FontSize*.66) - layout.D(n.S.FontSize*.2)), float32(f.Baseline) - side})
	path := "M0 0 L.8660254 .5 L0 1 Z"
	if open {
		path = "M0 0 L1 0 L.5 .8660254 Z"
	}
	c.Path(path, &col, nil)
}
