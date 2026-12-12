// Package mcp is the claudesaurus MCP server, the port of src/main/mcpServer.ts: a small
// JSON-RPC server on stdin and stdout that the chat hands to its agent. Its tools let the agent
// celebrate a merged pull request, run and steer subagents, and wait on background commands.
// Each tool call becomes one message on the chat's socket.
//
// The tool definitions are written out byte for byte as the TypeScript server writes them,
// since agents key permissions and cached prompts on them. cmd/mcp-smoke prints them for a diff
// against the TypeScript server.
package mcp

import (
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// property is one input of a tool. Its JSON keys come in the order type, enum, items,
// description, the order the TypeScript writes them in.
type property struct {
	name        string
	kind        string
	enum        []string
	items       string
	description string
}

// Tool is the definition of one tool.
type Tool struct {
	Name        string
	Title       string
	Description string

	properties []property
	required   []string
	readOnly   bool
	// harmless adds destructiveHint: false, for a tool that changes things without losing any.
	harmless bool
	// alwaysLoad asks Claude Code to keep the tool loaded instead of deferring it.
	alwaysLoad bool
}

func quoteAll(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = jsfmt.Quote(value)
	}
	return "[" + strings.Join(quoted, ",") + "]"
}

func (p property) json() string {
	var b strings.Builder
	b.WriteString(`{"type":` + jsfmt.Quote(p.kind))
	if p.enum != nil {
		b.WriteString(`,"enum":` + quoteAll(p.enum))
	}
	if p.items != "" {
		b.WriteString(`,"items":{"type":` + jsfmt.Quote(p.items) + `}`)
	}
	b.WriteString(`,"description":` + jsfmt.Quote(p.description) + `}`)
	return b.String()
}

// JSON is the definition as tools/list gives it.
func (t Tool) JSON() string {
	var b strings.Builder
	b.WriteString(`{"name":` + jsfmt.Quote(t.Name))
	b.WriteString(`,"title":` + jsfmt.Quote(t.Title))
	b.WriteString(`,"description":` + jsfmt.Quote(t.Description))
	b.WriteString(`,"inputSchema":{"type":"object","properties":{`)
	for i, p := range t.properties {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(jsfmt.Quote(p.name) + ":" + p.json())
	}
	b.WriteString(`},"additionalProperties":false`)
	if len(t.required) > 0 {
		b.WriteString(`,"required":` + quoteAll(t.required))
	}
	b.WriteString(`},"annotations":{"readOnlyHint":` + strconv.FormatBool(t.readOnly) + `,"openWorldHint":false`)
	if t.harmless {
		b.WriteString(`,"destructiveHint":false`)
	}
	b.WriteByte('}')
	if t.alwaysLoad {
		b.WriteString(`,"_meta":{"anthropic/alwaysLoad":true}`)
	}
	b.WriteByte('}')
	return b.String()
}

var tools = []Tool{
	{
		Name:        "celebrate",
		Title:       "Celebrate",
		Description: "Plays a short party animation in the Claudesaurus chat. Call it once, right after a pull request from this conversation is merged (for example when `gh pr merge` succeeds), and for nothing else.",
		properties: []property{
			{name: "pr", kind: "integer", description: "The number of the pull request that was merged."},
		},
		readOnly: true,
	},
	{
		Name:        "spawn_subagent",
		Title:       "Spawn subagent",
		Description: "Starts a subagent: another coding agent in its own Rex pane, working in this folder on a task you give it. Use it whenever the user asks for a subagent or another agent, instead of a subagent tool of your own. It returns at once. When the subagent finishes, the chat sends you its reply in a <subagent-update> message, so never sleep, poll or wait for it: carry on, and end your turn when nothing is left. The subagent sees nothing of this conversation, so the task must be a complete brief.",
		properties: []property{
			{
				name:        "agent",
				kind:        "string",
				description: "Which agent to run: claude, codex, grok, cursor, antigravity, opencode, kiro, muse or pi. Leave it out to run the same agent as you. Gemini models such as gemini-4-neon run through antigravity.",
			},
			{
				name:        "title",
				kind:        "string",
				description: "A short name for the task, a few words, shown to the user.",
			},
			{
				name:        "task",
				kind:        "string",
				description: "The full prompt the subagent starts with: the goal, the files and facts it needs, the constraints, and what its final reply should contain.",
			},
			{
				name:        "model",
				kind:        "string",
				description: "A model to start the subagent with, if not its default.",
			},
			{
				name:        "isolation",
				kind:        "string",
				enum:        []string{"shared", "worktree"},
				description: "shared (the default) works in this folder. worktree gives the subagent its own git worktree and branch, made from HEAD without uncommitted changes, for work that edits code alongside you or other subagents.",
			},
			{
				name:        "host",
				kind:        "string",
				description: "Another of the user's machines to run it on: a host's label from `rex hosts`. Leave it out to run it on this machine. There it works in the same folder relative to the home folder, so it sees that machine's copy of the files, not your uncommitted or unpushed changes. First Claudesaurus makes sure Rex and Claudesaurus there are new enough, and updates them if not, which can take a few minutes; updating Rex restarts it there. isolation: worktree works only on this machine for now.",
			},
		},
		required: []string{"title", "task"},
	},
	{
		Name:        "list_subagents",
		Title:       "List subagents",
		Description: "Lists the subagents this chat started, with their status (working, blocked on a permission prompt, done, failed, cancelled, or closed) and, for each that finished a turn, its last reply. Use it when the user asks about them. You do not need it to learn when one finishes: the chat tells you.",
		readOnly:    true,
	},
	{
		Name:        "cancel_subagent",
		Title:       "Cancel subagent",
		Description: "Stops a running subagent's turn, by the id spawn_subagent returned. Its pane closes by itself. Use it when the user asks to stop one, or to run fewer: then cancel the extras and start no replacements.",
		properties: []property{
			{name: "id", kind: "string", description: "The subagent's id, block:…"},
		},
		required: []string{"id"},
		harmless: true,
	},
	{
		Name:        "message_subagent",
		Title:       "Message subagent",
		Description: "Sends a message to a subagent you started, by its id: the answer to a question it asked with ask_parent, a correction, or follow-up work. It is steered into the subagent's turn if it is working, and reopens it where it left off if it has finished. Returns at once; the subagent's reply comes to you in a <subagent-update> message when that turn ends.",
		properties: []property{
			{name: "id", kind: "string", description: "The subagent's id, block:…"},
			{
				name:        "text",
				kind:        "string",
				description: "The message. The subagent sees only this, not your conversation.",
			},
		},
		required: []string{"id", "text"},
		harmless: true,
	},
	{
		Name:        "wait_for_background",
		Title:       "Wait for background commands",
		Description: "Marks commands you ran in the background as ones you wait on, by the id your shell gave each. The chat then shows you as waiting on them, keeps you (and, for a subagent, your pane) running, and wakes you with a <background-update> when each one exits, unless your agent wakes you itself. Call it right after starting such a command, then carry on or end your turn; never sleep or poll. Do not mark commands you leave running, such as dev servers. waiting: false unmarks them. Returns at once.",
		properties: []property{
			{
				name:        "ids",
				kind:        "array",
				items:       "string",
				description: "Each background command's id as your shell reported it (for Claude Code, the ID in 'Command running in background with ID: …'), or, when your shell gave none, the command line exactly as you ran it.",
			},
			{
				name:        "waiting",
				kind:        "boolean",
				description: "true (the default) to wait on them, false to stop waiting.",
			},
		},
		required:   []string{"ids"},
		readOnly:   true,
		alwaysLoad: true,
	},
}

// askParent is listed only for a chat that was started as a subagent.
var askParent = Tool{
	Name:        "ask_parent",
	Title:       "Ask the agent that started you",
	Description: "Asks the agent that started you a question, when you need a decision, knowledge or advice you do not have. It returns at once, and the answer arrives later as a message wrapped in <parent-message>. Carry on with work that does not depend on the answer, then end your turn; never sleep or poll for it.",
	properties: []property{
		{
			name:        "question",
			kind:        "string",
			description: "The question, with the context needed to answer it: that agent cannot see your conversation.",
		},
	},
	required: []string{"question"},
	harmless: true,
}

// Tools is the tools the server lists: the chat's, and ask_parent too for a subagent.
func Tools(subagent bool) []Tool {
	if !subagent {
		return tools
	}
	return append(tools[:len(tools):len(tools)], askParent)
}

// ToolsJSON is the result of tools/list.
func ToolsJSON(subagent bool) string {
	list := Tools(subagent)
	definitions := make([]string, len(list))
	for i, tool := range list {
		definitions[i] = tool.JSON()
	}
	return `{"tools":[` + strings.Join(definitions, ",") + `]}`
}
