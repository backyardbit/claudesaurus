// Package chatsocket is the Unix socket each chat listens on, the port of
// src/main/chatSocket.ts. The chat's MCP server, its subagents and other panes reach the chat
// through it. The socket path, the record that publishes it and the wire format are the same as
// the TypeScript's, so a TypeScript chat and a Go chat can talk to each other.
package chatsocket

import (
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// The types of message a chat takes.
const (
	Draft             = "draft"
	Celebrate         = "celebrate"
	SpawnSubagent     = "spawnSubagent"
	ListSubagents     = "listSubagents"
	WaitForBackground = "waitForBackground"
	CancelSubagent    = "cancelSubagent"
	AskParent         = "askParent"
	SubagentQuestion  = "subagentQuestion"
	SubagentReply     = "subagentReply"
	SubagentFailed    = "subagentFailed"
	MessageSubagent   = "messageSubagent"
	ParentMessage     = "parentMessage"
)

// Message is one request to a chat. Type says which of the other fields count:
//
//	draft             Text
//	celebrate         PR (nil when the caller named no pull request)
//	spawnSubagent     Agent (nil for the chat's own), Title, Task, Model (nil for the default), Isolation,
//	                  Host (nil for this machine)
//	listSubagents
//	waitForBackground IDs, Waiting
//	cancelSubagent    ID
//	askParent         Question
//	subagentQuestion  From, Question
//	subagentReply     From, Reply, SessionID (nil when the session cannot be resumed)
//	subagentFailed    From, Reason
//	messageSubagent   ID, Text
//	parentMessage     Text
type Message struct {
	Type      string
	Text      string
	PR        *int64
	Agent     *string
	Title     string
	Task      string
	Model     *string
	Isolation string
	IDs       []string
	Waiting   bool
	ID        string
	Question  string
	From      string
	Host      *string
	Reply     string
	SessionID *string
	Reason    string
}

func nullable(text *string) string {
	if text == nil {
		return "null"
	}
	return jsfmt.Quote(*text)
}

// Encode writes the message as the one line of JSON the socket takes, with every key the
// TypeScript chat's schema requires.
func (m Message) Encode() string {
	var b strings.Builder
	field := func(key, value string) { b.WriteString(`,"` + key + `":` + value) }
	b.WriteString(`{"type":` + jsfmt.Quote(m.Type))
	switch m.Type {
	case Draft, ParentMessage:
		field("text", jsfmt.Quote(m.Text))
	case Celebrate:
		if m.PR == nil {
			field("pr", "null")
		} else {
			field("pr", strconv.FormatInt(*m.PR, 10))
		}
	case SpawnSubagent:
		field("agent", nullable(m.Agent))
		field("title", jsfmt.Quote(m.Title))
		field("task", jsfmt.Quote(m.Task))
		field("model", nullable(m.Model))
		field("isolation", jsfmt.Quote(m.Isolation))
		field("host", nullable(m.Host))
	case WaitForBackground:
		ids := make([]string, len(m.IDs))
		for i, id := range m.IDs {
			ids[i] = jsfmt.Quote(id)
		}
		field("ids", "["+strings.Join(ids, ",")+"]")
		field("waiting", strconv.FormatBool(m.Waiting))
	case CancelSubagent:
		field("id", jsfmt.Quote(m.ID))
	case AskParent:
		field("question", jsfmt.Quote(m.Question))
	case SubagentQuestion:
		field("from", jsfmt.Quote(m.From))
		field("question", jsfmt.Quote(m.Question))
	case SubagentReply:
		field("from", jsfmt.Quote(m.From))
		field("reply", jsfmt.Quote(m.Reply))
		field("sessionId", nullable(m.SessionID))
	case SubagentFailed:
		field("from", jsfmt.Quote(m.From))
		field("reason", jsfmt.Quote(m.Reason))
	case MessageSubagent:
		field("id", jsfmt.Quote(m.ID))
		field("text", jsfmt.Quote(m.Text))
	}
	b.WriteByte('}')
	return b.String()
}

// Parse reads one line of JSON as a message. ok is false for anything the TypeScript chat's
// schema refuses: an unknown type, a missing key, or a value of the wrong kind.
func Parse(line []byte) (message Message, ok bool) {
	object, ok := jsfmt.AsObject(line)
	if !ok {
		return Message{}, false
	}
	m := Message{}
	if m.Type, ok = object.String("type"); !ok {
		return Message{}, false
	}
	switch m.Type {
	case Draft, ParentMessage:
		m.Text, ok = object.String("text")
	case Celebrate:
		raw, present := object["pr"]
		switch {
		case !present:
			ok = false
		case jsfmt.IsNull(raw):
		default:
			var pr int64
			pr, ok = jsfmt.AsInt(raw)
			m.PR = &pr
		}
	case SpawnSubagent:
		var okTitle, okTask, okModel, okIsolation, okHost bool
		m.Agent, ok = object.NullableString("agent")
		m.Title, okTitle = object.String("title")
		m.Task, okTask = object.String("task")
		m.Model, okModel = object.NullableString("model")
		m.Isolation, okIsolation = object.String("isolation")
		m.Host, okHost = object.NullableString("host")
		ok = ok && okTitle && okTask && okModel && okIsolation && okHost &&
			(m.Isolation == "shared" || m.Isolation == "worktree")
	case ListSubagents:
	case WaitForBackground:
		var okWaiting bool
		m.IDs, ok = object.Strings("ids")
		m.Waiting, okWaiting = object.Bool("waiting")
		ok = ok && okWaiting
	case CancelSubagent:
		m.ID, ok = object.String("id")
	case AskParent:
		m.Question, ok = object.String("question")
	case SubagentQuestion:
		var okQuestion bool
		m.From, ok = object.String("from")
		m.Question, okQuestion = object.String("question")
		ok = ok && okQuestion
	case SubagentReply:
		var okReply, okSession bool
		m.From, ok = object.String("from")
		m.Reply, okReply = object.String("reply")
		m.SessionID, okSession = object.NullableString("sessionId")
		ok = ok && okReply && okSession
	case SubagentFailed:
		var okReason bool
		m.From, ok = object.String("from")
		m.Reason, okReason = object.String("reason")
		ok = ok && okReason
	case MessageSubagent:
		var okText bool
		m.ID, ok = object.String("id")
		m.Text, okText = object.String("text")
		ok = ok && okText
	default:
		ok = false
	}
	if !ok {
		return Message{}, false
	}
	return m, true
}
