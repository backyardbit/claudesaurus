package state

import (
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"testing"
)

func TestSidePanel(t *testing.T) {
	t.Run("parsePullRequestUrl parses GitHub pull request URLs and ignores other links", func(t *testing.T) {
		for url, key := range map[string]string{"https://github.com/backyardbit/claudesaurus/pull/42": "backyardbit/claudesaurus#42", "https://www.github.com/org/repo.js/pull/108/files#diff-123": "org/repo.js#108"} {
			eq(t, PRKey(*ParsePullRequestURL(url)), key)
		}
		for _, url := range []string{"https://github.com/org/repo/issues/42", "https://example.com/pull/42"} {
			eq(t, ParsePullRequestURL(url) == nil, true)
		}
	})
	t.Run("deriveSidePanel cannot open when empty and derives tiered toggle modes", func(t *testing.T) {
		s := play()
		v := s.SidePanel()
		eq(t, v.CanOpen, false)
		eq(t, v.ToggleMode, "idle")
		s.Subagents = []p.SubagentInfo{{ID: "a", Status: "blocked"}, {ID: "b", Status: "working"}, {ID: "c", Status: "done"}}
		s.Background = []p.BackgroundCommand{{ID: "cmd1"}, {ID: "cmd2", EndedAt: p.Ptr(int64(5000))}}
		s.OpenLink("https://github.com/org/repo/pull/7")
		v = s.SidePanel()
		eq(t, v.ActiveCount, 3)
		eq(t, v.Urgent[0].ID, "a")
		eq(t, v.Running[0].ID, "b")
		eq(t, v.Finished[0].ID, "c")
		eq(t, len(v.LiveBackground), 1)
		eq(t, v.EffectiveTab, "pr")
		eq(t, v.IndicatorStatus, "blocked")
		eq(t, v.ToggleMode, "urgent")
		eq(t, v.ToggleLabel, "1 needs you")
		s.ClosePR("")
		s.Background = nil
		s.Subagents = s.Subagents[1:2]
		eq(t, s.SidePanel().ToggleDetail, "1 active")
		s.Subagents[0].Status = "done"
		eq(t, s.SidePanel().ToggleDetail, "1 subagent")
	})
	t.Run("side panel stays hidden by default, supports multiple PR tabs, and tracks PR states", func(t *testing.T) {
		var sent []p.UiMessage
		s := New(func(m p.UiMessage) { sent = append(sent, m) })
		s.OpenSidePanel("")
		eq(t, s.SidePanelOpen, false)
		s.OpenLink("https://example.com/docs")
		eq(t, sent[1], p.UiOpenLink{URL: "https://example.com/docs"})
		s.Apply(p.MainSubagents{Subagents: []p.SubagentInfo{{ID: "s1", Status: "working"}}})
		eq(t, s.SidePanelOpen, false)
		s.ToggleSidePanel()
		eq(t, s.SidePanelOpen, true)
		s.ToggleSidePanel()
		eq(t, s.SidePanelOpen, false)
		for _, n := range []string{"99", "100"} {
			s.OpenLink("https://github.com/org/repo/pull/" + n)
			eq(t, PRKey(*s.OpenPR), "org/repo#"+n)
		}
		eq(t, len(sent), 2)
		eq(t, len(s.OpenPRs), 2)
		s.SetPRState(*s.OpenPR, "merged")
		eq(t, s.PRStates["org/repo#100"], "merged")
		s.SelectPR("org/repo#99")
		eq(t, s.OpenPR.Number, 99)
		s.ClosePR("org/repo#99")
		eq(t, s.OpenPR.Number, 100)
		s.ClosePR("")
		eq(t, len(s.PRStates), 0)
		eq(t, s.OpenPR == nil && s.SidePanelOpen, true)
		eq(t, s.SidePanelTab, "activity")
		s.Apply(p.MainSubagents{})
		eq(t, s.SidePanelOpen, false)
	})
}
