package state

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type Workflow struct {
	Name, Description, Summary string
	Tokens, ToolCalls          *float64
	Phases                     []string
	Members                    []Member
	Status                     p.WorkflowStatus
	StartedAt, EndedAt         *int64
}

// Phase is a zero-based index, or -1 outside any phase.
type Member struct {
	Key, Label, AgentID, AgentName, Status, Activity, SubagentID, ToolCallID, Branch string
	Phase, Attempt                                                                   int
	StartedAt                                                                        int64
	EndedAt, Duration                                                                *int64
	Tokens, ToolCalls                                                                *float64
}

func (t *Tool) IsWorkflow() bool {
	return t.ToolName == "Workflow" || t.Title == "Workflow" || strings.HasPrefix(t.Title, "Workflow:")
}

var rx = regexp.MustCompile

func capture(r *regexp.Regexp, s string) string {
	if m := r.FindStringSubmatch(s); len(m) > 1 {
		return m[1]
	}
	return ""
}

func balanced(s string, r *regexp.Regexp, open, close byte) string {
	loc := r.FindStringIndex(s)
	if loc == nil {
		return ""
	}
	start := loc[1] - 1
	depth := 0
	for i := start; i < len(s); i++ {
		switch s[i] {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}

var fieldPattern = rx("\\b(name|title|description)\\s*:\\s*('(?:[^'\\\\]|\\\\.)*'|\"(?:[^\"\\\\]|\\\\.)*\"|`(?:[^`\\\\]|\\\\.)*`)")

func ScriptMeta(script string) Workflow {
	var w Workflow
	meta := balanced(script, rx(`export\s+const\s+meta\s*=\s*\{`), '{', '}')
	list := balanced(meta, rx(`\bphases\s*:\s*\[`), '[', ']')
	for _, f := range fieldPattern.FindAllStringSubmatch(list, -1) {
		if f[1] == "title" {
			w.Phases = append(w.Phases, f[2][1:len(f[2])-1])
		}
	}
	for _, f := range fieldPattern.FindAllStringSubmatch(strings.Replace(meta, list, "[]", 1), -1) {
		v := f[2][1 : len(f[2])-1]
		switch f[1] {
		case "name":
			w.Name = cmp.Or(w.Name, v)
		case "description":
			w.Description = cmp.Or(w.Description, v)
		}
	}
	return w
}

var (
	usageLine = rx(`^([\d,]+) tokens · ([\d,]+) tool calls · (\d+)s$`)
	agentLine = rx(`^(.*): ([\w-]+)(?: \(attempt (\d+)\))?$`)
	phaseLine = rx(`^\*\*(.+)\*\*$`)
	metric    = rx(`^([\d,]+)( tokens| tool calls?|s)$`)
	launched  = rx(`(?m)^Workflow launched in background\.`)
)

func count(s string) int { n, _ := strconv.Atoi(strings.ReplaceAll(s, ",", "")); return n }
func ParseWorkflowText(text string) Workflow {
	var w Workflow
	for i, part := range rx(`\n{2,}`).Split(strings.TrimSpace(text), -1) {
		section := strings.TrimSpace(part)
		lines := strings.Split(section, "\n")
		bullets := true
		for j, l := range lines {
			lines[j] = strings.TrimSpace(l)
			bullets = bullets && strings.HasPrefix(lines[j], "- ")
		}
		phase := -1
		if title := capture(phaseLine, lines[0]); title != "" {
			phase = len(w.Phases)
			w.Phases = append(w.Phases, title)
			lines = lines[1:]
		} else if !bullets {
			if m := usageLine.FindStringSubmatch(section); m != nil {
				w.Tokens = p.Ptr(float64(count(m[1])))
				w.ToolCalls = p.Ptr(float64(count(m[2])))
			} else if i == 0 && !strings.HasPrefix(section, "Last activity: ") {
				w.Summary = section
			}
			continue
		}
		for _, l := range lines {
			if !strings.HasPrefix(l, "- ") {
				continue
			}
			parts := strings.Split(l[2:], " · ")
			m := agentLine.FindStringSubmatch(parts[0])
			if m == nil {
				continue
			}
			key := "-"
			if phase >= 0 {
				key = strconv.Itoa(phase)
			}
			a := Member{Key: key + ":" + m[1], Label: m[1], Phase: phase, Attempt: count(cmp.Or(m[3], "1")), Status: "working"}
			switch strings.ToLower(m[2]) {
			case "done", "completed":
				a.Status = "done"
			case "failed", "error":
				a.Status = "failed"
			case "cancelled", "stopped", "killed":
				a.Status = "stopped"
			}
			var other []string
			for _, part := range parts[1:] {
				v := metric.FindStringSubmatch(part)
				if v == nil {
					other = append(other, part)
					continue
				}
				n := count(v[1])
				switch v[2] {
				case "s":
					a.Duration = p.Ptr(int64(n) * 1000)
				case " tokens":
					a.Tokens = p.Ptr(float64(n))
				default:
					a.ToolCalls = p.Ptr(float64(n))
				}
			}
			a.Activity = strings.Join(other, " · ")
			w.Members = append(w.Members, a)
		}
	}
	return w
}

func (w Workflow) sorted() Workflow {
	slices.SortStableFunc(w.Members, func(a, b Member) int { return cmp.Compare(a.Phase, b.Phase) })
	return w
}

func (w Workflow) Advance(t *Tool, now int64) Workflow {
	in := decode[struct{ Name, Title, Description, Script string }](t.RawInput)
	meta := ScriptMeta(in.Script)
	w.Name = cmp.Or(in.Name, meta.Name, in.Title, w.Name)
	w.Description = cmp.Or(in.Description, meta.Description, w.Description)
	text := strings.Join(t.Texts(), "\n\n")
	var snap Workflow
	if launched.MatchString(text) {
		w.Status = cmp.Or(w.Status, p.WorkflowRunning)
	} else {
		snap = ParseWorkflowText(text)
	}
	if len(snap.Phases) > 0 {
		w.Phases = snap.Phases
	} else if len(w.Phases) == 0 {
		w.Phases = meta.Phases
	}
	w.Summary = cmp.Or(snap.Summary, w.Summary)
	w.Tokens = first(snap.Tokens, w.Tokens)
	w.ToolCalls = first(snap.ToolCalls, w.ToolCalls)
	old := map[string]Member{}
	for _, m := range w.Members {
		old[m.Key] = m
	}
	seen := map[string]bool{}
	for i := range snap.Members {
		m := &snap.Members[i]
		seen[m.Key] = true
		prev, ok := old[m.Key]
		same := ok && m.Attempt <= prev.Attempt
		m.StartedAt = now - value(m.Duration)
		if same {
			m.StartedAt = prev.StartedAt
		}
		if m.Status != "working" {
			end := now
			if m.Duration != nil {
				end = min(end, m.StartedAt+*m.Duration)
			}
			m.EndedAt = &end
			if same {
				m.EndedAt = first(prev.EndedAt, m.EndedAt)
			}
		}
	}
	var members []Member
	for _, m := range w.Members {
		if !seen[m.Key] {
			members = append(members, m)
		}
	}
	w.Members = append(members, snap.Members...)
	return w.sorted()
}

func timestamp(v *float64) *int64 {
	if v == nil {
		return nil
	}
	return p.Ptr(int64(*v))
}

func add(a, b *float64) *float64 {
	if b == nil {
		return a
	}
	return p.Ptr(value(a) + *b)
}

func (w Workflow) Report(r p.WorkflowReport) Workflow {
	for _, phase := range r.Phases {
		if !slices.Contains(w.Phases, phase) {
			w.Phases = append(w.Phases, phase)
		}
	}
	w.Name = cmp.Or(w.Name, value(r.Name))
	w.Description = cmp.Or(w.Description, value(r.Description))
	w.StartedAt = first(timestamp(r.StartedAt), w.StartedAt)
	w.EndedAt = timestamp(r.EndedAt)
	w.Status = r.Status
	w.Members = nil
	var tokens, calls *float64
	for _, a := range r.Agents {
		m := Member{
			Key:       cmp.Or(value(a.Phase), "-") + ":" + a.Label,
			Label:     a.Label,
			Phase:     -1,
			Attempt:   int(a.Attempt),
			Tokens:    a.Tokens,
			ToolCalls: a.ToolCalls,
			Activity:  value(a.Activity),
			Status:    string(a.State),
			StartedAt: int64(value(first(a.StartedAt, r.StartedAt))),
			EndedAt:   timestamp(a.EndedAt),
		}
		if a.Phase != nil {
			m.Phase = slices.Index(w.Phases, *a.Phase)
		}
		if a.StartedAt != nil && a.EndedAt != nil {
			m.Duration = p.Ptr(int64(*a.EndedAt - *a.StartedAt))
		}
		tokens = add(tokens, m.Tokens)
		calls = add(calls, m.ToolCalls)
		w.Members = append(w.Members, m)
	}
	w.Tokens = first(tokens, w.Tokens)
	w.ToolCalls = first(calls, w.ToolCalls)
	return w.sorted()
}
