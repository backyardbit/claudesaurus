package state

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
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

func TestResizeAndOverlay(t *testing.T) {
	c := NewChat(nil)
	c.Layout.Viewport = 1024
	c.OpenLink("https://github.com/org/one/pull/7")
	c.OpenLink("https://github.com/org/two/pull/7")
	v := c.View().Panel
	eq(t, v.PRs[0].Label, "one#7")
	eq(t, v.PRs[1].Active, true)
	c.Layout.ResizeKey("pr", Key{Key: "ArrowLeft", Shift: true})
	eq(t, c.View().Panel.Width, v.Width+64)
	c.Layout.StartResize("pr", 400)
	c.Layout.Drag(0)
	eq(t, c.View().Panel.Width, 744)
	c.Layout.Viewport = 640
	eq(t, c.View().Panel.Overlay, true)
	c.Handle(Key{Key: "Escape"})
	eq(t, c.SidePanelOpen, false)
	c.Handle(Key{Key: ".", Meta: true, Shift: true})
	eq(t, c.SidePanelOpen, false)
}

func TestRunDetails(t *testing.T) {
	l := SwarmList{}
	v := PanelView{Panel: Panel{SidePanelOpen: true}, EffectiveTab: "swarms", Swarms: []Swarm{
		{ID: "older", Status: "done"},
		{ID: "working", Source: "workflow", Status: "working", StartedAt: 1000, Phases: []string{"Plan", "Build", "Test"}, Members: []Member{
			{Phase: 0, StartedAt: 1000, EndedAt: p.Ptr(int64(3000)), Status: "done"},
			{Phase: 1, StartedAt: 3000, Status: "blocked", Activity: "access", AgentName: "Claude", Attempt: 2},
		}},
		{}, {}, {}, {},
	}}
	l.Populate(&v, 5000)
	eq(t, v.More, "1 earlier")
	r := v.Runs[1]
	eq(t, r.Open, true)
	eq(t, r.Meta, "Workflow · 1/2 agents")
	eq(t, r.Flag, "Needs you")
	eq(t, r.Track[2].State, "pending")
	eq(t, r.Phases[0].Elapsed, "2s")
	eq(t, r.Phases[1].Open, true)
	m := r.Phases[1].Members[0]
	eq(t, m.Details, "Claude · attempt 2")
	eq(t, m.Span, "50.0%")
	l.TogglePhase(r.Phases[1])
	eq(t, r.Swarm.View(5000, true, l.Fold).Phases[1].Open, false)
}
