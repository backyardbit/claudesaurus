package agent

import _ "embed"

// The prompts are kept as files beside this one, byte for byte the text of the template literals
// in src/main/systemPrompt.ts, since they are full of backticks.

// SystemPromptAppend is added to an agent's system prompt, or given to it as context with its
// first prompt: how replies are shown in the chat, and how to use the chat's tools.
//
//go:embed systemprompt_append.md
var SystemPromptAppend string

// SubagentPromptAppend follows SystemPromptAppend for an agent that another agent started.
//
//go:embed systemprompt_subagent.md
var SubagentPromptAppend string
