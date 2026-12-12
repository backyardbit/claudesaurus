package state

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

var (
	spawnPattern   = rx(`claudesaurus(?:__|: |_|\.|/)spawn_subagent$`)
	messagePattern = rx(`claudesaurus(?:__|: |_|\.|/)message_subagent$`)
	spawnedPattern = rx(`Started subagent (block:[\w-]+)`)
	agentTitle     = rx(`^(?:Task: |invoke_subagent\b)`)
)

type MCPArgs struct{ Agent, Title, ID, Text string }

func (t *Tool) Args() MCPArgs {
	for _, key := range []string{"Arguments", "arguments"} {
		if b := p.Field(t.RawInput, key); p.IsObject(b) {
			return decode[MCPArgs](b)
		}
	}
	return decode[MCPArgs](t.RawInput)
}

func (t *Tool) call(pattern *regexp.Regexp, name string) bool {
	if pattern.MatchString(t.ToolName) || pattern.MatchString(t.Title) {
		return true
	}
	w := decode[struct{ ServerName, ToolName string }](t.RawInput)
	return w.ServerName == "claudesaurus" && w.ToolName == name
}

func (t *Tool) IsSpawn() bool   { return t.call(spawnPattern, "spawn_subagent") }
func (t *Tool) IsMessage() bool { return t.call(messagePattern, "message_subagent") }
func (t *Tool) Text() string {
	return strings.Join(append([]string{value(t.Output)}, t.Texts()...), "\n")
}

func (t *Tool) SpawnedID() string { return capture(spawnedPattern, t.Text()) }
func ParentBody(text string) string {
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(text, p.ParentTag)), "</parent-message>"))
}

type Swarm struct {
	ID, Source, Title, Description, Status, ToolCallID string
	StartedAt                                          int64
	EndedAt                                            *int64
	Tokens                                             *float64
	Phases                                             []string
	Members                                            []Member
}

func Live(status string) bool {
	switch status {
	case "queued", "working", "asking", "blocked":
		return true
	}
	return false
}

func OverallStatus(members []Member, live bool) string {
	asking, failed, stopped := false, len(members) > 0, len(members) > 0
	for _, m := range members {
		if m.Status == "blocked" {
			return "blocked"
		}
		asking = asking || m.Status == "asking"
		live = live || Live(m.Status)
		failed = failed && m.Status == "failed"
		stopped = stopped && m.Status == "stopped"
	}
	switch {
	case asking:
		return "asking"
	case live:
		return "working"
	case failed:
		return "failed"
	case stopped:
		return "stopped"
	}
	return "done"
}

func (r Swarm) ProgressText() string {
	phase := -1
	for i := range r.Phases {
		busy := false
		for _, m := range r.Members {
			if m.Phase == i {
				phase = i
				busy = busy || Live(m.Status)
			}
		}
		if busy {
			break
		}
	}
	done, n := 0, 0
	for _, m := range r.Members {
		if phase < 0 || m.Phase == phase {
			n++
			if !Live(m.Status) {
				done++
			}
		}
	}
	if n == 0 {
		return "Starting"
	}
	prefix := ""
	if phase >= 0 {
		prefix = r.Phases[phase] + " "
	}
	return fmt.Sprintf("%s%d/%d", prefix, done, n)
}

func (r *Swarm) bounds() {
	for i, m := range r.Members {
		if i == 0 || m.StartedAt < r.StartedAt {
			r.StartedAt = m.StartedAt
		}
		if m.EndedAt != nil && (r.EndedAt == nil || *m.EndedAt > *r.EndedAt) {
			r.EndedAt = m.EndedAt
		}
		r.Tokens = add(r.Tokens, m.Tokens)
	}
}

func (s *State) WorkflowSwarm(t *Tool) Swarm {
	w := s.Workflows[t.ID]
	agent := value(s.Agent)
	settled := t.Settled()
	if w.Status != "" {
		settled = w.Status != "running"
	}
	finish := "done"
	if w.Status == "failed" || w.Status == "" && t.Status == "failed" {
		finish = "failed"
	} else if w.Status == "stopped" {
		finish = "stopped"
	}
	title := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(t.Title, "Workflow"), ":"))
	r := Swarm{ID: "workflow:" + t.ID, ToolCallID: t.ID, Source: "workflow", Title: cmp.Or(w.Name, title, "Workflow"), Description: cmp.Or(w.Description, w.Summary), Phases: w.Phases, StartedAt: t.StartedAt}
	for _, m := range w.Members {
		m.AgentID = agent.ID
		m.AgentName = cmp.Or(agent.Name, "Agent")
		if settled {
			if m.Status == "working" {
				m.Status = finish
			}
			m.EndedAt = first(m.EndedAt, w.EndedAt, t.EndedAt)
		}
		r.Members = append(r.Members, m)
	}
	r.bounds()
	r.StartedAt = min(r.StartedAt, value(first(w.StartedAt, &t.StartedAt)))
	r.Tokens = first(w.Tokens, r.Tokens)
	if settled {
		r.EndedAt = first(w.EndedAt, r.EndedAt, t.EndedAt)
	} else {
		r.EndedAt = nil
	}
	r.Status = OverallStatus(r.Members, !settled)
	if settled && r.Status == "working" {
		r.Status = finish
	}
	return r
}

func lastTool(items []Item) *Tool {
	for i := len(items) - 1; i >= 0; i-- {
		if t := items[i].Tool; t != nil {
			return first(lastTool(t.Children), t)
		}
	}
	return nil
}

func agentMember(t *Tool) *Member {
	in := decode[struct {
		Tool                      string `json:"_toolName"`
		Agent, Prompt             *string
		Description, SubagentType string
	}](t.RawInput)
	if t.ToolName != "Agent" && t.ToolName != "Task" && !agentTitle.MatchString(t.Title) && in.Tool != "task" && !(t.Kind == "think" && in.Agent != nil && in.Prompt != nil) {
		return nil
	}
	status := cmp.Or(map[string]string{"completed": "done", "pending": "queued", "failed": "failed"}[t.Status], "working")
	return &Member{
		Key:        t.ID,
		ToolCallID: t.ID,
		Label:      cmp.Or(in.Description, strings.TrimSpace(agentTitle.ReplaceAllString(t.Title, "")), t.Title),
		AgentName:  cmp.Or(value(t.Input.SubagentType), in.SubagentType, value(in.Agent), "Agent"),
		Status:     status,
		Activity:   value(lastTool(t.Children)).Title,
		Phase:      -1,
		Attempt:    1,
		StartedAt:  t.StartedAt,
		EndedAt:    t.EndedAt,
	}
}

func subMember(a p.SubagentInfo, tool string) Member {
	status := cmp.Or(map[p.SubagentStatus]string{"starting": "working", "closed": "done", "cancelled": "stopped"}[a.Status], string(a.Status))
	return Member{
		Key:        a.ID,
		SubagentID: a.ID,
		AgentID:    a.AgentID,
		AgentName:  a.AgentName,
		Label:      a.Title,
		Status:     status,
		Activity:   value(a.Activity),
		Branch:     value(a.Branch),
		StartedAt:  a.StartedAt,
		EndedAt:    a.EndedAt,
		Phase:      -1,
		Attempt:    1,
		ToolCallID: tool,
	}
}

func (s *State) Swarms() []Swarm {
	var runs []Swarm
	id, title := "start", ""
	var agents, subs []Member
	byID := map[string]p.SubagentInfo{}
	for _, a := range s.Subagents {
		byID[a.ID] = a
	}
	claimed := map[string]bool{}
	group := func(source string, ms []Member) {
		if len(ms) < 2 {
			return
		}
		slices.SortStableFunc(ms, func(a, b Member) int { return cmp.Compare(a.StartedAt, b.StartedAt) })
		kind := source
		if source == "agents" {
			kind = cmp.Or(value(s.Agent).Name, "Agent") + " agents"
			for i := range ms {
				ms[i].AgentID = value(s.Agent).ID
			}
		}
		r := Swarm{ID: source + ":" + id, Source: source, Title: cmp.Or(title, fmt.Sprintf("%d %s", len(ms), kind)), Members: ms, Status: OverallStatus(ms, false)}
		r.bounds()
		if Live(r.Status) {
			r.EndedAt = nil
		}
		runs = append(runs, r)
	}
	flush := func() { group("agents", agents); group("subagents", subs); agents = nil; subs = nil }
	var workflows []Swarm
	for _, it := range s.Items {
		if it.Kind == "user" && !strings.HasPrefix(it.Text, p.UpdateTag) && !strings.HasPrefix(it.Text, p.BackgroundTag) {
			flush()
			id = it.ID
			body := it.Text
			if strings.HasPrefix(body, p.ParentTag) {
				body = ParentBody(body)
			}
			title = strings.TrimSpace(strings.SplitN(strings.TrimSpace(body), "\n", 2)[0])
		}
		t := it.Tool
		if t == nil {
			continue
		}
		if t.IsWorkflow() {
			workflows = append(workflows, s.WorkflowSwarm(t))
		} else if m := agentMember(t); m != nil {
			agents = append(agents, *m)
		} else if t.IsSpawn() {
			if a, ok := byID[t.SpawnedID()]; ok {
				claimed[a.ID] = true
				subs = append(subs, subMember(a, t.ID))
			}
		}
	}
	flush()
	id, title = "other", ""
	for _, a := range s.Subagents {
		if !claimed[a.ID] {
			subs = append(subs, subMember(a, ""))
		}
	}
	flush()
	runs = append(workflows, runs...)
	slices.SortStableFunc(runs, func(a, b Swarm) int { return cmp.Compare(b.StartedAt, a.StartedAt) })
	return runs
}
