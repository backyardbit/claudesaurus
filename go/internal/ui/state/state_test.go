package state

import (
	"fmt"
	"reflect"
	"testing"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

func eq(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func play(messages ...p.MainMessage) *State {
	s := New(nil)
	var now int64 = 1000
	s.Now = func() int64 { return now }
	for _, m := range messages {
		s.Apply(m)
		now++
	}
	return s
}

func up(raw string) p.MainUpdate { return p.MainUpdate{Update: p.MustSessionUpdate(raw)} }
func chunk(kind, text, id string) p.MainUpdate {
	return up(fmt.Sprintf(`{"sessionUpdate":%q,"messageId":%q,"content":{"type":"text","text":%q}}`, kind, id, text))
}

func assistant(text, id string) p.MainUpdate { return chunk("agent_message_chunk", text, id) }
func summary(text string) p.MainUpdate {
	return up(fmt.Sprintf(`{"sessionUpdate":"compaction_summary_chunk","compactionId":"c","content":{"type":"text","text":%q}}`, text))
}

var (
	session    = p.MainSession{Session: p.SessionInfo{SessionID: "s", Agent: p.AgentIdentity{ID: "claude-acp", Name: "Claude"}}}
	connecting = p.MainConnecting{Agent: p.AgentIdentity{ID: "grok"}}
	start      = p.MainTurnStarted{SessionID: "s"}
	end        = p.MainTurnEnded{SessionID: "s"}
	cancelled  = p.MainTurnEnded{SessionID: "s", StopReason: "cancelled"}
	user       = p.MainUserMessage{Text: "Look around"}
	thought    = chunk("agent_thought_chunk", "hmm", "")
	call       = up(`{"sessionUpdate":"tool_call","toolCallId":"agent","title":"Explore"}`)
	inner      = up(`{"sessionUpdate":"tool_call","toolCallId":"inner","_meta":{"claudeCode":{"parentToolUseId":"agent"}}}`)
	complete   = up(`{"sessionUpdate":"tool_call_update","toolCallId":"inner","status":"completed"}`)
	permission = p.MainPermissionRequest{RequestID: "p", ToolCall: p.ToolCallUpdate{ToolCallID: "inner"}}
	question   = p.MainQuestion{Question: p.Question{RequestID: "q"}}
)

func TestStore(t *testing.T) {
	t.Run("joins streamed chunks into one assistant message", func(t *testing.T) {
		s := play(assistant("Hel", ""), assistant("lo", ""))
		eq(t, len(s.Items), 1)
		eq(t, s.Items[0].Text, "Hello")
	})
	t.Run("starts a new message when the message id changes", func(t *testing.T) {
		s := play(assistant("One", "a"), assistant(".", "a"), assistant("Two", "b"))
		eq(t, len(s.Items), 2)
		eq(t, s.Items[0].Text, "One.")
		eq(t, s.Items[1].Text, "Two")
	})
	t.Run("closes a thought when the answer starts", func(t *testing.T) {
		s := play(thought, chunk("agent_thought_chunk", " ok", ""), assistant("Done", ""))
		i := s.Items[0]
		eq(t, i.Text, "hmm ok")
		eq(t, i.StartedAt, int64(1000))
		eq(t, value(i.EndedAt), int64(1002))
		eq(t, s.Items[1].Text, "Done")
	})
	t.Run("merges tool updates into the call they belong to", func(t *testing.T) {
		s := play(up(`{"sessionUpdate":"tool_call","toolCallId":"a","_meta":{"claudeCode":{"toolName":"Bash"}}}`), up(`{"sessionUpdate":"tool_call_update","toolCallId":"a","rawInput":{"command":"ls"}}`), up(`{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"completed","rawOutput":"file"}`))
		eq(t, len(s.Items), 1)
		a := s.Items[0].Tool
		eq(t, a.ToolName, "Bash")
		eq(t, value(a.Input.Command), "ls")
		eq(t, value(a.Output), "file")
		eq(t, a.Status, "completed")
		eq(t, value(a.EndedAt), int64(1002))
	})
	t.Run("nests a subagent's work under the call that started it", func(t *testing.T) {
		s := play(call, inner, complete)
		eq(t, len(s.Items), 1)
		eq(t, s.Items[0].Tool.Children[0].Tool.Status, "completed")
	})
	t.Run("a turn's end stops the clock and fails calls that never finished", func(t *testing.T) {
		s := play(session, user, start, call, end)
		eq(t, s.Running, false)
		eq(t, s.Items[1].Tool.Status, "failed")
		eq(t, value(s.Items[1].Tool.EndedAt), int64(1004))
	})
	t.Run("a new session clears the conversation but keeps the account", func(t *testing.T) {
		s := play(session, p.MainAccount{Account: p.AccountInfo{Label: "Max"}}, user, start, session)
		eq(t, s.Account.Label, "Max")
		eq(t, len(s.Items), 0)
		eq(t, s.Running, false)
	})
	t.Run("replays a past session's messages without starting a turn or timing its work", func(t *testing.T) {
		h := session
		h.Session.LoadingHistory = true
		s := play(h, chunk("user_message_chunk", "  first", "a"), chunk("user_message_chunk", " part", "a"), thought, call, assistant("Done", ""), chunk("user_message_chunk", "second", "b"), p.MainHistoryLoaded{})
		eq(t, s.Running || s.Replaying, false)
		eq(t, s.Items[0].Text, "first part")
		eq(t, s.Items[1].Timed || s.Items[2].Tool.Timed, false)
		eq(t, s.Items[3].Text, "Done")
		eq(t, s.Items[4].Text, "second")
	})
	t.Run("work after a replay is timed again", func(t *testing.T) {
		h := session
		h.Session.LoadingHistory = true
		s := play(h, p.MainHistoryLoaded{}, call)
		eq(t, s.Items[0].Tool.Timed, true)
	})
	t.Run("tracks pending permission requests", func(t *testing.T) {
		s := play(permission)
		eq(t, len(s.Permissions), 1)
		s.Apply(p.MainPermissionClosed{RequestID: "p"})
		eq(t, len(s.Permissions), 0)
	})
	t.Run("tracks pending questions", func(t *testing.T) {
		s := play(question)
		eq(t, len(s.Questions), 1)
		s.Apply(p.MainQuestionClosed{RequestID: "other"})
		eq(t, len(s.Questions), 1)
		s.Apply(p.MainQuestionClosed{RequestID: "q"})
		eq(t, len(s.Questions), 0)
	})
	t.Run("a turn is timed from its prompt to its end, and a prompt sent into it ends the part before", func(t *testing.T) {
		s := play(session, user, start, user, start, cancelled)
		eq(t, s.Turns[s.Items[0].ID], &TurnTime{1001, p.Ptr(int64(1003)), false})
		eq(t, s.Turns[s.Items[1].ID], &TurnTime{1003, p.Ptr(int64(1005)), true})
	})
	t.Run("another agent starting clears everything, and its progress only updates the detail", func(t *testing.T) {
		s := play(session, user, start, connecting)
		eq(t, s.Phase, "connecting")
		eq(t, len(s.Items), 0)
		eq(t, s.Session == nil && !s.Running, true)
		s.Apply(user)
		c := connecting
		c.Detail = p.Ptr("wait")
		s.Apply(c)
		eq(t, len(s.Items), 1)
		eq(t, value(s.ConnectingDetail), "wait")
	})
	t.Run("an agent that needs a sign-in waits for it, and its session ends the wait", func(t *testing.T) {
		s := play(connecting, p.MainAuth{})
		eq(t, s.Phase, "auth")
		eq(t, s.Auth != nil, true)
		s.Apply(session)
		eq(t, s.Phase, "ready")
		eq(t, s.Auth == nil, true)
		eq(t, s.Agent.ID, "claude-acp")
	})
	t.Run("switching agents clears the previous agent's errors", func(t *testing.T) {
		s := play(session, p.MainError{Message: "Oops"})
		eq(t, s.Items[0].Kind, "error")
		s.Apply(connecting)
		eq(t, len(s.Items), 0)
		s.Apply(session)
		eq(t, len(s.Items), 0)
	})
	t.Run("updateReady outlasts new sessions and agent switches, and re-opens on a newer version", func(t *testing.T) {
		r := p.MainUpdateReady{Version: "0.3.1"}
		s := play(r, session, connecting)
		eq(t, s.UpdateVersion, r.Version)
		s.DismissUpdate()
		s.Apply(r)
		eq(t, s.UpdateDismissed, true)
		s.Apply(p.MainUpdateReady{Version: "0.3.2"})
		eq(t, s.UpdateDismissed, false)
		eq(t, s.UpdateVersion, "0.3.2")
	})
	t.Run("keeps the subagent list main sends, and a new session starts with none", func(t *testing.T) {
		a := []p.SubagentInfo{{ID: "a", Status: "working"}}
		s := play(p.MainSubagents{Subagents: a})
		eq(t, s.Subagents, a)
		s.Apply(session)
		eq(t, len(s.Subagents), 0)
	})
	t.Run("a command's output and exit code can arrive as terminal metadata", func(t *testing.T) {
		s := play(up(`{"sessionUpdate":"tool_call","toolCallId":"a","rawInput":{"CommandLine":"make"}}`), up(`{"sessionUpdate":"tool_call_update","toolCallId":"a","_meta":{"terminal_output_delta":{"data":"one\n"}}}`), up(`{"sessionUpdate":"tool_call_update","toolCallId":"a","status":"completed","_meta":{"terminal_output_delta":{"data":"two\n"},"terminal_exit":{"exit_code":2}}}`))
		a := s.Items[0].Tool
		eq(t, value(a.Input.Command), "make")
		eq(t, value(a.Output), "one\ntwo\n")
		eq(t, a.Status, "failed")
	})
	t.Run("a compaction is one mark that its later updates and summary chunks fill in", func(t *testing.T) {
		s := play(assistant("Before", ""), up(`{"sessionUpdate":"compaction_update","compactionId":"c","status":"in_progress"}`), summary("We fixed "), summary("the bug."), up(`{"sessionUpdate":"compaction_update","compactionId":"c","status":"completed"}`), up(`{"sessionUpdate":"compaction_update","compactionId":"d","status":"failed","error":"Too long"}`))
		eq(t, len(s.Items), 3)
		eq(t, s.Items[1].Summary, "We fixed the bug.")
		eq(t, s.Items[1].Status, "completed")
		eq(t, s.Items[2].Error, "Too long")
	})
	t.Run("a compaction's full summary replaces the streamed one", func(t *testing.T) {
		s := play(summary("raw"), up(`{"sessionUpdate":"compaction_update","compactionId":"c","status":"completed","summary":[{"type":"text","text":"clean"}]}`))
		eq(t, len(s.Items), 1)
		eq(t, s.Items[0].Summary, "clean")
	})
	t.Run("keeps the agent's next-prompt suggestion until a turn starts or it is withdrawn", func(t *testing.T) {
		suggest := up(`{"sessionUpdate":"prompt_suggestions_update","suggestions":[{"prompt":[{"type":"text","text":" run the tests "}]}]}`)
		for _, m := range []p.MainMessage{start, up(`{"sessionUpdate":"prompt_suggestions_update","suggestions":[]}`), up(`{"sessionUpdate":"prompt_suggestions_update","suggestions":[{"prompt":[{"type":"text","text":"   "}]}]}`)} {
			s := play(session, suggest)
			eq(t, s.Suggestion, "run the tests")
			s.Apply(m)
			eq(t, s.Suggestion, "")
		}
	})
	t.Run("a failed command keeps the output that came as terminal metadata", func(t *testing.T) {
		s := play(call, up(`{"sessionUpdate":"tool_call_update","toolCallId":"agent","_meta":{"terminal_output":{"data":"Exit code 1\nls: /nowhere"}}}`), up(`{"sessionUpdate":"tool_call_update","toolCallId":"agent","status":"failed","_meta":{"terminal_exit":{"exit_code":1}}}`))
		eq(t, s.Items[0].Tool.Status, "failed")
		eq(t, value(s.Items[0].Tool.Output), "Exit code 1\nls: /nowhere")
	})
}

func TestFollowBatchedTurn(t *testing.T) {
	c := NewChat(nil)
	for _, m := range []p.MainMessage{session, user, start, call} {
		c.Apply(m)
	}
	eq(t, c.Scroll.Follow(c.State, 0, 436, 149, 24), 8)
	// Once consumed, the same turn must not move the user back to the top.
	eq(t, c.Scroll.Follow(c.State, 20, 436, 149, 24), 20)
	eq(t, c.Scroll.Follow(c.State, 20, 436, 600, 24), 188)
}
