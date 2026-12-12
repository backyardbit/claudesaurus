package agent

import (
	"regexp"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// src/shared/guardian.ts: Codex's adapter gives every review of an action by its Guardian the
// same title, and says what is reviewed, and the verdict, in the tool call's text.

var guardianText = regexp.MustCompile(`^Status: (In progress|Approved|Denied|Aborted|Timed out)\r?\nAction: ([^\n\r\x{2028}\x{2029}]+)`)

// GuardianReview reads a tool call that is such a review: a label, "Reviewing" while it runs
// and the verdict once it has one, and the action reviewed. It reports false for any other tool
// call, and for a review whose text names no action right after its status.
func GuardianReview(update protocol.SessionUpdate) (label, detail string, ok bool) {
	if !strings.HasPrefix(update.ToolCallID, "guardian_assessment:") {
		return "", "", false
	}
	for _, text := range update.ContentTexts() {
		match := guardianText.FindStringSubmatch(text)
		if match == nil {
			continue
		}
		if detail := jsfmt.Trim(match[2]); detail != "" {
			if match[1] == "In progress" {
				return "Reviewing", detail, true
			}
			return match[1], detail, true
		}
	}
	return "", "", false
}
