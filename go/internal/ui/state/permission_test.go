package state

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

func proposal(raw string) string {
	return ProposalText(p.MainPermissionRequest{ToolCall: decode[p.ToolCallUpdate]([]byte(raw))})
}

func TestPermission(t *testing.T) {
	t.Run("a mode switch shows the plan it asks approval for", func(t *testing.T) {
		eq(t, proposal(`{"toolCallId":"t","kind":"switch_mode","title":"Approve Plan","content":[{"type":"content","content":{"type":"text","text":"## Plan\n\n- Add HELLO.md\n"}},{"type":"diff","newText":"x"}]}`), "## Plan\n\n- Add HELLO.md")
	})
	t.Run("other prompts, and a mode switch with nothing to show, have no plan", func(t *testing.T) {
		eq(t, proposal(`{"toolCallId":"t","kind":"switch_mode"}`), "")
		eq(t, proposal(`{"toolCallId":"t","kind":"execute","content":[{"type":"content","content":{"type":"text","text":"ls"}}]}`), "")
	})
}
