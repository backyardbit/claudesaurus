//go:build darwin && skia

package panel

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	a "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
)

func (p Panel) swarms(v state.PanelView) *ui.Node {
	root := el("div", "side-panel-swarms")
	jump := func(id string) func() { return func() { p.jump(id, v.Overlay) } }
	action := func(name string, f func()) *ui.Node { return btn("swarm-icon-button", f, icon(name, 13, "")) }
	for _, r := range v.Runs {
		live := state.Live(r.Status)
		n := el("section", "swarm")
		n.Key = r.ID
		root.Add(n)
		mark(n, "data-open", r.Open)
		mark(n, "data-live", live)
		head := btn("swarm-run", func() { p.Chat.Runs.Toggle(r.ID) }, icon("ChevronRight", 13, "swarm-chevron"), span("swarm-run-title", r.Title))
		a.Flag(head, r.Flag)
		head.Add(span("swarm-trail", r.Elapsed), span("swarm-run-meta", r.Meta))
		wrap := el("div", "swarm-run-wrap", head)
		n.Add(wrap)
		if r.ToolCallID != "" {
			wrap.Add(el("span", "swarm-row-actions swarm-run-actions", action("CornerDownRight", jump(r.ToolCallID))))
		}
		if live {
			n.Add(a.Track(r))
		}
		if !r.Open {
			continue
		}
		body := el("div", "swarm-body")
		n.Add(body)
		if r.Starting {
			body.Add(el("div", "swarm-starting", ui.Text("Starting…")))
		}
		members := func(ms []state.MemberView) *ui.Node {
			list := el("div", "swarm-members")
			for _, m := range ms {
				row := el("div", "swarm-row")
				list.Add(row)
				row.Key = m.Key
				row.Attr = map[string]string{"data-status": m.Status, "title": m.Details}
				mark(row, "data-clickable", m.Clickable)
				focus := func() { p.Chat.FocusSubagent(m.SubagentID) }
				if m.Clickable {
					fn := jump(m.ToolCallID)
					if m.SubagentID != "" {
						fn = focus
					}
					row.Add(btn("swarm-row-hit", fn))
				}
				glyph := el("span", "swarm-glyph")
				if r.Logos {
					w := el("span", "agent-mark-wrap", a.AgentMark(m.AgentID, m.AgentName))
					if m.Status != "done" {
						w.Add(span("status-dot", ""))
					}
					glyph.Add(w)
				} else if name := map[string]string{"done": "Check", "failed": "X", "asking": "CircleHelp", "blocked": "Hand", "stopped": "Minus"}[m.Status]; name != "" {
					size := 12.
					if m.Status == "asking" || m.Status == "blocked" {
						size = 13
					}
					glyph.Add(icon(name, size, ""))
				} else {
					glyph.Add(span("swarm-glyph-dot", ""))
				}
				end := el("span", "swarm-row-end")
				row.Add(glyph, span("swarm-row-name", m.Label), end)
				if m.At != "" {
					spark := span("", "")
					spark.Inline = map[string]string{"--at": m.At, "--span": m.Span}
					end.Add(el("span", "swarm-spark", spark))
				}
				end.Add(span("swarm-trail", m.Trail))
				if m.Clickable {
					actions := el("span", "swarm-row-actions")
					end.Add(actions)
					if m.ToolCallID != "" {
						actions.Add(action("CornerDownRight", jump(m.ToolCallID)))
					}
					if m.SubagentID != "" {
						actions.Add(action("ArrowUpRight", focus))
					}
				}
				if m.Subtitle != "" {
					row.Add(span("swarm-row-sub", m.Subtitle))
				}
			}
			return list
		}
		if len(r.Unphased) > 0 {
			body.Add(members(r.Unphased))
		}
		for _, phase := range r.Phases {
			g := el("div", "swarm-phase")
			g.Key = phase.Key
			body.Add(g)
			if len(phase.Members) == 0 {
				mark(g, "data-empty", true)
				g.Add(el("div", "swarm-phase-head", span("swarm-chevron", ""), span("swarm-phase-title", phase.Title)))
				continue
			}
			mark(g, "data-open", phase.Open)
			h := btn("swarm-phase-head", func() { p.Chat.Runs.TogglePhase(phase) }, icon("ChevronRight", 12, "swarm-chevron"), span("swarm-phase-title", phase.Title), span("swarm-phase-count", phase.Count))
			a.Flag(h, phase.Flag)
			h.Add(span("swarm-trail", phase.Elapsed))
			g.Add(h)
			if phase.Open {
				g.Add(members(phase.Members))
			}
		}
	}
	if v.More != "" {
		root.Add(btn("swarm-more", func() { p.Chat.Runs.Expanded = !p.Chat.Runs.Expanded }, ui.Text(v.More)))
	}
	return root
}
