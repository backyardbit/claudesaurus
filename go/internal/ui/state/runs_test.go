package state

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

func TestToolRuns(t *testing.T) {
	t.Run("calls and thoughts in a row share one run, and what was said stands between them", func(t *testing.T) {
		s := play(user, thought)
		for i, kind := range []string{"read", "edit", "edit", "execute", "execute", "execute"} {
			if i == 5 {
				s.Apply(assistant("Done.", "m"))
			}
			s.Apply(p.MainUpdate{Update: p.SessionUpdate{SessionUpdate: "tool_call", ToolCallID: string(rune('a' + i)), Kind: &kind}})
		}
		var lengths []int
		var flat []Item
		for _, run := range FoldRuns(s.Items, nil) {
			lengths = append(lengths, len(run))
			flat = append(flat, run...)
		}
		eq(t, lengths, []int{1, 6, 1, 1})
		eq(t, flat, s.Items)
	})
}
