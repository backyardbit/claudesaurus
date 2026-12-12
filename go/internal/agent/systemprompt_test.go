package agent

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The prompts must be the TypeScript's, byte for byte. While src/main/systemPrompt.ts exists,
// this reads its two template literals and compares.
func TestThePromptsAreTheTypeScriptsByteForByte(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "src", "main", "systemPrompt.ts"))
	if err != nil {
		t.Skip("the TypeScript source is gone")
	}
	literal := func(name string) string {
		found := regexp.MustCompile("(?s)export const " + name + " = `(.*?[^\\\\])`;").FindSubmatch(source)
		if found == nil {
			t.Fatalf("no %s in systemPrompt.ts", name)
		}
		text := string(found[1])
		if strings.Contains(text, "${") {
			t.Fatalf("%s has a substitution this test does not read", name)
		}
		return strings.NewReplacer("\\`", "`", "\\\\", "\\", "\\$", "$").Replace(text)
	}
	if SystemPromptAppend != literal("SYSTEM_PROMPT_APPEND") {
		t.Error("systemprompt_append.md differs from SYSTEM_PROMPT_APPEND")
	}
	if SubagentPromptAppend != literal("SUBAGENT_PROMPT_APPEND") {
		t.Error("systemprompt_subagent.md differs from SUBAGENT_PROMPT_APPEND")
	}
	if !strings.HasPrefix(SystemPromptAppend, "# Claudesaurus\n\nYou are running in Claudesaurus") ||
		!strings.HasSuffix(SystemPromptAppend, "run it in the foreground.") ||
		!strings.Contains(SystemPromptAppend, "A fenced ```html code block") {
		t.Error("the system prompt is not the one expected")
	}
	if !strings.HasPrefix(SubagentPromptAppend, "# You are a subagent\n\n") || !strings.HasSuffix(SubagentPromptAppend, "as you would your task.") {
		t.Error("the subagent prompt is not the one expected")
	}
}
