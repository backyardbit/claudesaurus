package protocol

// The tags that wrap messages the chat writes into a conversation on someone else's behalf.
const (
	UpdateTag     = "<subagent-update>"
	ParentTag     = "<parent-message>"
	BackgroundTag = "<background-update>"
)
