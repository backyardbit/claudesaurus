package protocol

// The tags that wrap messages the chat writes into a conversation on someone else's behalf.
const (
	UpdateTag     = "<subagent-update>"
	ParentTag     = "<parent-message>"
	BackgroundTag = "<background-update>"
)

// ParentMessage wraps a message from the agent that started a subagent.
func ParentMessage(text string) string {
	return ParentTag + "\n" + text + "\n</parent-message>"
}

// IsLive reports whether a subagent with this status is still running.
func IsLive(status SubagentStatus) bool {
	switch status {
	case SubagentStarting, SubagentWorking, SubagentBlocked, SubagentAsking:
		return true
	}
	return false
}
