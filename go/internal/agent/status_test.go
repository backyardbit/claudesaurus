package agent

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/status.test.ts.

const (
	statusPrefix     = "\x1b]7501;"
	statusTerminator = "\x1b\\"
)

// decodeStatus reads a status sequence back into its fields. Any other sequence is {other}.
func decodeStatus(sequence string) map[string]string {
	if !strings.HasPrefix(sequence, statusPrefix) || !strings.HasSuffix(sequence, statusTerminator) {
		return map[string]string{"other": sequence}
	}
	pairs := map[string]string{}
	body := strings.TrimSuffix(strings.TrimPrefix(sequence, statusPrefix), statusTerminator)
	for _, pair := range strings.Split(body, ":") {
		key, value, _ := strings.Cut(pair, "=")
		pairs[key] = value
	}
	if pairs["msg"] != "" {
		decoded, _ := base64.StdEncoding.DecodeString(pairs["msg"])
		pairs["msg"] = string(decoded)
	}
	return pairs
}

type statusHarness struct {
	status  *StatusReporter
	written []string
	time    int64
}

func newStatusHarness() *statusHarness {
	h := &statusHarness{}
	h.status = NewStatusReporter(func(sequence string) { h.written = append(h.written, sequence) }, func() int64 { return h.time })
	return h
}

func (h *statusHarness) states() []map[string]string {
	states := []map[string]string{}
	for _, sequence := range h.written {
		states = append(states, decodeStatus(sequence))
	}
	return states
}

// expect checks each state written against the fields a case names, as toMatchObject does.
func (h *statusHarness) expect(t *testing.T, want ...map[string]string) {
	t.Helper()
	states := h.states()
	if len(states) != len(want) {
		t.Fatalf("wrote %d states %v, want %d", len(states), states, len(want))
	}
	for i, fields := range want {
		for key, value := range fields {
			if states[i][key] != value {
				t.Errorf("state %d has %s=%q, want %q", i, key, states[i][key], value)
			}
		}
	}
}

func (h *statusHarness) column(key string) []string {
	column := []string{}
	for _, state := range h.states() {
		column = append(column, state[key])
	}
	return column
}

func sessionOf(sessionID, agentVersion string) protocol.MainMessage {
	return protocol.MainSession{Session: protocol.SessionInfo{
		SessionID:    sessionID,
		Cwd:          "/w",
		Agent:        protocol.AgentIdentity{ID: "claude-acp", Name: "Claude"},
		Features:     protocol.AgentFeatures{Resume: true, Steer: true, SystemPrompt: true, EmbeddedContext: true},
		AgentVersion: agentVersion,
	}}
}

var (
	statusSession = sessionOf("s", "1")
	statusPrompt  = protocol.MainTurnStarted{SessionID: "s"}
)

func tool(title string) protocol.MainMessage {
	return protocol.MainUpdate{Update: protocol.SessionUpdate{SessionUpdate: "tool_call", ToolCallID: title, Title: &title}}
}

func turnEnded(stopReason protocol.StopReason) protocol.MainMessage {
	return protocol.MainTurnEnded{SessionID: "s", StopReason: stopReason}
}

func state(name string) map[string]string { return map[string]string{"state": name} }

func TestEncodesAReportWithTheAppNameAndABase64Message(t *testing.T) {
	report := StatusReport{State: "working", Message: "Edit a.ts"}
	equal(t, EncodeStatus(report, ""), "\x1b]7501;state=working:app=claude-code:msg="+base64.StdEncoding.EncodeToString([]byte("Edit a.ts"))+"\x1b\\")
	equal(t, EncodeStatus(StatusReport{State: "idle"}, ""), "\x1b]7501;state=idle:app=claude-code\x1b\\")
}

func TestKeepsControlCharactersAndLongTextOutOfAReport(t *testing.T) {
	msg := decodeStatus(EncodeStatus(StatusReport{State: "done", Message: "one\ntwo\x1b[0m " + strings.Repeat("x", 400)}, ""))["msg"]
	if regexp.MustCompile(`\p{Cc}`).MatchString(msg) {
		t.Errorf("a control character is left in %q", msg)
	}
	if !strings.HasPrefix(msg, "one two [0m") {
		t.Errorf("got %q", msg)
	}
	equal(t, utf16Len(msg), 200)
}

func TestANotificationsTextCannotAddFields(t *testing.T) {
	equal(t, EncodeNotification("a;b", "c;d\ne"), "\x1b]777;notify;a,b;c,d e\x1b\\")
}

func TestReportsIdleThenWorkingWithWhatClaudeIsDoingThenDoneWhenOutOfSight(t *testing.T) {
	h := newStatusHarness()
	h.status.Focus(false)
	h.status.Observe(statusSession)
	h.status.Observe(statusPrompt)
	h.status.Observe(tool("Read a.ts"))
	h.time += 100
	h.status.Observe(tool("Read b.ts"))
	h.time += 2000
	h.status.Observe(tool("Edit a.ts"))
	h.status.Observe(turnEnded("end_turn"))
	h.expect(t,
		state("idle"),
		state("working"),
		map[string]string{"state": "working", "msg": "Read a.ts"},
		map[string]string{"state": "working", "msg": "Edit a.ts"},
		state("done"),
		map[string]string{"other": EncodeNotification("Claudesaurus", "Claude finished")},
	)
}

// Codex's adapter titles every review by its Guardian alike: the report says what is reviewed.
func TestAReviewOfAnActionIsReportedAsTheActionAndItsVerdict(t *testing.T) {
	h := newStatusHarness()
	h.status.Observe(statusSession)
	h.status.Observe(statusPrompt)
	title := "Guardian review"
	h.status.Observe(protocol.MainUpdate{Update: protocol.SessionUpdate{
		SessionUpdate: "tool_call", ToolCallID: "guardian_assessment:1", Title: &title,
		Content: json.RawMessage(`[{"type":"content","content":{"type":"text","text":"Status: In progress\nAction: exec pnpm check"}}]`),
	}})
	h.expect(t,
		state("idle"),
		state("working"),
		map[string]string{"state": "working", "msg": "Reviewing exec pnpm check"},
	)
}

func TestATurnThatEndsInViewIsIdleWithNoNotification(t *testing.T) {
	h := newStatusHarness()
	h.status.Focus(true)
	h.status.Observe(statusPrompt)
	h.status.Observe(turnEnded("end_turn"))
	h.expect(t, state("working"), state("idle"))
}

func TestComingBackToAFinishedTurnMarksItSeen(t *testing.T) {
	h := newStatusHarness()
	h.status.Observe(statusPrompt)
	h.status.Observe(turnEnded("end_turn"))
	h.status.Focus(true)
	equal(t, h.column("state"), []string{"working", "done", "idle"})
}

func TestAPermissionPromptBlocksUntilItIsAnswered(t *testing.T) {
	h := newStatusHarness()
	h.status.Focus(true)
	h.status.Observe(statusPrompt)
	h.status.Observe(protocol.MainPermissionRequest{
		RequestID: "p",
		ToolCall:  protocol.ToolCallUpdate{ToolCallID: "t", Title: ptr("rm -rf build")},
	})
	h.status.Observe(protocol.MainPermissionClosed{RequestID: "p"})
	h.expect(t,
		state("working"),
		map[string]string{"state": "blocked", "kind": "permission", "msg": "rm -rf build"},
		state("working"),
	)
}

func TestAQuestionBlocksUntilItIsAnswered(t *testing.T) {
	h := newStatusHarness()
	h.status.Focus(true)
	h.status.Observe(statusPrompt)
	h.status.Observe(protocol.MainQuestion{Question: protocol.Question{
		RequestID: "q",
		Ask:       protocol.Ask{Kind: protocol.AskForm, Message: "Which database?", Form: protocol.QuestionForm(`{"type":"object","properties":{}}`)},
	}})
	h.status.Observe(protocol.MainQuestionClosed{RequestID: "q"})
	h.expect(t,
		state("working"),
		map[string]string{"state": "blocked", "msg": "Which database?"},
		state("working"),
	)
}

func TestStoppingATurnIsIdleAndAFailedOneIsAnError(t *testing.T) {
	h := newStatusHarness()
	h.status.Focus(true)
	h.status.Observe(statusPrompt)
	h.status.Observe(turnEnded("cancelled"))
	h.status.Observe(statusPrompt)
	h.status.Observe(turnEnded("error"))
	equal(t, h.column("state"), []string{"working", "idle", "working", "error"})
}

func TestHistoryReplayedFromAPastSessionReportsNothing(t *testing.T) {
	h := newStatusHarness()
	h.status.Observe(statusSession)
	h.status.Observe(tool("Read a.ts"))
	h.expect(t, state("idle"))
}

func TestClearingRemovesTheRecords(t *testing.T) {
	h := newStatusHarness()
	h.status.Clear()
	equal(t, ClearStatus, "\x1b]7501;state=clear\x1b\\")
	equal(t, h.states(), []map[string]string{{"state": "clear"}})
}

func TestReportsEachAgentUnderTheProgramNameRexKnowsItBy(t *testing.T) {
	equal(t, StatusApp("claude-acp"), "claude-code")
	equal(t, StatusApp("codex-acp"), "codex")
	equal(t, StatusApp("grok-build"), "grok-build")
	equal(t, StatusApp("antigravity-acp"), "agy")
	equal(t, StatusApp("gemini"), "gemini")
	equal(t, StatusApp("cursor"), "cursor-agent")
	equal(t, StatusApp("opencode"), "opencode")
	equal(t, StatusApp("goose"), "goose")
	equal(t, StatusApp("an-agent-id-far-too-long-for-the-protocol"), "claude-code")
	equal(t, StatusApp("bad:id"), "claude-code")
}

func TestSwitchingAgentsReportsTheNewAgentIdleUntilItWorks(t *testing.T) {
	h := newStatusHarness()
	h.status.Observe(statusSession)
	h.status.Observe(statusPrompt)
	antigravity := protocol.AgentIdentity{ID: "antigravity-acp", Name: "Antigravity"}
	h.status.Observe(protocol.MainConnecting{Agent: antigravity})
	h.status.Observe(protocol.MainConnecting{Agent: antigravity, Detail: ptr("Starting…")})
	got := []string{}
	for _, s := range h.states() {
		got = append(got, s["state"]+" "+s["app"])
	}
	equal(t, got, []string{"idle claude-code", "working claude-code", "idle agy"})
}

// Beyond the TypeScript cases: holding a finished turn as working, and white space the way
// JavaScript counts it.

func TestAHeldPaneStaysWorkingAfterItsTurnUntilItIsLetGo(t *testing.T) {
	h := newStatusHarness()
	h.status.Focus(false)
	h.status.Observe(statusPrompt)
	h.status.Hold(ptr("Waiting on the tests"))
	h.status.Observe(turnEnded("end_turn"))
	h.status.Hold(ptr("Waiting on the tests"))
	h.status.Hold(nil)
	h.expect(t,
		state("working"),
		map[string]string{"state": "working", "msg": "Waiting on the tests"},
		map[string]string{"state": "done", "msg": "Claude finished"},
		map[string]string{"other": EncodeNotification("Claudesaurus", "Claude finished")},
	)
}

func TestOneLineCountsWhiteSpaceAndLengthAsJavaScriptDoes(t *testing.T) {
	equal(t, oneLine("\u00a0 a\u2028\u3000b\t\x7f c "+string(rune(0xFEFF))), "a b c")
	clipped := oneLine(strings.Repeat("😀", 150))
	equal(t, utf16Len(clipped), 200)
	if !strings.HasSuffix(clipped, "�…") {
		t.Errorf("got the end %q", clipped[len(clipped)-12:])
	}
}
