package protocol

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func lines(t *testing.T, file string) []string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	found := []string{}
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			found = append(found, line)
		}
	}
	return found
}

// testdata/ui.jsonl holds every UiMessage variant as JSON.stringify wrote it.
func TestUiMessagesRoundTripToTheBytesTheTypeScriptWrites(t *testing.T) {
	seen := map[string]bool{}
	for _, line := range lines(t, filepath.Join("testdata", "ui.jsonl")) {
		message, err := DecodeUiMessage([]byte(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		seen[message.MessageType()] = true
		encoded, err := EncodeUiMessage(message)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if string(encoded) != line {
			t.Errorf("round trip changed the message\n got %s\nwant %s", encoded, line)
		}
	}
	if len(seen) != 21 {
		t.Errorf("covered %d of the 21 UiMessage variants", len(seen))
	}
}

// testdata/main.jsonl holds every MainMessage variant as JSON.stringify wrote it.
func TestMainMessagesRoundTripToTheBytesTheTypeScriptWrites(t *testing.T) {
	seen := map[string]bool{}
	for _, line := range lines(t, filepath.Join("testdata", "main.jsonl")) {
		message, err := DecodeMainMessage([]byte(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		seen[message.MessageType()] = true
		encoded, err := EncodeMainMessage(message)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if string(encoded) != line {
			t.Errorf("round trip changed the message\n got %s\nwant %s", encoded, line)
		}
	}
	if len(seen) != 26 {
		t.Errorf("covered %d of the 26 MainMessage variants", len(seen))
	}
}

// test/fixtures/hello.jsonl is a recorded conversation, written with spaces after its colons and
// commas, so it is compared by value.
func TestARecordedConversationRoundTrips(t *testing.T) {
	recorded := lines(t, filepath.Join("..", "..", "..", "test", "fixtures", "hello.jsonl"))
	if len(recorded) == 0 {
		t.Fatal("the fixture is empty")
	}
	for _, line := range recorded {
		message, err := DecodeMainMessage([]byte(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		encoded, err := EncodeMainMessage(message)
		if err != nil {
			t.Fatal(err)
		}
		var got, want any
		if err := json.Unmarshal(encoded, &got); err != nil {
			t.Fatalf("%s: %v", encoded, err)
		}
		if err := json.Unmarshal([]byte(line), &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("round trip changed the message\n got %s\nwant %s", encoded, line)
		}
	}
}

func encode(t *testing.T, value any) string {
	t.Helper()
	data, err := Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestMessagesBuiltInGoEncodeAsTheTypeScriptBuildsThem(t *testing.T) {
	agent := AgentIdentity{ID: "claude-acp", Name: "Claude"}
	cases := []struct {
		message any
		want    string
	}{
		{MainConnecting{Agent: agent}, `{"type":"connecting","agent":{"id":"claude-acp","name":"Claude"},"detail":null}`},
		{MainError{Message: "a <b> & c"}, `{"type":"error","fatal":false,"message":"a <b> & c"}`},
		{MainHistoryLoaded{}, `{"type":"historyLoaded"}`},
		{MainSessions{}, `{"type":"sessions","sessions":[]}`},
		{MainConfigOptions{}, `{"type":"configOptions","configOptions":[]}`},
		{MainUserMessage{Text: "hi"}, `{"type":"userMessage","text":"hi","images":[]}`},
		{MainAuth{}, `{"type":"auth","auth":{"methods":[],"status":null,"command":null}}`},
		{
			MainSession{Session: SessionInfo{SessionID: "s", Cwd: "/w", Agent: agent}},
			`{"type":"session","session":{"sessionId":"s","cwd":"/w","agent":{"id":"claude-acp","name":"Claude"},"agentVersion":"","features":{"resume":false,"steer":false,"systemPrompt":false,"embeddedContext":false},"configOptions":[],"loadingHistory":false}}`,
		},
		{
			MainPermissionRequest{RequestID: "r", ToolCall: ToolCallUpdate{ToolCallID: "t", Title: Ptr("Run")}},
			`{"type":"permissionRequest","requestId":"r","toolCall":{"toolCallId":"t","title":"Run"},"options":[]}`,
		},
		{
			MainQuestion{Question: Question{RequestID: "q", Ask: Ask{Kind: AskForm, Message: "Which?", Form: QuestionForm(`{"type":"object","properties":{}}`)}}},
			`{"type":"question","question":{"requestId":"q","kind":"form","toolCallId":null,"message":"Which?","form":{"type":"object","properties":{}}}}`,
		},
		{
			MainUpdate{Update: SessionUpdate{SessionUpdate: "tool_call", ToolCallID: "t", Title: Ptr("Read")}},
			`{"type":"update","update":{"sessionUpdate":"tool_call","toolCallId":"t","title":"Read"}}`,
		},
		{MainTurnEnded{SessionID: "s", StopReason: StopEndTurn}, `{"type":"turnEnded","sessionId":"s","stopReason":"end_turn"}`},
		{MainCelebrate{}, `{"type":"celebrate","pr":null}`},
		{UiPrompt{Text: "hi"}, `{"type":"prompt","text":"hi","images":[]}`},
		{UiPermission{RequestID: "r"}, `{"type":"permission","requestId":"r","optionId":null}`},
		{UiSetConfig{ConfigID: "fast", Value: BoolValue(true)}, `{"type":"setConfig","configId":"fast","value":true}`},
		{UiAnswer{RequestID: "q", Answer: QuestionAnswer{Action: AnswerDecline}}, `{"type":"answer","requestId":"q","answer":{"action":"decline"}}`},
		{UiQuit{}, `{"type":"quit"}`},
	}
	for _, c := range cases {
		if got := encode(t, c.message); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
}

func TestAnUnknownOrMissingTypeIsAnError(t *testing.T) {
	for _, text := range []string{`{"type":"nope"}`, `{"text":"hi"}`, `[]`, `"ready"`, `{`} {
		if _, err := DecodeUiMessage([]byte(text)); err == nil {
			t.Errorf("DecodeUiMessage(%s) gave no error", text)
		}
		if _, err := DecodeMainMessage([]byte(text)); err == nil {
			t.Errorf("DecodeMainMessage(%s) gave no error", text)
		}
	}
}

func TestAcpObjectsKeepWhatTheAgentSentAndShowTheirKnownFields(t *testing.T) {
	text := `{"sessionUpdate":"tool_call_update","toolCallId":"t","status":"completed","kind":null,"content":[{"type":"content","content":{"type":"text","text":"one"}},{"type":"diff","path":"/a"},{"type":"content","content":{"type":"text","text":"two"}}],"rawOutput":{"exit_code":3},"_meta":{"terminal_exit":{"exit_code":0}},"future":1}`
	update := MustSessionUpdate(text)
	if got := encode(t, update); got != text {
		t.Errorf("got  %s\nwant %s", got, text)
	}
	if !update.IsToolCall() || update.ToolCallID != "t" || update.Kind != nil || *update.Status != "completed" {
		t.Errorf("read %+v", update)
	}
	if got := update.ContentTexts(); !reflect.DeepEqual(got, []string{"one", "two"}) {
		t.Errorf("content texts %v", got)
	}
	chunk := MustSessionUpdate(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Green."}}`)
	if got, ok := chunk.ChunkText(); !ok || got != "Green." {
		t.Errorf("chunk text %q %v", got, ok)
	}
	usage := MustSessionUpdate(`{"sessionUpdate":"usage_update","used":1,"size":2,"cost":{"amount":1,"currency":"USD"}}`)
	if amount, ok := usage.CostAmount(); !ok || amount != 1 || *usage.Used != 1 || *usage.Size != 2 {
		t.Errorf("usage %+v", usage)
	}
	if _, err := ParseSessionUpdate(`{"sessionUpdate":7}`); err == nil {
		t.Error("an update whose kind is not a string was read")
	}

	var option SessionConfigOption
	grouped := `{"id":"mode","name":"Mode","category":"mode","type":"select","currentValue":"auto","options":[{"group":"g","name":"G","options":[{"value":"default","name":"Manual"},{"value":"auto","name":"Auto"}]},{"value":"plan","name":"Plan"}]}`
	if err := json.Unmarshal([]byte(grouped), &option); err != nil {
		t.Fatal(err)
	}
	values := []string{}
	for _, choice := range option.Choices() {
		values = append(values, choice.Value)
	}
	if !reflect.DeepEqual(values, []string{"default", "auto", "plan"}) || option.CurrentValue.Text != "auto" {
		t.Errorf("choices %v of %+v", values, option)
	}
	options := DecodeConfigOptions(json.RawMessage(`[` + grouped + `,{"id":"x"},{"id":"fast","name":"Fast","type":"boolean","currentValue":true}]`))
	if len(options) != 2 || options[1].ID != "fast" || !options[1].CurrentValue.On || len(options[1].Choices()) != 0 {
		t.Errorf("options %+v", options)
	}
	built := SessionConfigOption{
		ID: "mode", Name: "Mode", Category: Ptr("mode"), Type: ConfigSelect, CurrentValue: TextValue("a"),
		Options: []ConfigEntry{{ConfigChoice: ConfigChoice{Value: "a", Name: "A"}}},
	}
	want := `{"id":"mode","name":"Mode","category":"mode","type":"select","currentValue":"a","options":[{"value":"a","name":"A"}]}`
	if got := encode(t, built); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestAFormKeepsItsFieldsInTheOrderTheyAreAsked(t *testing.T) {
	var question Question
	text := `{"requestId":"q","kind":"form","toolCallId":"t","message":"m","form":{"type":"object","properties":{"zebra":{"type":"string"},"apple":{"type":"string"},"10":{"type":"string"}}}}`
	if err := json.Unmarshal([]byte(text), &question); err != nil {
		t.Fatal(err)
	}
	if got := question.Form.PropertyKeys(); !reflect.DeepEqual(got, []string{"zebra", "apple", "10"}) {
		t.Errorf("keys %v", got)
	}
	if got := encode(t, question); got != text {
		t.Errorf("got  %s\nwant %s", got, text)
	}
	answer := QuestionAnswer{Action: AnswerAccept, Content: json.RawMessage(`{"one":"a","many":["b","c"],"odd":[1],"n":2}`)}
	for key, want := range map[string][]string{"one": {"a"}, "many": {"b", "c"}, "odd": {}, "n": {}, "none": {}} {
		if got := answer.Values(key); !reflect.DeepEqual(got, want) {
			t.Errorf("Values(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestSubagentTagsAndLiveStatuses(t *testing.T) {
	if got := ParentMessage("hi"); got != "<parent-message>\nhi\n</parent-message>" {
		t.Errorf("got %q", got)
	}
	live := map[SubagentStatus]bool{
		SubagentStarting: true, SubagentWorking: true, SubagentBlocked: true, SubagentAsking: true,
		SubagentDone: false, SubagentFailed: false, SubagentCancelled: false, SubagentClosed: false,
	}
	for status, want := range live {
		if IsLive(status) != want {
			t.Errorf("IsLive(%s) = %v", status, !want)
		}
	}
	if UpdateTag != "<subagent-update>" || BackgroundTag != "<background-update>" {
		t.Error("a tag changed")
	}
}

func TestObjectsKeepTheirKeyOrder(t *testing.T) {
	object := Object{{"zebra", 1}, {"apple", Object{{"b", nil}, {"a", "<x>"}}}, {"10", []string{}}}
	if got, want := encode(t, object), `{"zebra":1,"apple":{"b":null,"a":"<x>"},"10":[]}`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	members, ok := ObjectMembers([]byte(` {"b": 1, "a": {"x": [1, 2]}, "b": 2} `))
	if !ok || len(members) != 2 || members[0].Key != "b" || string(members[0].Value) != "2" || members[1].Key != "a" {
		t.Errorf("members %v %v", members, ok)
	}
	if _, ok := ObjectMembers([]byte(`[1]`)); ok {
		t.Error("an array was read as an object")
	}
	indented, err := MarshalIndent(Object{{"drawing", "tiles"}, {"agent", "a&b"}})
	if err != nil || string(indented) != "{\n  \"drawing\": \"tiles\",\n  \"agent\": \"a&b\"\n}" {
		t.Errorf("indented %q %v", indented, err)
	}
}
