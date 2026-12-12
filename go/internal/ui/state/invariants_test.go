package state

import (
	"fmt"
	"math"
	"slices"
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

func seeded(seed int) func(int) int {
	x := float64(seed)
	return func(n int) int { x = math.Mod(x*1103515245+12345, 2147483648); return int(x / 2147483648 * float64(n)) }
}

func recording(steer bool) (*State, *[]string) {
	var sent []string
	s := New(func(m p.UiMessage) {
		switch d := m.(type) {
		case p.UiPrompt:
			sent = append(sent, d.Text)
		case p.UiSteer:
			sent = append(sent, d.Text)
		}
	})
	s.Apply(session)
	s.Session.Features.Steer = steer
	return s, &sent
}

func allItems(items []Item) []Item {
	var a []Item
	for _, it := range items {
		a = append(a, it)
		if it.Tool != nil {
			a = append(a, allItems(it.Tool.Children)...)
		}
	}
	return a
}

func traces(check func(*State)) {
	for seed := 1; seed <= 300; seed++ {
		pick := seeded(seed)
		s := play(session)
		for range 1 + pick(40) {
			var u p.SessionUpdate
			if pick(3) == 0 {
				u.Meta = []byte(fmt.Sprintf(`{"claudeCode":{"parentToolUseId":"t%d"}}`, pick(4)))
			}
			text := "hm"
			switch pick(10) {
			case 0:
				s.Apply(user)
				continue
			case 9:
				s.Apply(start)
				continue
			case 1:
				u.SessionUpdate = "agent_message_chunk"
				u.MessageID = p.Ptr(fmt.Sprint("m", pick(2)))
				text = "a"
				if pick(5) == 0 {
					text = ""
				}
			case 2:
				u.SessionUpdate = "agent_thought_chunk"
			case 3, 4:
				u.SessionUpdate = "tool_call"
				if pick(5) != 0 {
					u.Status = p.Ptr([]string{"pending", "in_progress", "completed", "failed"}[pick(4)])
				}
				u.ToolCallID = fmt.Sprint("t", pick(4))
				u.Title = &u.ToolCallID
			case 5:
				u.SessionUpdate = "notice"
				u.Title = p.Ptr("note")
			case 6:
				u.SessionUpdate = "user_message_chunk"
				if pick(2) != 0 {
					u.MessageID = p.Ptr(fmt.Sprint("u", pick(2)))
				}
				text = "hi"
				if pick(3) == 0 {
					text = " "
				}
			case 7:
				s.Apply(end)
				continue
			default:
				s.Apply(p.MainError{Message: "boom"})
				continue
			}
			if !u.IsToolCall() {
				u.Content = []byte(fmt.Sprintf(`{"type":"text","text":%q}`, text))
			}
			s.Apply(p.MainUpdate{Update: u})
		}
		check(s)
	}
}

func checkPrompts(t *testing.T, fold bool) {
	traces(func(s *State) {
		for _, id := range []string{"t0", "t1", "t2", "t3", "t9"} {
			req := []p.MainPermissionRequest{{ToolCall: p.ToolCallUpdate{ToolCallID: id}}}
			n := len(LoosePermissions(s.Items, req))
			for _, turn := range SplitTurns(s.Items) {
				hidden := FoldedItems(turn, req, nil)
				for _, it := range turn {
					if !fold || !hidden[it.ID] {
						for _, x := range allItems([]Item{it}) {
							if x.Tool != nil && x.ID == id {
								n++
							}
						}
					}
				}
			}
			eq(t, n, 1)
		}
	})
}

func TestInvariants(t *testing.T) {
	t.Run("Items.turnEnded_settles_every_call: a turn's end leaves no call running and no thought open, at any depth", func(t *testing.T) {
		traces(func(s *State) {
			s.Apply(start)
			s.Apply(end)
			for _, it := range allItems(s.Items) {
				if it.Tool != nil {
					eq(t, it.Tool.Settled(), true)
				}
				if it.Kind == "thought" {
					eq(t, it.EndedAt != nil, true)
				}
			}
		})
	})
	t.Run("Items.onlyLastOpen_preserved: only the last top-level item can be an open thought", func(t *testing.T) {
		traces(func(s *State) {
			for i, it := range s.Items {
				if it.Kind == "thought" && i < len(s.Items)-1 {
					eq(t, it.EndedAt != nil, true)
				}
			}
		})
	})
	t.Run("Items: a prompt that fails while thinking ends its thought", func(t *testing.T) {
		s := play(session, user, start, thought, p.MainError{Message: "boom"}, end)
		eq(t, s.Items[1].EndedAt != nil, true)
	})
	t.Run("Items.turnEnded_closes_every_thought: a turn's end closes a subagent's thought", func(t *testing.T) {
		s := play(session, user, start, call, up(`{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"hm"},"_meta":{"claudeCode":{"parentToolUseId":"agent"}}}`), end)
		eq(t, s.Items[1].Tool.Children[0].EndedAt != nil, true)
	})
	t.Run("Items.ids_stay_unique: call ids are unique keys, whatever order calls arrive in", func(t *testing.T) {
		traces(func(s *State) {
			ids := map[string]bool{}
			for _, it := range allItems(s.Items) {
				if it.Tool != nil {
					eq(t, ids[it.ID], false)
					ids[it.ID] = true
				}
			}
		})
	})
	t.Run("Items.ids_stay_unique: a subagent's call that comes before its parent keeps one card", func(t *testing.T) {
		s := play(inner, call, complete, up(`{"sessionUpdate":"tool_call","toolCallId":"agent","_meta":{"claudeCode":{"parentToolUseId":"agent"}}}`))
		eq(t, len(allItems(s.Items)), 2)
		eq(t, FindTool(s.Items, "inner").Status, "completed")
	})
	t.Run("Items.fold_keeps_prompts: folding finished turns still draws every prompt once", func(t *testing.T) {
		checkPrompts(t, true)
	})
	t.Run("Items.each_prompt_drawn_once: every prompt is drawn once", func(t *testing.T) {
		checkPrompts(t, false)
	})
	t.Run("Session: turn messages of another session are ignored", func(t *testing.T) {
		eq(t, play(session, start, p.MainTurnEnded{SessionID: "old", StopReason: "cancelled"}).Running, true)
		eq(t, play(session, p.MainTurnStarted{SessionID: "old"}).Running, false)
	})
	t.Run("Session.page_lists_pending: the page lists exactly the prompts main waits on", func(t *testing.T) {
		for seed := 1; seed <= 300; seed++ {
			pick := seeded(seed)
			s := play(session)
			var pending []string
			next := 0
			for range 40 {
				op := pick(4)
				switch op {
				case 0:
					next++
					id := fmt.Sprint(next)
					pending = append(pending, id)
					s.Apply(p.MainPermissionRequest{RequestID: id})
				case 1:
					id := fmt.Sprint(1 + pick(next+1))
					pending = slices.DeleteFunc(pending, func(x string) bool { return id == x })
					s.Apply(p.MainPermissionClosed{RequestID: id})
				default:
					for _, id := range pending {
						s.Apply(p.MainPermissionClosed{RequestID: id})
					}
					pending = nil
					if op == 3 {
						s.Apply(session)
					}
				}
				eq(t, len(s.Permissions), len(pending))
				for i, id := range pending {
					eq(t, s.Permissions[i].RequestID, id)
				}
			}
		}
	})
	t.Run("Session.drafts_conserved: every draft sent is queued, sent once, or removed by the user", func(t *testing.T) {
		for seed := 1; seed <= 200; seed++ {
			pick := seeded(seed)
			s, sent := recording(pick(2) == 0)
			var submitted, removed []string
			for step := range 30 {
				op := pick(7)
				n := len(s.Queue)
				switch {
				case op == 0:
					id := fmt.Sprint(step)
					submitted = append(submitted, id)
					s.Send(Draft{Text: id}, pick(3) == 0)
				case op == 1 && n > 0:
					i := pick(n)
					removed = append(removed, s.Queue[i].Text)
					s.Unqueue(i)
				case op == 2 && n > 0:
					s.SendQueuedNow(pick(n))
				case op == 3:
					s.Apply(start)
				case op == 4:
					if pick(2) == 0 {
						s.Apply(end)
					} else {
						s.Apply(cancelled)
					}
				case op == 5:
					s.NewSession()
				default:
					s.Apply(p.MainSession{Session: *s.Session})
				}
				a := append(slices.Clone(*sent), removed...)
				for _, d := range s.Queue {
					a = append(a, d.Text)
				}
				slices.Sort(a)
				slices.Sort(submitted)
				eq(t, slices.Equal(a, submitted), true)
			}
		}
	})
	t.Run("Session: a new session keeps the drafts queued behind the turn", func(t *testing.T) {
		s := play(session, start)
		s.Send(Draft{Text: "queued"}, false)
		s.Apply(session)
		eq(t, s.Queue[0].Text, "queued")
	})
	t.Run("Session.no_send_while_switching: no draft is sent between /new and its session", func(t *testing.T) {
		for seed := 1; seed <= 200; seed++ {
			pick := seeded(seed)
			s, sent := recording(pick(2) == 0)
			s.Apply(start)
			s.Send(Draft{Text: "queued"}, false)
			s.NewSession()
			for i := range 10 {
				switch pick(4) {
				case 0:
					s.Send(Draft{Text: fmt.Sprint(i)}, pick(2) == 0)
				case 1:
					s.SendQueuedNow(0)
				case 2:
					s.Apply(end)
				case 3:
					s.Apply(start)
				}
			}
			eq(t, len(*sent), 0)
			s.Apply(session)
			eq(t, s.Queue[0].Text, "queued")
		}
	})
	t.Run("Session.no_send_on_cancel: stopping a turn leaves queued drafts in the queue", func(t *testing.T) {
		s, sent := recording(false)
		s.Apply(start)
		s.Send(Draft{Text: "queued"}, false)
		s.Cancel()
		s.Apply(cancelled)
		eq(t, len(*sent), 0)
		eq(t, s.Running, false)
		eq(t, s.Queue[0].Text, "queued")
		s.SendQueuedNow(0)
		eq(t, *sent, []string{"queued"})
		eq(t, len(s.Queue), 0)
	})
	t.Run("Session: feedback on a rejected plan is sent once the stopped turn ends, ahead of the queue", func(t *testing.T) {
		s, sent := recording(false)
		s.Apply(start)
		s.Send(Draft{Text: "queued"}, false)
		s.AnswerPermission("r1", p.Ptr("reject"), " Use SQLite instead ")
		eq(t, len(*sent), 0)
		s.Apply(cancelled)
		eq(t, *sent, []string{"Use SQLite instead"})
		eq(t, s.Queue[0].Text, "queued")
	})
}
