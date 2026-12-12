package subagents

import (
	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
)

// Chat is what a chat does with the messages on its socket that are not about its subagents.
type Chat struct {
	// Celebrate plays the party for a merged pull request, nil when the caller named none.
	Celebrate func(pr *int64)
	// WaitForBackground marks background commands as waited on, or not, and says what it did.
	WaitForBackground func(ids []string, waiting bool) (string, error)
	// ParentBlock is the pane of the chat that started this one as a subagent (the
	// --parent-block flag), "" for a chat that is no subagent.
	ParentBlock string
	// ParentSocket is where a subagent on another machine reaches the chat that started it
	// (the --parent-socket flag, with its ~ expanded), "" for one started on this machine.
	ParentSocket string
	// Asked is told that a question went to the parent, which keeps a subagent's pane open
	// for the answer. It may be nil.
	Asked func()
	// ParentMessage takes a message from the parent, already wrapped in <parent-message>,
	// for the chat's agent.
	ParentMessage func(wrapped string)
	// Draft puts text in the chat's composer.
	Draft func(text string)
}

// Handler is the chat socket's handler: the dispatch of src/main/main.ts. It hands each
// message to the manager or to chat and gives the same answers as the TypeScript.
func (m *Manager) Handler(chat Chat) chatsocket.Handler {
	answer := func(text string, err error) (*string, error) {
		if err != nil {
			return nil, err
		}
		return &text, nil
	}
	return func(message chatsocket.Message) (*string, error) {
		switch message.Type {
		case chatsocket.Celebrate:
			chat.Celebrate(message.PR)
		case chatsocket.SpawnSubagent:
			return answer(m.Spawn(Request{
				Agent: message.Agent, Title: message.Title, Task: message.Task, Model: message.Model,
				Isolation: message.Isolation, Host: message.Host,
			}))
		case chatsocket.ListSubagents:
			return answer(m.Describe(), nil)
		case chatsocket.WaitForBackground:
			return answer(chat.WaitForBackground(message.IDs, message.Waiting))
		case chatsocket.CancelSubagent:
			return answer(m.Cancel(message.ID))
		case chatsocket.AskParent:
			reply, err := chatsocket.QuestionParent(chat.ParentBlock, chat.ParentSocket, m.options.Rex.Block, message.Question)
			if err == nil && chat.Asked != nil {
				chat.Asked()
			}
			return answer(reply, err)
		case chatsocket.SubagentQuestion:
			return answer(m.ReceiveQuestion(message.From, message.Question))
		case chatsocket.SubagentReply:
			return nil, m.ReceiveReply(message.From, message.Reply, message.SessionID)
		case chatsocket.SubagentFailed:
			return nil, m.ReceiveFailure(message.From, message.Reason)
		case chatsocket.MessageSubagent:
			return answer(m.Message(message.ID, message.Text))
		case chatsocket.ParentMessage:
			chat.ParentMessage(ParentMessage(message.Text))
			return answer("Delivered.", nil)
		case chatsocket.Draft:
			chat.Draft(message.Text)
		}
		return nil, nil
	}
}
