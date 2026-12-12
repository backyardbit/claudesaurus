package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The cases of src/shared/meta.test.ts.

func TestReadsTheAdaptersFieldsAndLeavesOutTheOnesOfAnotherType(t *testing.T) {
	meta := ParseClaudeCodeMeta(json.RawMessage(`{
		"claudeCode": {
			"toolName": "Edit",
			"parentToolUseId": 7,
			"toolResponse": {
				"stdout": "ok",
				"numFiles": "two",
				"structuredPatch": [{"oldStart": 1, "newStart": 1, "lines": ["-a", "+b"]}]
			}
		}
	}`))
	want := ClaudeCodeMeta{
		ToolName: Ptr("Edit"),
		ToolResponse: &ToolResponse{
			Stdout:          Ptr("ok"),
			StructuredPatch: []PatchHunk{{OldStart: 1, NewStart: 1, Lines: []string{"-a", "+b"}}},
		},
	}
	if !reflect.DeepEqual(meta, want) {
		t.Errorf("got %+v, want %+v", meta, want)
	}
}

func TestHasNoFieldsForAMessageWithoutTheAdaptersMeta(t *testing.T) {
	if got := ParseClaudeCodeMeta(nil); !reflect.DeepEqual(got, ClaudeCodeMeta{}) {
		t.Errorf("got %+v", got)
	}
	if got := ParseClaudeCodeMeta(json.RawMessage(`{"other": true}`)); !reflect.DeepEqual(got, ClaudeCodeMeta{}) {
		t.Errorf("got %+v", got)
	}
}

func TestDropsAMalformedPatchRatherThanTheWholeResponse(t *testing.T) {
	meta := ParseClaudeCodeMeta(json.RawMessage(
		`{"claudeCode": {"toolResponse": {"stdout": "ok", "structuredPatch": [{"oldStart": "1"}]}}}`,
	))
	if meta.ToolResponse == nil || meta.ToolResponse.Stdout == nil || *meta.ToolResponse.Stdout != "ok" {
		t.Fatalf("got %+v", meta.ToolResponse)
	}
	if meta.ToolResponse.StructuredPatch != nil {
		t.Errorf("kept the patch %+v", meta.ToolResponse.StructuredPatch)
	}
}

func TestReadsAToolsInputWhateverElseItHolds(t *testing.T) {
	input := ParseToolInput(json.RawMessage(`{"command": "ls", "timeout": 5, "todos": [{"status": "completed"}]}`))
	if input.Command == nil || *input.Command != "ls" {
		t.Errorf("command %v", input.Command)
	}
	if !reflect.DeepEqual(input.Todos, []Todo{{Status: Ptr("completed")}}) {
		t.Errorf("todos %+v", input.Todos)
	}
	if got := ParseToolInput(json.RawMessage(`{"command": ["ls"]}`)).Command; got != nil {
		t.Errorf("command %v", *got)
	}
	if got := ParseToolInput(json.RawMessage(`"not an object"`)); !reflect.DeepEqual(got, ToolInput{}) {
		t.Errorf("got %+v", got)
	}
	if got := ParseToolOutput(json.RawMessage(`{"text": "x"}`)); got != nil {
		t.Errorf("got %q", *got)
	}
	if got := ParseToolOutput(json.RawMessage(`"x"`)); got == nil || *got != "x" {
		t.Errorf("got %v", got)
	}
	got := ParseToolOutput(json.RawMessage(`{"result": {"content": [{"type": "text", "text": "Started"}]}, "error": null}`))
	if got == nil || *got != "Started" {
		t.Errorf("got %v", got)
	}
}

// Beyond the TypeScript cases: the fallbacks the schemas spell out.

func TestACommandIsReadFromWhicheverNameTheAgentUses(t *testing.T) {
	for text, want := range map[string]string{
		`{"CommandLine": "a"}`:                                     "a",
		`{"command_line": "b"}`:                                    "b",
		`{"command_line": "b", "CommandLine": "a"}`:                "a",
		`{"command": "c", "CommandLine": "a"}`:                     "c",
		`{"command": null, "CommandLine": 4, "command_line": "b"}`: "b",
	} {
		if got := ParseToolInput(json.RawMessage(text)).Command; got == nil || *got != want {
			t.Errorf("%s: got %v, want %q", text, got, want)
		}
	}
	if got := ParseToolInput(json.RawMessage(`{"todos": [{"status": "x"}, 3]}`)).Todos; got != nil {
		t.Errorf("todos %+v", got)
	}
}

func TestAToolsOutputIsReadFromEachShapeAgentsUse(t *testing.T) {
	for text, want := range map[string]string{
		`{"content": [{"type": "text", "text": "a"}, {"type": "text", "text": "b"}]}`: "a\nb",
		`{"formatted_output": "f", "output": "o"}`:                                    "f",
		`{"result": "r"}`: "r",
		`{"output": "o"}`: "o",
	} {
		if got := ParseToolOutput(json.RawMessage(text)); got == nil || *got != want {
			t.Errorf("%s: got %v, want %q", text, got, want)
		}
	}
	for _, text := range []string{`null`, `7`, `{"content": [{"type": "image"}]}`, `{"result": {"content": "x"}}`} {
		if got := ParseToolOutput(json.RawMessage(text)); got != nil {
			t.Errorf("%s: got %q", text, *got)
		}
	}
}

func TestReadsATerminalsOutputAndExit(t *testing.T) {
	meta := ParseTerminalMeta(json.RawMessage(
		`{"terminal_info": {"terminal_id": "t"}, "terminal_output": {"data": "hi"}, "terminal_output_delta": {"data": 4}, "terminal_exit": {"exit_code": null, "signal": null}}`,
	))
	if !meta.Info || meta.Output == nil || *meta.Output != "hi" || meta.OutputDelta != nil {
		t.Errorf("got %+v", meta)
	}
	if meta.Exit == nil || meta.Exit.ExitCode != nil {
		t.Errorf("exit %+v", meta.Exit)
	}
	exited := ParseTerminalMeta(json.RawMessage(`{"terminal_exit": {"exit_code": 3}}`))
	if exited.Info || exited.Exit == nil || *exited.Exit.ExitCode != 3 {
		t.Errorf("got %+v", exited)
	}
	if got := ParseTerminalMeta(json.RawMessage(`{"terminal_exit": {"exit_code": "3"}}`)); got.Exit != nil {
		t.Errorf("exit %+v", got.Exit)
	}
	if got := ParseTerminalMeta(nil); got != (TerminalMeta{}) {
		t.Errorf("got %+v", got)
	}
}
