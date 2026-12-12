package state

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

const progress = `Review the diff

Last activity: verify:a

12,000 tokens · 9 tool calls · 40s

**Review**
- bugs: done · 8,000 tokens · 5 tool calls · 20s
- perf: failed (attempt 2) · 1,000 tokens · 1 tool call · 4s

**Verify**
- verify:a: running · 3,000 tokens · 3 tool calls · 12s · Bash: pnpm test · --run

**Report**
- not started`

func wf(text string) *Tool {
	return &Tool{Title: "Workflow", ID: "wf", Content: []ToolContent{{Type: "content", Content: Block{Type: "text", Text: text}}}}
}

func wfUpdate(text string) p.MainUpdate {
	raw, _ := p.Marshal([]any{map[string]any{"type": "content", "content": map[string]string{"type": "text", "text": text}}})
	return p.MainUpdate{Update: p.SessionUpdate{SessionUpdate: "tool_call", Title: p.Ptr("Workflow"), ToolCallID: "wf", Content: raw, RawInput: []byte(`{"script":"export const meta = {name:'probe', phases:[{title:'One'}]}"}`)}}
}

func TestSwarms(t *testing.T) {
	t.Run("reads the phases and agents of Claude's workflow progress", func(t *testing.T) {
		w := ParseWorkflowText(progress)
		eq(t, w.Summary, "Review the diff")
		eq(t, value(w.Tokens), 12000.)
		eq(t, w.Phases, []string{"Review", "Verify", "Report"})
		eq(t, len(w.Members), 3)
		eq(t, w.Members[0].Status, "done")
		eq(t, value(w.Members[0].Tokens), 8000.)
		eq(t, w.Members[1].Attempt, 2)
		eq(t, value(w.Members[1].ToolCalls), 1.)
		eq(t, w.Members[2].Activity, "Bash: pnpm test · --run")
		eq(t, w.Members[2].Phase, 1)
	})
	t.Run("reads a workflow script's name, description and phases before any progress", func(t *testing.T) {
		w := ScriptMeta("export const meta = {name:'review',description:\"Find bugs, then verify them\", phases:[{title:'Review',detail:'name: nope'},{title:`Verify`}]}")
		eq(t, w.Name, "review")
		eq(t, w.Description, "Find bugs, then verify them")
		eq(t, w.Phases, []string{"Review", "Verify"})
	})
	t.Run("a workflow agent keeps the time it was first seen and ends when it settles", func(t *testing.T) {
		w := Workflow{}.Advance(wf("**One**\n- a: running · 3s"), 10000)
		eq(t, w.Members[0].StartedAt, int64(7000))
		eq(t, w.Members[0].EndedAt == nil, true)
		w = w.Advance(wf("**One**\n- a: done · 8s"), 20000)
		eq(t, value(w.Members[0].EndedAt), int64(15000))
		eq(t, w.Advance(wf("Result"), 21000).Members, w.Members)
	})
	t.Run("subagents and agent calls of one prompt form a run; wake-ups stay in it", func(t *testing.T) {
		s := play()
		for i, id := range []string{"block:a", "block:b", "block:c"} {
			s.Items = append(s.Items, Item{Kind: "user", ID: []string{"u1", "u2", "u3"}[i], Text: []string{"Review this branch\nwith detail", "<subagent-update>\nSubagent finished", "Next thing"}[i]}, Item{Kind: "tool", Tool: &Tool{ID: []string{"s1", "s2", "s3"}[i], Title: "mcp__claudesaurus__spawn_subagent", Output: p.Ptr("Started subagent " + id)}})
			s.Subagents = append(s.Subagents, p.SubagentInfo{ID: id, Title: id, Status: []p.SubagentStatus{"done", "asking", "working"}[i], StartedAt: int64(i + 1)})
		}
		a := s.Swarms()
		eq(t, len(a), 1)
		eq(t, a[0].Title, "Review this branch")
		eq(t, a[0].ID, "subagents:u1")
		eq(t, a[0].Status, "asking")
		eq(t, a[0].Members[1].ToolCallID, "s2")
	})
	t.Run("parallel agent calls from Claude, Cursor and OpenCode each make a run", func(t *testing.T) {
		s := play()
		for _, pair := range [][]Tool{{{ToolName: "Agent", RawInput: []byte(`{"description":"Find uses"}`)}, {Title: "a2", ToolName: "Task"}}, {{Title: "Task: Read docs"}, {Title: "Task: Fix lint"}}, {{Kind: "think", RawInput: []byte(`{"agent":"explore","prompt":"x","description":"Map"}`)}, {Title: "o2", Kind: "think", RawInput: []byte(`{"agent":"general","prompt":"y"}`)}}} {
			s.Apply(user)
			for _, a := range pair {
				s.Items = append(s.Items, Item{Kind: "tool", Tool: &a})
			}
		}
		a := s.Swarms()
		eq(t, len(a), 3)
		for i, w := range []string{"Find uses", "Read docs", "Map"} {
			eq(t, a[i].Members[0].Label, w)
		}
		eq(t, a[2].Members[1].AgentName, "general")
	})
	t.Run("a workflow call is a run that the end of the turn does not fail", func(t *testing.T) {
		s := play(session, user, start, wfUpdate(progress), end)
		a := s.Swarms()[0]
		eq(t, a.ID, "workflow:wf")
		eq(t, a.Title, "probe")
		eq(t, a.Status, "working")
		eq(t, len(a.Phases), 3)
		eq(t, len(a.Members), 3)
	})
	t.Run("a workflow launched in the background runs until its report ends it", func(t *testing.T) {
		s := play(session, wfUpdate("Workflow launched in background."), end)
		eq(t, s.Swarms()[0].Status, "working")
		r := p.WorkflowReport{Status: "running", StartedAt: p.Ptr(1500.), Phases: []string{"One"}, Agents: []p.WorkflowAgentReport{{Label: "count:ui", Phase: p.Ptr("One"), State: "working"}}}
		s.Apply(p.MainWorkflowRun{ToolCallID: "wf", Report: r})
		eq(t, s.Swarms()[0].Members[0].Phase, 0)
		r.Status = "completed"
		r.EndedAt = p.Ptr(9000.)
		s.Apply(p.MainWorkflowRun{ToolCallID: "wf", Report: r})
		a := s.Swarms()[0]
		eq(t, a.Status, "done")
		eq(t, value(a.EndedAt), int64(9000))
		eq(t, a.StartedAt, int64(1500))
	})
}
