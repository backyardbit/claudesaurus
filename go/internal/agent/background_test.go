package agent

import (
	"reflect"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/background.test.ts.

func update(text string) protocol.MainMessage {
	return protocol.MainUpdate{Update: protocol.MustSessionUpdate(text)}
}

func backgroundSession(loadingHistory bool) protocol.MainMessage {
	return protocol.MainSession{Session: protocol.SessionInfo{
		SessionID:      "s1",
		Cwd:            "/w",
		Agent:          protocol.AgentIdentity{ID: "claude-acp", Name: "Claude"},
		Features:       protocol.AgentFeatures{Resume: true, Steer: true, SystemPrompt: true, EmbeddedContext: true},
		LoadingHistory: loadingHistory,
	}}
}

type backgroundHarness struct {
	work    *BackgroundWork
	clock   *fakeClock
	emitted []protocol.MainMessage
	wakes   []string
}

func newBackgroundHarness() *backgroundHarness {
	h := &backgroundHarness{clock: newFakeClock(), wakes: []string{}}
	h.work = NewBackgroundWork(BackgroundOptions{
		Emit: func(message protocol.MainMessage) {
			h.emitted = append(h.emitted, message)
			h.work.Observe(message)
		},
		Wake:        func(text string) { h.wakes = append(h.wakes, text) },
		HoldChanged: func() {},
		Clock:       h.clock,
	})
	h.play(backgroundSession(false))
	return h
}

func (h *backgroundHarness) play(messages ...protocol.MainMessage) {
	for _, message := range messages {
		h.work.Observe(message)
	}
}

func (h *backgroundHarness) emittedOf(message protocol.MainMessage) int {
	count := 0
	for _, emitted := range h.emitted {
		if reflect.DeepEqual(emitted, message) {
			count++
		}
	}
	return count
}

var (
	backgroundPrompt  = protocol.MainTurnStarted{SessionID: "s1"}
	backgroundTurnEnd = protocol.MainTurnEnded{SessionID: "s1", StopReason: "end_turn"}
)

func claudeBackground(id string) []protocol.MainMessage {
	return []protocol.MainMessage{
		update(`{
			"sessionUpdate": "tool_call",
			"toolCallId": "` + id + `",
			"title": "Terminal",
			"kind": "execute",
			"status": "pending",
			"content": [{"type": "terminal", "terminalId": "` + id + `"}],
			"_meta": {"claudeCode": {"toolName": "Bash"}, "terminal_info": {"terminal_id": "` + id + `"}}
		}`),
		update(`{
			"sessionUpdate": "tool_call_update",
			"toolCallId": "` + id + `",
			"rawInput": {"command": "gh pr checks 39 --watch", "run_in_background": true}
		}`),
		update(`{
			"sessionUpdate": "tool_call_update",
			"toolCallId": "` + id + `",
			"_meta": {"claudeCode": {"toolName": "Bash", "toolResponse": {"stdout": "", "backgroundTaskId": "b4h2"}}}
		}`),
		update(`{
			"sessionUpdate": "tool_call_update",
			"toolCallId": "` + id + `",
			"_meta": {"terminal_output": {"terminal_id": "` + id + `", "data": "Command running in background with ID: b4h2."}}
		}`),
		update(`{"sessionUpdate": "tool_call_update", "toolCallId": "` + id + `", "status": "completed"}`),
	}
}

func claudeExit(id string) protocol.MainMessage {
	return update(`{
		"sessionUpdate": "tool_call_update",
		"toolCallId": "` + id + `",
		"_meta": {"terminal_exit": {"terminal_id": "` + id + `", "exit_code": null, "signal": null}}
	}`)
}

func (h *backgroundHarness) playClaudeBackground(id string) {
	h.play(backgroundPrompt)
	h.play(claudeBackground(id)...)
	h.play(backgroundTurnEnd)
}

func TestAClaudeCommandLeftRunningInTheBackgroundIsListedUntilItsTerminalExits(t *testing.T) {
	h := newBackgroundHarness()
	h.playClaudeBackground("ci")
	list := h.work.List()
	if len(list) != 1 || list[0].ID != "ci" || *list[0].TaskID != "b4h2" || list[0].EndedAt != nil {
		t.Fatalf("listed %+v", list)
	}
	h.play(claudeExit("ci"))
	if h.work.List()[0].EndedAt == nil {
		t.Error("the command has not ended")
	}
}

func TestAForegroundCommandIsNeverListed(t *testing.T) {
	h := newBackgroundHarness()
	h.play(
		backgroundPrompt,
		update(`{
			"sessionUpdate": "tool_call",
			"toolCallId": "ls",
			"title": "Terminal",
			"kind": "execute",
			"status": "pending",
			"_meta": {"terminal_info": {"terminal_id": "ls"}}
		}`),
		update(`{
			"sessionUpdate": "tool_call_update",
			"toolCallId": "ls",
			"status": "completed",
			"_meta": {"terminal_exit": {"terminal_id": "ls", "exit_code": 0, "signal": null}}
		}`),
		backgroundTurnEnd,
	)
	equal(t, h.work.List(), []BackgroundCall{})
}

func TestWaitingHoldsUntilTheCommandEndsAndClaudeWakesItselfSoTheChatSendsNoWake(t *testing.T) {
	h := newBackgroundHarness()
	h.playClaudeBackground("ci")
	matched, _ := h.work.Mark([]string{"b4h2"}, true)
	equal(t, len(matched), 1)
	equal(t, *h.work.Held(), "Waiting on gh pr checks 39 --watch")
	h.play(claudeExit("ci"))
	if h.work.Held() == nil {
		t.Error("the hold was let go before Claude heard of the end")
	}
	h.play(update(`{"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "Green."}}`))
	equal(t, h.work.InSelfTurn(), true)
	equal(t, h.emittedOf(protocol.MainTurnStarted{SessionID: "s1"}), 1)
	equal(t, h.work.Held(), (*string)(nil))
	h.play(update(`{"sessionUpdate": "usage_update", "used": 1, "size": 2, "cost": {"amount": 1, "currency": "USD"}}`))
	equal(t, h.work.InSelfTurn(), false)
	equal(t, h.emittedOf(protocol.MainTurnEnded{SessionID: "s1", StopReason: "end_turn"}), 1)
	h.clock.Advance(60_000)
	equal(t, h.wakes, []string{})
}

func TestIfClaudeDoesNotWakeItselfTheChatWakesIt(t *testing.T) {
	h := newBackgroundHarness()
	h.playClaudeBackground("ci")
	h.work.Mark([]string{"ci"}, true)
	h.play(claudeExit("ci"))
	h.clock.Advance(10_000)
	equal(t, len(h.wakes), 1)
	if !strings.Contains(h.wakes[0], `Command "gh pr checks 39 --watch" (b4h2) finished.`) {
		t.Errorf("woke with %q", h.wakes[0])
	}
	equal(t, h.work.Held(), (*string)(nil))
}

func TestCodexCanWaitOnACommandStillRunningInItsTurnAndTheChatWakesItWhenItEnds(t *testing.T) {
	h := newBackgroundHarness()
	h.play(
		backgroundPrompt,
		update(`{
			"sessionUpdate": "tool_call",
			"toolCallId": "exec-1",
			"title": "/tmp/ticks.sh",
			"kind": "execute",
			"status": "in_progress",
			"rawInput": {"command": "/tmp/ticks.sh", "cwd": "/tmp"},
			"content": [{"type": "terminal", "terminalId": "exec-1"}],
			"_meta": {"terminal_info": {"terminal_id": "exec-1"}}
		}`),
	)
	matched, _ := h.work.Mark([]string{"/tmp/ticks.sh"}, true)
	equal(t, len(matched), 1)
	h.play(backgroundTurnEnd)
	list := h.work.List()
	if len(list) != 1 || list[0].ID != "exec-1" || list[0].EndedAt != nil || !list[0].Awaited {
		t.Fatalf("listed %+v", list)
	}
	h.play(
		update(`{
			"sessionUpdate": "tool_call_update",
			"toolCallId": "exec-1",
			"_meta": {"terminal_output": {"terminal_id": "exec-1", "data": "tick 2\n"}}
		}`),
		update(`{
			"sessionUpdate": "tool_call_update",
			"toolCallId": "exec-1",
			"status": "completed",
			"rawOutput": {"exit_code": 3}
		}`),
	)
	h.clock.Advance(0)
	equal(t, len(h.wakes), 1)
	if !strings.Contains(h.wakes[0], "exited with code 3. The end of its output:\n\ntick 2") {
		t.Errorf("woke with %q", h.wakes[0])
	}
}

func TestAnUnmarkedCommandThatEndsWakesNobody(t *testing.T) {
	h := newBackgroundHarness()
	h.playClaudeBackground("dev")
	h.play(claudeExit("dev"))
	h.clock.Advance(60_000)
	equal(t, h.wakes, []string{})
}

func grok(t *testing.T, method, sessionID, updateJSON string) GrokNotification {
	t.Helper()
	note, ok := ParseGrokNotification(method, []byte(`{"sessionId": "`+sessionID+`", "update": `+updateJSON+`}`))
	if !ok {
		t.Fatalf("could not read %s as a notification of Grok's", updateJSON)
	}
	return note
}

func TestGroksOwnTaskNotificationsStartAndEndItsBackgroundCommandsAndItsTurn(t *testing.T) {
	h := newBackgroundHarness()
	started := GrokMessage(grok(t, "_x.ai/task_backgrounded", "s1",
		`{"sessionUpdate": "task_backgrounded", "tool_call_id": "call-1", "task_id": "e8eb", "command": "/tmp/ticks.sh"}`), "s1")
	ended := GrokMessage(grok(t, "_x.ai/task_completed", "s1",
		`{"sessionUpdate": "task_completed", "task_snapshot": {"task_id": "e8eb", "exit_code": 0, "output": "ticks done\n"}}`), "s1")
	turnOver := GrokMessage(grok(t, "_x.ai/session_notification", "s1",
		`{"sessionUpdate": "turn_completed", "prompt_id": "task-completed-e8eb"}`), "s1")
	if started == nil || ended == nil || turnOver == nil {
		t.Fatalf("got %v %v %v", started, ended, turnOver)
	}
	h.play(backgroundPrompt, started, backgroundTurnEnd)
	h.work.Mark([]string{"e8eb"}, true)
	equal(t, *h.work.Held(), "Waiting on /tmp/ticks.sh")
	h.play(ended)
	h.play(update(`{"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "Done."}}`))
	h.play(turnOver)
	turnsEnded := 0
	for _, message := range h.emitted {
		if _, ok := message.(protocol.MainTurnEnded); ok {
			turnsEnded++
		}
	}
	equal(t, turnsEnded, 1)
	h.clock.Advance(60_000)
	equal(t, h.wakes, []string{})
	first := h.work.List()[0]
	equal(t, []any{*first.ExitCode, first.Output}, []any{0, "ticks done\n"})
}

func TestATurnGrokStartsForSomethingElseIsNotTakenForASelfStartedTurnsEnd(t *testing.T) {
	own := grok(t, "_x.ai/session_notification", "s1", `{"sessionUpdate": "turn_completed", "prompt_id": "e777"}`)
	equal(t, GrokMessage(own, "s1"), protocol.MainMessage(nil))
	other := grok(t, "_x.ai/session_notification", "s2", `{"sessionUpdate": "turn_completed", "prompt_id": "task-completed-1"}`)
	equal(t, GrokMessage(other, "s1"), protocol.MainMessage(nil))
}

func TestHistoryReplayStartsNoSelfStartedTurn(t *testing.T) {
	h := newBackgroundHarness()
	h.play(
		backgroundSession(true),
		update(`{"sessionUpdate": "agent_message_chunk", "content": {"type": "text", "text": "Old."}}`),
	)
	equal(t, h.work.InSelfTurn(), false)
}

func TestAnIdTheChatCannotSeeMatchesNothingAndTheCommandStillRunningInTheTurnIsOffered(t *testing.T) {
	h := newBackgroundHarness()
	h.play(
		backgroundPrompt,
		update(`{
			"sessionUpdate": "tool_call",
			"toolCallId": "exec-2",
			"title": "bash /tmp/ticks.sh",
			"kind": "execute",
			"status": "in_progress",
			"rawInput": {"command": "bash /tmp/ticks.sh"}
		}`),
	)
	matched, unmatched := h.work.Mark([]string{"80434"}, true)
	equal(t, matched, []BackgroundCall{})
	equal(t, unmatched, []string{"80434"})
	commands := []string{}
	for _, command := range h.work.Candidates() {
		commands = append(commands, *command.Command)
	}
	equal(t, commands, []string{"bash /tmp/ticks.sh"})
	matched, _ = h.work.Mark([]string{"bash /tmp/ticks.sh"}, true)
	equal(t, len(matched), 1)
}

// Beyond the TypeScript cases: what the agent is told, the list sent to the page, and the end
// of a quiet self-started turn.

func TestTellsTheAgentWhatItIsWaitingOnAndWhatItCouldHaveMeant(t *testing.T) {
	h := newBackgroundHarness()
	h.playClaudeBackground("ci")
	equal(t, h.work.WaitFor([]string{"b4h2"}, true), "Waiting on gh pr checks 39 --watch. You will be woken when each exits; do not sleep or poll.")
	equal(t, h.work.WaitFor([]string{"nope"}, true), "No running command matches nope. Call this again with the command line exactly as you ran it, or with one of these ids:\n- b4h2: gh pr checks 39 --watch")
	equal(t, h.work.WaitFor([]string{"ci"}, false), "No longer waiting on gh pr checks 39 --watch.")
	h.play(claudeExit("ci"))
	equal(t, h.work.WaitFor([]string{"ci", "x"}, true), "Already finished: gh pr checks 39 --watch. Read their output now.\n\nNo running command matches x, and none is running.")

	last := h.emitted[len(h.emitted)-1].(protocol.MainBackground)
	equal(t, len(last.Commands), 1)
	command := last.Commands[0]
	equal(t, []any{command.ID, *command.Command, command.Description, command.ExitCode, command.Awaited, command.EndedAt != nil},
		[]any{"ci", "gh pr checks 39 --watch", (*string)(nil), (*int)(nil), false, true})
}

func TestTheUpdateSentToAnAgentQuotesTheEndOfTheOutput(t *testing.T) {
	lines := make([]string, 50)
	for i := range lines {
		lines[i] = "line " + string(rune('A'+i%26))
	}
	long := BackgroundCall{ID: "t", Command: ptr("make\ntest"), Description: ptr("Run the tests"), ExitCode: ptr(2), Output: strings.Join(lines, "\n") + "\n\n"}
	quiet := BackgroundCall{ID: "q", TaskID: ptr("task-9")}
	got := backgroundUpdate([]BackgroundCall{long, quiet})
	want := "<background-update>\nCommand \"Run the tests\" (t) exited with code 2. The end of its output:\n\n" +
		strings.Join(lines[10:], "\n") +
		"\n\n---\n\nCommand \"Background command\" (task-9) finished. It printed nothing.\n</background-update>"
	equal(t, got, want)
	equal(t, BackgroundLabel(ptr("make\ntest"), nil), "make")
}

func TestASelfStartedTurnEndsWhenTheAgentGoesQuietOrThePaneFails(t *testing.T) {
	h := newBackgroundHarness()
	chunk := update(`{"sessionUpdate": "agent_thought_chunk", "content": {"type": "text", "text": "Hm."}}`)
	h.play(chunk)
	h.clock.Advance(119_000)
	h.play(chunk)
	h.clock.Advance(119_000)
	equal(t, h.work.InSelfTurn(), true)
	h.clock.Advance(1000)
	equal(t, h.work.InSelfTurn(), false)
	equal(t, h.emittedOf(protocol.MainTurnEnded{SessionID: "s1", StopReason: "end_turn"}), 1)

	h.play(chunk)
	h.play(protocol.MainError{Fatal: true, Message: "Claude exited (code 1)."})
	equal(t, h.emittedOf(protocol.MainTurnEnded{SessionID: "s1", StopReason: "cancelled"}), 1)

	h.play(chunk)
	h.work.PromptStarting()
	equal(t, h.work.InSelfTurn(), false)
	h.clock.RunAll()
	equal(t, h.emittedOf(protocol.MainTurnEnded{SessionID: "s1", StopReason: "end_turn"}), 1)
}

func TestReadsOnlyGroksNotificationsAndOnlyWhenTheyAreWhole(t *testing.T) {
	good := `{"sessionId": "s1", "update": {"sessionUpdate": "task_backgrounded", "tool_call_id": "c", "task_id": "t", "command": null}}`
	for _, method := range []string{"_x.ai/task_backgrounded", "x.ai/task_backgrounded", "x.ai/session_notification"} {
		if note, ok := ParseGrokNotification(method, []byte(good)); !ok || note.Command != nil {
			t.Errorf("%s: got %+v %v", method, note, ok)
		}
	}
	for method, params := range map[string]string{
		"session/update":            good,
		"__x.ai/task_backgrounded":  good,
		"_x.ai/task_backgrounded":   `{"sessionId": "s1", "update": {"sessionUpdate": "task_backgrounded", "tool_call_id": "c", "task_id": "t", "command": 5}}`,
		"_x.ai/task_completed":      `{"sessionId": "s1", "update": {"sessionUpdate": "task_completed", "task_snapshot": {"exit_code": 0}}}`,
		"x.ai/session_notification": `{"sessionId": "s1", "update": {"sessionUpdate": "something_else"}}`,
		"x.ai/task_completed":       `{"update": {"sessionUpdate": "turn_completed", "prompt_id": "p"}}`,
	} {
		if note, ok := ParseGrokNotification(method, []byte(params)); ok {
			t.Errorf("%s: read %+v", method, note)
		}
	}
}
