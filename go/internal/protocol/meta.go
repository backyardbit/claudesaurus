package protocol

import (
	"encoding/json"
	"strings"
)

// The parsers below read what agents attach to tool calls. They port the zod schemas of
// src/shared/meta.ts, and are as forgiving: a field of the wrong type is left out, and nothing is
// ever an error.

// PatchHunk is one hunk of the patch an edit made.
type PatchHunk struct {
	OldStart float64
	NewStart float64
	Lines    []string
}

// ToolResponse is what Claude Code reports of a finished tool.
type ToolResponse struct {
	Stdout   *string
	Stderr   *string
	NumFiles *float64
	NumLines *float64
	// StructuredPatch is nil when there is none, or when any of its hunks is malformed.
	StructuredPatch []PatchHunk
}

// Todo is one entry of a todo list tool's input.
type Todo struct {
	Status *string
}

// ToolInput is the part of a tool call's rawInput the chat shows.
type ToolInput struct {
	FilePath     *string
	NotebookPath *string
	Content      *string
	// Command is the "command" field, or failing that "CommandLine", or "command_line".
	Command      *string
	Description  *string
	Pattern      *string
	URL          *string
	Query        *string
	SubagentType *string
	Skill        *string
	// Todos is nil when there are none, or when any entry is not an object.
	Todos []Todo
}

// ParseToolInput reads a tool call's rawInput. Anything but an object reads as empty.
func ParseToolInput(raw json.RawMessage) ToolInput {
	members, ok := ObjectMembers(raw)
	if !ok {
		return ToolInput{}
	}
	var input ToolInput
	var commandLine, commandLineSnake *string
	for _, member := range members {
		value := optionalString(member.Value)
		switch member.Key {
		case "file_path":
			input.FilePath = value
		case "notebook_path":
			input.NotebookPath = value
		case "content":
			input.Content = value
		case "command":
			input.Command = value
		case "CommandLine":
			commandLine = value
		case "command_line":
			commandLineSnake = value
		case "description":
			input.Description = value
		case "pattern":
			input.Pattern = value
		case "url":
			input.URL = value
		case "query":
			input.Query = value
		case "subagent_type":
			input.SubagentType = value
		case "skill":
			input.Skill = value
		case "todos":
			input.Todos = parseTodos(member.Value)
		}
	}
	if input.Command == nil {
		input.Command = commandLine
	}
	if input.Command == nil {
		input.Command = commandLineSnake
	}
	return input
}

func parseTodos(raw json.RawMessage) []Todo {
	items, ok := arrayOf(raw)
	if !ok {
		return nil
	}
	todos := make([]Todo, 0, len(items))
	for _, item := range items {
		if !isObject(item) {
			return nil
		}
		todos = append(todos, Todo{Status: optionalString(Field(item, "status"))})
	}
	return todos
}

// contentText joins the text of a list of text content blocks, and reports false when the value
// is not such a list.
func contentText(raw json.RawMessage) (string, bool) {
	items, ok := arrayOf(raw)
	if !ok {
		return "", false
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if kind, _ := stringOf(Field(item, "type")); kind != "text" {
			return "", false
		}
		text, ok := stringOf(Field(item, "text"))
		if !ok {
			return "", false
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n"), true
}

// ParseToolOutput reads the text of a tool call's rawOutput, in whichever of the shapes agents
// use for it, and nil when it is in none of them.
func ParseToolOutput(raw json.RawMessage) *string {
	if text, ok := stringOf(raw); ok {
		return &text
	}
	if !isObject(raw) {
		return nil
	}
	if text, ok := contentText(Field(Field(raw, "result"), "content")); ok {
		return &text
	}
	if text, ok := contentText(Field(raw, "content")); ok {
		return &text
	}
	for _, key := range []string{"formatted_output", "result", "output"} {
		if text, ok := stringOf(Field(raw, key)); ok {
			return &text
		}
	}
	return nil
}

// TerminalExit is the end of a terminal a tool ran in.
type TerminalExit struct {
	ExitCode *float64
}

// TerminalMeta is what an agent says about a tool call's terminal in its _meta.
type TerminalMeta struct {
	// Info is set when the call has a terminal.
	Info bool
	// Output is everything the terminal printed, and OutputDelta what it printed since.
	Output      *string
	OutputDelta *string
	// Exit is set once the terminal has exited.
	Exit *TerminalExit
}

// ParseTerminalMeta reads the terminal fields of a tool call's _meta.
func ParseTerminalMeta(raw json.RawMessage) TerminalMeta {
	var meta TerminalMeta
	if !isObject(raw) {
		return meta
	}
	meta.Info = isObject(Field(raw, "terminal_info"))
	data := func(key string) *string {
		value := Field(raw, key)
		if !isObject(value) {
			return nil
		}
		return optionalString(Field(value, "data"))
	}
	meta.Output = data("terminal_output")
	meta.OutputDelta = data("terminal_output_delta")
	if exit := Field(raw, "terminal_exit"); isObject(exit) {
		code := Field(exit, "exit_code")
		if number, ok := numberOf(code); ok {
			meta.Exit = &TerminalExit{ExitCode: &number}
		} else if isNull(code) {
			meta.Exit = &TerminalExit{}
		}
	}
	return meta
}

// ClaudeCodeMeta is what the Claude Code adapter attaches to a tool call's _meta.
type ClaudeCodeMeta struct {
	ToolName        *string
	ParentToolUseID *string
	ToolResponse    *ToolResponse
}

// ParseClaudeCodeMeta reads the claudeCode part of a tool call's _meta.
func ParseClaudeCodeMeta(raw json.RawMessage) ClaudeCodeMeta {
	var meta ClaudeCodeMeta
	claude := Field(raw, "claudeCode")
	if !isObject(claude) {
		return meta
	}
	meta.ToolName = optionalString(Field(claude, "toolName"))
	meta.ParentToolUseID = optionalString(Field(claude, "parentToolUseId"))
	response := Field(claude, "toolResponse")
	if !isObject(response) {
		return meta
	}
	meta.ToolResponse = &ToolResponse{
		Stdout:          optionalString(Field(response, "stdout")),
		Stderr:          optionalString(Field(response, "stderr")),
		NumFiles:        optionalNumber(Field(response, "numFiles")),
		NumLines:        optionalNumber(Field(response, "numLines")),
		StructuredPatch: parsePatch(Field(response, "structuredPatch")),
	}
	return meta
}

func parsePatch(raw json.RawMessage) []PatchHunk {
	items, ok := arrayOf(raw)
	if !ok {
		return nil
	}
	hunks := make([]PatchHunk, 0, len(items))
	for _, item := range items {
		oldStart, okOld := numberOf(Field(item, "oldStart"))
		newStart, okNew := numberOf(Field(item, "newStart"))
		lines, okLines := arrayOf(Field(item, "lines"))
		if !okOld || !okNew || !okLines {
			return nil
		}
		hunk := PatchHunk{OldStart: oldStart, NewStart: newStart, Lines: make([]string, 0, len(lines))}
		for _, line := range lines {
			text, ok := stringOf(line)
			if !ok {
				return nil
			}
			hunk.Lines = append(hunk.Lines, text)
		}
		hunks = append(hunks, hunk)
	}
	return hunks
}

// DecodeConfigOptions reads a list of config options, leaving out the entries it cannot read. A
// value that is not a list reads as empty.
func DecodeConfigOptions(raw json.RawMessage) []SessionConfigOption {
	options := []SessionConfigOption{}
	items, _ := arrayOf(raw)
	for _, item := range items {
		var option SessionConfigOption
		if option.UnmarshalJSON(item) == nil {
			options = append(options, option)
		}
	}
	return options
}
