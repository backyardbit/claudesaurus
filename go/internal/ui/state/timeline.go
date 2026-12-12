package state

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type Expansion map[string]bool

func (e Expansion) Toggle(key string) { e[key] = !e[key] }
func (e Expansion) Preview(id string) {
	e["preview:"+id] = !(e["preview:"+id] && e["tool:"+id])
	e["tool:"+id] = true
}

type Row struct {
	RunKey                               string // enclosing multi-item run (also set when no toggle is needed)
	Kind, ID, Label, Text, Key, Severity string
	Streaming, Expanded                  bool
	Images                               []p.PromptImage
	Blocks                               []CodeBlock
	Tool                                 *ToolView
	Swarm                                *Swarm
	Agents                               []AgentRow
	Children                             []Row
	Permissions                          []PermissionView
	Edits                                Edits
}

type AgentRow struct {
	ID, Title, AgentID, AgentName, Branch, Status, Label, Question, Activity, Verb, Tooltip string
	Disabled                                                                                bool
	ExitCode                                                                                *int
}

var updateLine = rx(`(?m)^Subagent "(.*)" \((.+?), (block:[\w-]+)\) (finished|failed|was closed|is waiting|asks:)`)
var bgLine = rx(`(?m)^Command "(.*)" \((.+?)\) (?:exited with code (-?\d+)|finished)\.`)

func StatusLabel(status string) string {
	return map[string]string{"starting": "Starting", "working": "Working", "blocked": "Needs you", "done": "Done", "failed": "Failed", "asking": "Asking", "cancelled": "Stopped", "closed": "Closed"}[status]
}

func (s *State) sub(id string) *p.SubagentInfo {
	for _, a := range s.Subagents {
		if a.ID == id {
			return &a
		}
	}
	return nil
}

func (s *State) UpdateRows(text string) []AgentRow {
	var rows []AgentRow
	for _, idx := range updateLine.FindAllStringSubmatchIndex(text, -1) {
		field := func(i int) string { return text[idx[i*2]:idx[i*2+1]] }
		status := cmp.Or(map[string]string{"finished": "done", "failed": "failed", "is waiting": "blocked", "asks:": "asking"}[field(4)], "closed")
		r := AgentRow{Title: field(1), AgentName: field(2), ID: field(3), Status: status, Label: StatusLabel(status)}
		a := s.sub(r.ID)
		r.Disabled = a == nil || a.Status == "closed"
		r.AgentID = value(a).AgentID
		r.Verb = cmp.Or(map[string]string{"blocked": "Needs you:", "asking": "Question from", "done": "Reply from"}[status], "Result of")
		if status == "asking" {
			q, _, _ := strings.Cut(text[idx[1]:], "\n\nAnswer it with message_subagent")
			r.Question = strings.TrimSpace(q)
		}
		rows = append(rows, r)
	}
	return rows
}

func BackgroundRows(text string) []AgentRow {
	var rows []AgentRow
	for _, m := range bgLine.FindAllStringSubmatch(text, -1) {
		r := AgentRow{Title: m[1], ID: m[2], Status: "done", Verb: "Finished:"}
		if m[3] != "" {
			r.ExitCode = p.Ptr(count(m[3]))
			r.Label = "exit " + m[3]
			if *r.ExitCode != 0 {
				r.Status = "failed"
			}
		}
		rows = append(rows, r)
	}
	return rows
}

func (s *State) agentRow(t *Tool) AgentRow {
	in := t.Args()
	r := AgentRow{ID: t.SpawnedID(), Title: cmp.Or(in.Title, "Subagent"), AgentID: in.Agent, AgentName: cmp.Or(in.Agent, "Subagent"), Status: "starting"}
	message := t.IsMessage() && !t.IsSpawn()
	if message {
		r.ID = in.ID
		r.Title = "subagent"
	}
	a := s.sub(r.ID)
	r.Disabled = a == nil || a.Status == "closed"
	if a != nil {
		r.Status = string(a.Status)
		r.Title = a.Title
		r.AgentID = a.AgentID
		r.AgentName = a.AgentName
		if value(a.Host) != "" {
			r.AgentName += " on " + *a.Host
		}
		r.Activity = value(a.Activity)
		r.Branch = strings.TrimPrefix(value(a.Branch), "claudesaurus/")
	} else if r.ID != "" {
		r.Status = "closed"
	} else if t.Status == "failed" {
		r.Status = "failed"
		r.Activity = strings.TrimSpace(t.Text())
	}
	if message {
		r.Status = "working"
		r.Verb = "Message to"
		r.Question = in.Text
		r.Tooltip = in.Text
		if t.Status == "failed" {
			r.Verb = "Could not message"
			r.Status = "failed"
			r.Tooltip = strings.TrimSpace(t.Text())
		}
		return r
	}
	r.Label = StatusLabel(r.Status)
	if r.Status == "done" && a != nil && value(a.EndedAt) != 0 {
		r.Label += " · " + FormatDuration(*a.EndedAt-a.StartedAt)
	}
	return r
}

func SplitTurns(items []Item) [][]Item {
	var out [][]Item
	for i, it := range items {
		if i == 0 || it.Kind == "user" {
			out = append(out, items[i:i+1:i+1])
		} else {
			j := len(out) - 1
			out[j] = items[i-len(out[j]) : i+1 : i+1]
		}
	}
	return out
}

func FoldRuns(items []Item, bg map[string]bool) [][]Item {
	var runs [][]Item
	prev := false
	for _, it := range items {
		t := it.Tool
		fold := it.Kind == "thought" || t != nil && !t.IsSpawn() && !t.IsMessage() && !bg[t.ID] && t.WrittenPage() == nil
		if !fold || !prev {
			runs = append(runs, nil)
		}
		i := len(runs) - 1
		runs[i] = append(runs[i], it)
		prev = fold
	}
	return runs
}

func holds(it Item, permissions []p.MainPermissionRequest) bool {
	t := it.Tool
	if t == nil || len(permissions) == 0 {
		return false
	}
	for _, r := range permissions {
		if r.ToolCall.ToolCallID == t.ID {
			return true
		}
	}
	if t.ShowsChildren() {
		for _, child := range t.Children {
			if holds(child, permissions) {
				return true
			}
		}
	}
	return false
}

func LoosePermissions(items []Item, requests []p.MainPermissionRequest) []p.MainPermissionRequest {
	var out []p.MainPermissionRequest
	for _, r := range requests {
		if !slices.ContainsFunc(items, func(it Item) bool { return holds(it, []p.MainPermissionRequest{r}) }) {
			out = append(out, r)
		}
	}
	return out
}

func FoldedItems(items []Item, ps []p.MainPermissionRequest, bg map[string]bool) map[string]bool {
	folded := map[string]bool{}
	answer := -1
	for i, it := range items {
		if it.Kind == "assistant" {
			answer = i
		}
	}
	for i, it := range items {
		if i == answer || i == 0 && it.Kind == "user" || it.Kind == "notice" || it.Kind == "error" || it.Kind == "compaction" {
			continue
		}
		if t := it.Tool; t != nil && (t.IsSpawn() || t.IsWorkflow() || bg[t.ID] || t.WrittenPage() != nil || holds(it, ps)) {
			continue
		}
		folded[it.ID] = true
	}
	return folded
}

func WorkedLabel(t *TurnTime) string {
	if t == nil || t.EndedAt == nil {
		if t != nil && t.Stopped {
			return "You stopped this response"
		}
		return "Worked"
	}
	d := FormatDuration(*t.EndedAt - t.StartedAt)
	if t.Stopped {
		return "You stopped after " + d
	}
	return "Worked for " + d
}

func TurnEdits(items []Item) Edits {
	files := map[string]bool{}
	var e Edits
	var visit func([]Item)
	visit = func(items []Item) {
		for _, it := range items {
			if t := it.Tool; t != nil {
				_, stats := t.Diff()
				if stats.Added+stats.Removed > 0 {
					files[cmp.Or(t.File(), t.ID)] = true
					e.Added += stats.Added
					e.Removed += stats.Removed
				}
				visit(t.Children)
			}
		}
	}
	visit(items)
	e.Files = len(files)
	return e
}

func (s *State) itemRow(it Item, stream bool, open Expansion) Row {
	r := Row{ID: it.ID, Kind: it.Kind, Text: it.Text, Severity: it.Severity, Images: it.Images, Key: it.Kind + ":" + it.ID, Streaming: stream}
	r.Expanded = open[r.Key]
	switch it.Kind {
	case "user":
		switch {
		case strings.HasPrefix(it.Text, p.UpdateTag):
			r.Kind = "subagent-update"
			r.Agents = s.UpdateRows(it.Text)
			r.Text = ""
		case strings.HasPrefix(it.Text, p.BackgroundTag):
			r.Kind = "background-update"
			r.Agents = BackgroundRows(it.Text)
			r.Text = ""
		case strings.HasPrefix(it.Text, p.ParentTag):
			r.Kind = "parent"
			r.Label = "From parent"
			r.Text = ParentBody(it.Text)
			r.Streaming = false
		}
	case "thought":
		r.Streaming = false
		r.Label = "Thinking…"
		if it.EndedAt != nil {
			r.Label = "Thought"
			if it.Timed {
				r.Label += " for " + FormatDuration(*it.EndedAt-it.StartedAt)
			}
		}
	case "notice":
		r.Label = it.Title
		r.Text = it.Description
	case "error":
		r.Text = it.Message
		r.Severity = "error"
	case "compaction":
		r.Label = cmp.Or(map[string]string{"in_progress": "Compacting the conversation…", "failed": "Compaction failed", "cancelled": "Compaction cancelled"}[it.Status], "Conversation compacted")
		r.Streaming = it.Status == "in_progress"
		r.Text = it.Error
		if it.Status == "failed" {
			r.Severity = "error"
		}
		if strings.TrimSpace(it.Summary) != "" {
			r.Children = []Row{{Kind: "summary", Label: "Summary", Text: NormalizeMath(it.Summary), Streaming: r.Streaming}}
		}
	case "tool":
		t := it.Tool
		switch {
		case t.IsSpawn():
			r.Kind = "spawn"
			r.Agents = []AgentRow{s.agentRow(t)}
		case t.IsWorkflow():
			r.Kind = "workflow"
			r.Swarm = p.Ptr(s.WorkflowSwarm(t))
			r.Label = r.Swarm.ProgressText()
		case t.IsMessage():
			r.Kind = "message"
			r.Agents = []AgentRow{s.agentRow(t)}
		default:
			v := s.ToolView(t, holds(it, s.Permissions), open)
			r.Tool = &v
			r.Label = v.Label
			r.Expanded = v.Expanded
			if v.Expanded && t.ShowsChildren() && !t.isCommand() && v.Proposal == "" {
				for j, c := range t.Children {
					r.Children = append(r.Children, s.itemRow(c, stream && j == len(t.Children)-1, open))
				}
			}
		}
		for _, req := range s.Permissions {
			if req.ToolCall.ToolCallID == it.ID {
				r.Permissions = append(r.Permissions, s.Permission(req))
			}
		}
	}
	if r.Kind == "assistant" || r.Kind == "thought" || r.Kind == "parent" {
		r.Text = NormalizeMath(r.Text)
		r.Blocks = CodeBlocks(r.Text, r.Streaming)
		for i := range r.Blocks {
			b := &r.Blocks[i]
			b.Key = fmt.Sprintf("source:%s:%d", it.ID, i)
			if b.Previewable && open[b.Key] {
				b.SourceSelected = true
				b.Preview = ""
				b.Placeholder = ""
			}
		}
	}
	return r
}

func (s *State) Timeline(open Expansion) []Row {
	var rows []Row
	bg := map[string]bool{}
	for _, c := range s.Background {
		bg[c.ID] = true
	}
	runs := func(items []Item, stream bool) {
		groups := FoldRuns(items, bg)
		for j, g := range groups {
			key := "run:" + g[0].ID
			shown := g
			expanded := open[key]
			if len(g) > 1 {
				noun := "tool call"
				if slices.ContainsFunc(g, func(it Item) bool { return it.Kind != "tool" }) {
					noun = "step"
				}
				if !expanded {
					shown = nil
					for i, it := range g {
						if i == len(g)-1 || holds(it, s.Permissions) {
							shown = append(shown, it)
						}
					}
				}
				hidden := len(g) - len(shown)
				if hidden > 0 || expanded {
					label := fmt.Sprintf("+%d previous %s%s", hidden, noun, plural(hidden))
					if expanded {
						label = "Show fewer " + noun + "s"
					}
					rows = append(rows, Row{Kind: "run", RunKey: key, Key: key, Expanded: expanded, Label: label})
				}
			}
			for i, it := range shown {
				row := s.itemRow(it, stream && j == len(groups)-1 && i == len(shown)-1, open)
				if len(g) > 1 {
					row.RunKey = key
				}
				rows = append(rows, row)
			}
		}
	}
	turns := SplitTurns(s.Items)
	for i, turn := range turns {
		if s.Running && i == len(turns)-1 {
			runs(turn, true)
			continue
		}
		fold := FoldedItems(turn, s.Permissions, bg)
		if len(fold) == 0 {
			runs(turn, false)
			continue
		}
		cut := slices.IndexFunc(turn, func(it Item) bool { return fold[it.ID] })
		runs(turn[:cut], false)
		id := turn[0].ID
		key := "turn:" + id
		rows = append(rows, Row{Kind: "fold", Key: key, Label: WorkedLabel(s.Turns[id]), Expanded: open[key]})
		var after []Item
		for _, it := range turn[cut:] {
			if open[key] || !fold[it.ID] {
				after = append(after, it)
			}
		}
		runs(after, false)
		if e := TurnEdits(turn); e.Files > 0 {
			rows = append(rows, Row{Kind: "edits", Edits: e, Label: fmt.Sprintf("%d file%s changed", e.Files, plural(e.Files))})
		}
	}
	for _, r := range LoosePermissions(s.Items, s.Permissions) {
		rows = append(rows, Row{Kind: "permission", Permissions: []PermissionView{s.Permission(r)}})
	}
	return rows
}
