package agent

import (
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// src/shared/guardian.test.ts, case for case.

func review(t *testing.T, text, toolCallID string) string {
	t.Helper()
	content, err := protocol.Marshal([]any{protocol.Object{
		{Key: "type", Value: "content"},
		{Key: "content", Value: protocol.Object{{Key: "type", Value: "text"}, {Key: "text", Value: text}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	label, detail, ok := GuardianReview(protocol.SessionUpdate{SessionUpdate: "tool_call_update", ToolCallID: toolCallID, Content: content})
	if !ok {
		return "null"
	}
	return label + ": " + detail
}

func TestCodexReviewsShowTheActionWhileRunningAndTheVerdictWhenSettled(t *testing.T) {
	const id = "guardian_assessment:1"
	equal(t, review(t, "Status: In progress\nAction: exec pnpm check", id), "Reviewing: exec pnpm check")
	equal(t, review(t, "Status: Approved\nAction: exec pnpm check\nRisk: low", id), "Approved: exec pnpm check")
	equal(t, review(t, "Status: Denied\nAction: MCP search on docs\nRationale: unavailable", id), "Denied: MCP search on docs")
}

func TestOrdinaryToolOutputAndReviewsWithoutAnActionKeepTheirOriginalSummaries(t *testing.T) {
	equal(t, review(t, "Status: Approved\nAction: exec ls", "shell:1"), "null")
	equal(t, review(t, "Status: Denied\nRationale: no\nAction: exec ls", "guardian_assessment:1"), "null")
	// An action that is only blank space is none, and a line may end with a carriage return.
	equal(t, review(t, "Status: Approved\nAction:   ", "guardian_assessment:1"), "null")
	equal(t, review(t, "Status: Timed out\r\nAction:  exec ls \r\nRisk: low", "guardian_assessment:1"), "Timed out: exec ls")
}
