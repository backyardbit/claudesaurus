package state

import (
	"cmp"
	"fmt"
	"strings"
)

type SwarmList struct {
	Open     string
	Expanded bool
	selected string
	mounted  bool
	Fold     map[string]bool
}

type RunView struct {
	Swarm
	Open, Logos, Starting         bool
	Meta, Elapsed, Flag, Progress string
	Track                         []Segment
	Phases                        []PhaseView
	Unphased                      []MemberView
}

type Segment struct {
	State, At string
	Grow      int
}

type PhaseView struct {
	Key, Title, Count, Flag, Elapsed string
	Open                             bool
	Members                          []MemberView
}

type MemberView struct {
	Member
	Details, Trail, At, Span, Subtitle string
	Clickable                          bool
}

func (l *SwarmList) Toggle(id string) {
	if l.Open == id {
		l.Open = ""
	} else {
		l.Open = id
	}
	clear(l.Fold)
}

func (l *SwarmList) TogglePhase(v PhaseView) {
	if l.Fold == nil {
		l.Fold = map[string]bool{}
	}
	l.Fold[v.Key] = !v.Open
}

func (l *SwarmList) Populate(v *PanelView, now int64) {
	if !v.SidePanelOpen || v.EffectiveTab != "swarms" {
		*l = SwarmList{}
		return
	}
	if !l.mounted {
		l.mounted = true
		for _, r := range v.Swarms {
			if l.Open == "" || Live(r.Status) {
				l.Open = r.ID
			}
			if Live(r.Status) {
				break
			}
		}
	}
	if v.Swarm != l.selected && v.Swarm != "" {
		l.Open = v.Swarm
	}
	l.selected = v.Swarm
	list := v.Swarms
	if len(list) > 5 {
		v.More = "Show fewer"
		if !l.Expanded {
			v.More = fmt.Sprintf("%d earlier", len(list)-5)
			list = list[:5]
		}
	}
	for _, r := range list {
		v.Runs = append(v.Runs, r.View(now, l.Open == r.ID, l.Fold))
	}
}

func fraction(n, d int64) string {
	return fixed(min(1, max(0, float64(n)/float64(max(1, d))))*100) + "%"
}

func memberStats(ms []MemberView) (int, string, bool) {
	done, failed, flag := 0, 0, ""
	for _, m := range ms {
		if !Live(m.Status) {
			done++
		}
		switch m.Status {
		case "asking":
			flag = cmp.Or(flag, "Asking")
		case "blocked":
			flag = cmp.Or(flag, "Needs you")
		case "failed":
			failed++
		}
	}
	if failed > 0 && flag == "" {
		flag = fmt.Sprintf("%d failed", failed)
	}
	return done, flag, failed > 0
}

func (r Swarm) View(now int64, open bool, fold map[string]bool) RunView {
	v := RunView{Swarm: r, Open: open, Starting: len(r.Members)+len(r.Phases) == 0, Progress: r.ProgressText()}
	end := value(first(r.EndedAt, &now))
	v.Elapsed = FormatCompactDuration(end - r.StartedAt)
	kinds := map[string]bool{}
	for _, m := range r.Members {
		kinds[cmp.Or(m.AgentID, m.AgentName)] = true
		if m.StartedAt != 0 || m.EndedAt != nil {
			end = max(end, value(first(m.EndedAt, &now)))
		}
	}
	v.Logos = r.Source == "subagents" || len(kinds) > 1
	span := max(1000, end-r.StartedAt)
	for i, title := range r.Phases {
		v.Phases = append(v.Phases, PhaseView{Title: title, Key: fmt.Sprintf("%s:%d", r.ID, i)})
	}
	var all []MemberView
	for _, m := range r.Members {
		x := MemberView{Member: m, Clickable: m.SubagentID != "" || m.ToolCallID != "", Trail: "queued"}
		if Live(m.Status) || m.Status == "failed" {
			x.Subtitle = m.Activity
		}
		details := []string{m.AgentName}
		if m.ToolCalls != nil {
			details = append(details, fmt.Sprintf("%v tool calls", *m.ToolCalls))
		}
		if m.Attempt > 1 {
			details = append(details, fmt.Sprintf("attempt %d", m.Attempt))
		}
		if m.Branch != "" {
			details = append(details, m.Branch)
		}
		x.Details = strings.Join(details, " · ")
		if m.StartedAt != 0 {
			elapsed := value(first(m.EndedAt, &now)) - m.StartedAt
			x.At = fraction(m.StartedAt-r.StartedAt, span)
			x.Span = fraction(elapsed, span)
			x.Trail = FormatCompactDuration(elapsed)
		}
		if m.Tokens != nil {
			x.Trail = FormatTokens(*m.Tokens) + " · " + x.Trail
		}
		all = append(all, x)
		if m.Phase < 0 || m.Phase >= len(v.Phases) {
			v.Unphased = append(v.Unphased, x)
		} else {
			p := &v.Phases[m.Phase]
			p.Members = append(p.Members, x)
		}
	}
	done, flag, _ := memberStats(all)
	v.Flag = flag
	meta := []string{map[string]string{"workflow": "Workflow", "agents": "Agents", "subagents": "Subagents"}[r.Source]}
	if len(all) > 0 {
		meta = append(meta, fmt.Sprintf("%d/%d agents", done, len(all)))
	}
	if r.Tokens != nil {
		meta = append(meta, FormatTokens(*r.Tokens)+" tokens")
	}
	v.Meta = strings.Join(meta, " · ")
	segment := func(done, total int) {
		state := "working"
		if total == 0 {
			state = "pending"
		} else if done == total {
			state = "done"
		}
		v.Track = append(v.Track, Segment{state, fraction(int64(done), int64(total)), max(1, total)})
	}
	if len(v.Phases) == 0 {
		segment(done, len(all))
	}
	for i := range v.Phases {
		p := &v.Phases[i]
		n := len(p.Members)
		done, flag, failed := memberStats(p.Members)
		segment(done, n)
		if n == 0 {
			continue
		}
		p.Count = fmt.Sprintf("%d/%d", done, n)
		p.Flag = flag
		p.Open = done < n || !Live(r.Status) && failed
		if show, ok := fold[p.Key]; ok {
			p.Open = show
		}
		var start, end int64
		for _, m := range p.Members {
			if start == 0 || m.StartedAt > 0 && m.StartedAt < start {
				start = m.StartedAt
			}
			end = max(end, value(m.EndedAt))
		}
		if start != 0 && done == n {
			p.Elapsed = FormatCompactDuration(end - start)
		}
	}
	return v
}
