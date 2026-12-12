package state

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

func TestSubagents(t *testing.T) {
	t.Run("the chat reads back the update it sends the agent", func(t *testing.T) {
		rows := play().UpdateRows(`<subagent-update>
Subagent "Fix "the" tests" (Codex, block:a-1) finished
All green.
Subagent "Audit" (Codex, block:b-2) failed
Subagent "Docs" (Codex, block:c-3) was closed
Subagent "Tests" (Codex, block:d-4) is waiting
Subagent "Neon worker" (Codex, block:f-6) asks: Tabs or spaces?

Answer it with message_subagent`)
		eq(t, len(rows), 5)
		for i, status := range []string{"done", "failed", "closed", "blocked", "asking"} {
			eq(t, rows[i].Status, status)
			eq(t, rows[i].AgentName, "Codex")
		}
		eq(t, rows[0].Title, `Fix "the" tests`)
		eq(t, rows[4].Question, "Tabs or spaces?")
	})
	t.Run("knows the spawn and message calls by every agent's name and MCP wrapper", func(t *testing.T) {
		for _, a := range []Tool{{ToolName: "mcp__claudesaurus__spawn_subagent"}, {Title: "mcp.claudesaurus.spawn_subagent"}, {Title: "claudesaurus_spawn_subagent"}, {Title: "claudesaurus/spawn_subagent"}, {RawInput: []byte(`{"ServerName":"claudesaurus","ToolName":"spawn_subagent","Arguments":{"title":"Review","agent":"claude"}}`)}} {
			eq(t, a.IsSpawn(), true)
		}
		eq(t, (&Tool{RawInput: []byte(`{"serverName":"claudesaurus","toolName":"message_subagent","arguments":{"id":"block:1","text":"hi"}}`)}).IsMessage(), true)
		eq(t, (&Tool{Title: "Bash"}).IsSpawn(), false)
	})
	t.Run("ToolOutputSchema unwraps direct MCP content and result/output objects", func(t *testing.T) {
		for raw, id := range map[string]string{`{"content":[{"type":"text","text":"Started subagent block:abc-123"}]}`: "block:abc-123", `{"result":"Started subagent block:def-456"}`: "block:def-456", `{"output":"Started subagent block:ghi-789"}`: "block:ghi-789"} {
			a := Tool{Output: p.ParseToolOutput([]byte(raw))}
			eq(t, a.SpawnedID(), id)
		}
	})
}
