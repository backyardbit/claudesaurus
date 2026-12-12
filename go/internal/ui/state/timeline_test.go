package state

import (
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

var turn = []p.MainMessage{user, thought, assistant("Let me look.", "a"), call, inner, assistant("Found it.", "b"), p.MainError{Message: "Could not change model"}, permission}

func TestTimeline(t *testing.T) {
	t.Run("a finished turn folds its thoughts, calls and narration, and keeps its prompt, answer and errors", func(t *testing.T) {
		a := play(turn...).Items
		eq(t, FoldedItems(a, nil, nil), map[string]bool{a[1].ID: true, a[2].ID: true, "agent": true})
	})
	t.Run("a call holding a prompt or running in the background stays out of the fold", func(t *testing.T) {
		s := play(turn...)
		a := s.Items
		want := map[string]bool{a[1].ID: true, a[2].ID: true}
		eq(t, FoldedItems(a, s.Permissions, nil), want)
		eq(t, FoldedItems(a, nil, map[string]bool{"agent": true}), want)
	})
	t.Run("each prompt starts a turn", func(t *testing.T) {
		s := play(append(turn, turn...)...)
		a := SplitTurns(s.Items)
		eq(t, len(a), 2)
		eq(t, a[1][0].Kind, "user")
		eq(t, append(a[0], a[1]...), s.Items)
	})
	t.Run("the fold row says how long the turn took, and whether it was stopped", func(t *testing.T) {
		eq(t, WorkedLabel(nil), "Worked")
		eq(t, WorkedLabel(&TurnTime{EndedAt: p.Ptr(int64(72000))}), "Worked for 1m 12s")
		eq(t, WorkedLabel(&TurnTime{Stopped: true, EndedAt: p.Ptr(int64(38000))}), "You stopped after 38.0s")
	})
	t.Run("a prompt sits under its tool card", func(t *testing.T) {
		s := play(turn...)
		eq(t, len(LoosePermissions(s.Items, s.Permissions)), 0)
		eq(t, s.Timeline(nil)[2].Children[0].Permissions[0].RequestID, "p")
	})
}
