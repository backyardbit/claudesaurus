package state

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/pr"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type Panel struct {
	SidePanelOpen       bool
	SidePanelTab, Swarm string
	OpenPRs             []pr.Ref
	OpenPR              *pr.Ref
	PRStates            map[string]string
}

type PanelView struct {
	Width             int
	Overlay, Dragging bool
	PRs               []PRTab
	Runs              []RunView
	More              string
	Panel
	Urgent, Running, Finished                                                            []p.SubagentInfo
	LiveBackground                                                                       []p.BackgroundCommand
	Swarms                                                                               []Swarm
	ActiveCount, LiveSwarmCount                                                          int
	CanOpen                                                                              bool
	Tabs                                                                                 []string
	EffectiveTab, IndicatorStatus, SwarmIndicator, ToggleMode, ToggleLabel, ToggleDetail string
}

func PanelWidth(tab string, width, viewport int) (int, bool) {
	switch tab {
	case "pr":
		if width <= 0 {
			width = min(760, (viewport*52+50)/100)
		}
		return max(360, min(width, viewport-280)), viewport <= 720
	case "swarms":
		if width <= 0 {
			width = 400
		}
		return max(320, min(width, 720, viewport-280)), viewport <= 560
	default:
		if width <= 0 {
			width = 288
		}
		return max(220, min(width, 480)), viewport <= 560
	}
}

func (s *State) SidePanel() PanelView {
	v := PanelView{Panel: s.Panel, Swarms: s.Swarms(), ToggleMode: "idle", EffectiveTab: "activity"}
	blocked := 0
	for _, a := range s.Subagents {
		switch a.Status {
		case "blocked", "asking":
			v.Urgent = append(v.Urgent, a)
			if a.Status == "blocked" {
				blocked++
			}
		case "working", "starting":
			v.Running = append(v.Running, a)
		default:
			v.Finished = append(v.Finished, a)
		}
	}
	for _, c := range s.Background {
		if c.EndedAt == nil {
			v.LiveBackground = append(v.LiveBackground, c)
		}
	}
	v.ActiveCount = len(v.Urgent) + len(v.Running) + len(v.LiveBackground)
	for _, r := range v.Swarms {
		if Live(r.Status) {
			v.LiveSwarmCount++
			if r.Source != "subagents" {
				v.ActiveCount++
			}
			if r.Status == "blocked" || r.Status == "asking" {
				v.SwarmIndicator = cmp.Or(v.SwarmIndicator, r.Status)
			}
		}
	}
	if v.LiveSwarmCount > 0 {
		v.SwarmIndicator = cmp.Or(v.SwarmIndicator, "working")
	}
	if len(s.Subagents)+len(v.LiveBackground) > 0 {
		v.Tabs = append(v.Tabs, "activity")
	}
	if len(v.Swarms) > 0 {
		v.Tabs = append(v.Tabs, "swarms")
	}
	if len(s.OpenPRs) > 0 {
		v.Tabs = append(v.Tabs, "pr")
	}
	if len(v.Tabs) > 0 {
		v.CanOpen = true
		v.EffectiveTab = v.Tabs[0]
		if slices.Contains(v.Tabs, s.SidePanelTab) {
			v.EffectiveTab = s.SidePanelTab
		}
	}
	switch {
	case blocked > 0:
		v.ToggleMode = "urgent"
		v.IndicatorStatus = "blocked"
		v.ToggleLabel = fmt.Sprintf("%d needs you", blocked)
	case len(v.Urgent) > 0:
		v.ToggleMode = "urgent"
		v.IndicatorStatus = "asking"
		v.ToggleLabel = fmt.Sprintf("%d asking", len(v.Urgent))
	case v.ActiveCount > 0:
		v.ToggleMode = "active"
		v.IndicatorStatus = "working"
		v.ToggleDetail = fmt.Sprintf("%d active", v.ActiveCount)
	case len(s.OpenPRs) == 1:
		v.ToggleDetail = fmt.Sprintf("PR #%d", s.OpenPRs[0].Number)
	case len(s.OpenPRs) > 1:
		v.ToggleDetail = fmt.Sprintf("%d pull requests", len(s.OpenPRs))
	case len(v.Finished) > 0:
		v.ToggleDetail = fmt.Sprintf("%d subagent%s", len(v.Finished), plural(len(v.Finished)))
	}
	v.ToggleDetail = cmp.Or(v.ToggleLabel, v.ToggleDetail)
	counts := map[int]int{}
	for _, r := range s.OpenPRs {
		counts[int(r.Number)]++
	}
	for _, r := range s.OpenPRs {
		label := fmt.Sprintf("#%d", r.Number)
		if counts[int(r.Number)] > 1 {
			label = Basename(r.Repository) + label
		}
		key := PRKey(r)
		v.PRs = append(v.PRs, PRTab{key, label, s.PRStates[key], v.EffectiveTab == "pr" && value(s.OpenPR) == r})
	}
	return v
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func PRKey(r pr.Ref) string { return fmt.Sprintf("%s#%d", r.Repository, r.Number) }
func ParsePullRequestURL(url string) *pr.Ref {
	url = strings.TrimSpace(url)
	if !strings.HasPrefix(strings.ToLower(url), "http://") && !strings.HasPrefix(strings.ToLower(url), "https://") {
		return nil
	}
	t := pr.ParseTarget(url)
	if t == nil || t.Number <= 0 {
		return nil
	}
	return &pr.Ref{Repository: t.Repository, Number: t.Number}
}

func (s *State) OpenLink(url string) {
	r := ParsePullRequestURL(url)
	if r == nil {
		s.send(p.UiOpenLink{URL: url})
		return
	}
	if !slices.Contains(s.OpenPRs, *r) {
		s.OpenPRs = append(s.OpenPRs, *r)
	}
	s.OpenPR = r
	s.SidePanelOpen = true
	s.SidePanelTab = "pr"
}

func (s *State) OpenSidePanel(tab string) {
	v := s.SidePanel()
	if !v.CanOpen {
		return
	}
	if !slices.Contains(v.Tabs, tab) {
		tab = v.EffectiveTab
	}
	s.SidePanelOpen = true
	s.SetSidePanelTab(tab)
}

func (s *State) SetSidePanelTab(tab string) {
	if !slices.Contains(s.SidePanel().Tabs, tab) {
		return
	}
	s.SidePanelTab = tab
	if tab == "pr" && s.OpenPR == nil {
		s.OpenPR = p.Ptr(s.OpenPRs[0])
	}
}

func (s *State) CloseSidePanel() { s.SidePanelOpen = false }
func (s *State) ToggleSidePanel() {
	if s.SidePanelOpen {
		s.CloseSidePanel()
	} else {
		s.OpenSidePanel("")
	}
}

func (s *State) SelectSwarm(id string) {
	s.Swarm = id
	s.SidePanelOpen = true
	s.SidePanelTab = "swarms"
}

func (s *State) SelectPR(key string) {
	for _, r := range s.OpenPRs {
		if PRKey(r) == key {
			s.OpenPR = &r
			s.SidePanelOpen = true
			s.SidePanelTab = "pr"
			return
		}
	}
}

func (s *State) SetPRState(r pr.Ref, status string) { s.PRStates[PRKey(r)] = status }
func (s *State) ClosePR(key string) {
	if key == "" && s.OpenPR != nil {
		key = PRKey(*s.OpenPR)
	}
	for i, r := range s.OpenPRs {
		if PRKey(r) != key {
			continue
		}
		s.OpenPRs = slices.Delete(s.OpenPRs, i, i+1)
		delete(s.PRStates, key)
		if s.OpenPR != nil && *s.OpenPR == r {
			s.OpenPR = nil
			if n := len(s.OpenPRs); n > 0 {
				s.OpenPR = p.Ptr(s.OpenPRs[min(i, n-1)])
			}
		}
		v := s.SidePanel()
		if s.OpenPR == nil {
			s.SidePanelTab = "activity"
			if v.CanOpen {
				s.SidePanelTab = v.Tabs[0]
			}
		}
		s.SidePanelOpen = s.SidePanelOpen && v.CanOpen
		return
	}
}

type PRTab struct {
	Key, Label, Status string
	Active             bool
}

type PanelLayout struct {
	Viewport           int
	Widths             map[string]int
	Dragging           bool
	tab                string
	startX, startWidth int
}

func (l *PanelLayout) measure(tab string) (int, bool) {
	w, overlay := PanelWidth(tab, l.Widths[tab], l.Viewport)
	return w, l.Viewport > 0 && overlay
}

func (l *PanelLayout) resize(tab string, n int) {
	if l.Widths == nil {
		l.Widths = map[string]int{}
	}
	l.Widths[tab], _ = PanelWidth(tab, max(1, n), l.Viewport)
}

func (l *PanelLayout) StartResize(tab string, x int) {
	l.Dragging = true
	l.tab, l.startX = tab, x
	l.startWidth, _ = l.measure(tab)
}

func (l *PanelLayout) Drag(x int) {
	if l.Dragging {
		l.resize(l.tab, l.startWidth+l.startX-x)
	}
}

func (l *PanelLayout) ResizeKey(tab string, k Key) bool {
	step := 24
	if k.Shift {
		step = 64
	}
	switch k.Key {
	case "ArrowLeft":
	case "ArrowRight":
		step = -step
	default:
		return false
	}
	width, _ := l.measure(tab)
	l.resize(tab, width+step)
	return true
}
