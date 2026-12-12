//go:build darwin && skia

package panel

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
)

// Bind installs the panel and agent rows without replacing other shell slots.
// Bind once before shell.New, using the same Chat for both.
func (p Panel) Bind(s *shell.Slots) {
	s.PanelToggle = func(v state.ChatView) *ui.Node { return p.Toggle(v.Panel) }
	s.Panel = func(v state.ChatView) *ui.Node {
		nodes := p.Nodes(v.Panel)
		switch len(nodes) {
		case 0:
			return nil
		case 1:
			return nodes[0]
		}
		if v.Panel.Overlay && v.Panel.EffectiveTab != "pr" {
			// Rasterize the panel shadow and its scrim together without adding a DOM wrapper.
			group := new(paint.LayerGroup)
			for _, child := range nodes {
				child.Content = group
			}
		}
		return layout.Fragment(nodes...)
	}
	s.Capture = append(s.Capture, p.Capture)
	s.Timeline.Agent = func(r state.Row) *ui.Node { return subagents.Row(p.Chat, r) }
	updates := func(kind string) func([]state.AgentRow) *ui.Node {
		return func(rows []state.AgentRow) *ui.Node {
			return subagents.Row(p.Chat, state.Row{Kind: kind, Agents: rows})
		}
	}
	s.Timeline.SubagentUpdate = updates("subagent-update")
	s.Timeline.Background = updates("background-update")
}
