package agent

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// Agent is one agent session, as the rest of the chat drives it. A Session is one that runs a
// real agent, and a ReplayAgent one that plays a recording back.
//
// Where the TypeScript methods return promises, these return when the work is done: Prompt of a
// Session returns when its turn has ended. Call them from a goroutine to carry on meanwhile.
type Agent interface {
	Start()
	Prompt(text string, images []protocol.PromptImage)
	// Reserve is Prompt in two steps, for a caller that cannot wait for the turn but has to keep
	// its prompts in order: it takes the prompt's place in line at once and returns what is left
	// to do, to be run on a goroutine. Nil means nothing is left.
	Reserve(text string, images []protocol.PromptImage) (run func())
	Steer(text string, images []protocol.PromptImage)
	Cancel()
	// ResolvePermission answers a permission request with one of its options, or with nil for
	// no answer.
	ResolvePermission(requestID string, optionID *string)
	AnswerQuestion(requestID string, answer protocol.QuestionAnswer)
	// SetConfig changes a config option. It returns the session's options as they are
	// afterwards, and false when the change could not be made.
	SetConfig(configID string, value protocol.ConfigValue) ([]protocol.SessionConfigOption, bool)
	NewSession()
	ListSessions()
	Resume(sessionID string)
	Authenticate(methodID string)
	RetryAuth()
	Dispose()
}

const replayParagraph = "This is replayed text, streamed in small pieces the way a real answer arrives, with `inline code`, **bold words** and enough length to wrap across several lines of the conversation. "

const (
	replayInterval = 30 * time.Millisecond
	replayWords    = 240
)

var (
	recordedAgent    = protocol.AgentIdentity{ID: "claude-acp", Name: "Claude"}
	recordedFeatures = protocol.AgentFeatures{Resume: true, Steer: true, SystemPrompt: true, EmbeddedContext: true}
	afterSpace       = regexp.MustCompile(`[^ ]* |[^ ]+$`)
)

// ReplayAgent plays back the messages.jsonl of a debug capture, for --replay, and answers every
// prompt with the same paragraph of text, streamed a word at a time.
type ReplayAgent struct {
	file     string
	emit     func(protocol.MainMessage)
	interval time.Duration

	mu        sync.Mutex
	sessionID string
	stop      chan struct{}
}

// NewReplayAgent makes an agent that replays file to emit.
func NewReplayAgent(file string, emit func(protocol.MainMessage)) *ReplayAgent {
	return &ReplayAgent{file: file, emit: emit, interval: replayInterval}
}

// upgrade reads a recorded message, filling in what recordings made by older versions lack: a
// session's agent and features, and the session of a turn's end.
func upgrade(line []byte, sessionID string) (protocol.MainMessage, error) {
	message, err := protocol.DecodeMainMessage(line)
	if err != nil {
		return nil, err
	}
	switch m := message.(type) {
	case protocol.MainTurnEnded:
		if protocol.IsNull(protocol.Field(line, "sessionId")) {
			m.SessionID = sessionID
		}
		return m, nil
	case protocol.MainSession:
		session := protocol.Field(line, "session")
		if protocol.Field(session, "agent") == nil {
			m.Session.Agent = recordedAgent
		}
		if protocol.Field(session, "features") == nil {
			m.Session.Features = recordedFeatures
		}
		return m, nil
	}
	return message, nil
}

// Start emits the recording. Where the TypeScript throws on a file it cannot read, this says so
// in the chat.
func (r *ReplayAgent) Start() {
	data, err := os.ReadFile(r.file)
	if err != nil {
		r.emit(protocol.MainError{Fatal: true, Message: "Could not read the recording: " + ErrorMessage(err)})
		return
	}
	for number, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		r.mu.Lock()
		message, err := upgrade([]byte(line), r.sessionID)
		if session, ok := message.(protocol.MainSession); ok {
			r.sessionID = session.Session.SessionID
		}
		r.mu.Unlock()
		if err != nil {
			r.emit(protocol.MainError{Fatal: true, Message: fmt.Sprintf("Could not read line %d of the recording: %s", number+1, ErrorMessage(err))})
			return
		}
		r.emit(message)
	}
}

func (r *ReplayAgent) stopTimer() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stop != nil {
		close(r.stop)
	}
	r.stop = nil
}

// Reserve starts the turn at once, as Prompt does, and leaves nothing to run.
func (r *ReplayAgent) Reserve(text string, images []protocol.PromptImage) func() {
	r.Prompt(text, images)
	return nil
}

// Prompt starts a turn that streams the paragraph, and returns at once. The prompt "wait"
// starts a turn that never ends, to try the chat's stop on.
func (r *ReplayAgent) Prompt(text string, _ []protocol.PromptImage) {
	r.mu.Lock()
	sessionID := r.sessionID
	r.mu.Unlock()
	r.emit(protocol.MainTurnStarted{SessionID: sessionID})
	if text == "wait" {
		return
	}
	messageID := fmt.Sprintf("replay-%d", time.Now().UnixMilli())
	words := afterSpace.FindAllString(replayParagraph, -1)
	stop := make(chan struct{})
	r.mu.Lock()
	r.stop = stop
	r.mu.Unlock()
	go func() {
		ticker := time.NewTicker(r.interval)
		defer ticker.Stop()
		for sent := 0; sent < replayWords; sent++ {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			// A stop that came with the tick wins.
			select {
			case <-stop:
				return
			default:
			}
			word := words[sent%len(words)]
			if sent > 0 && sent%60 == 0 {
				word = "\n\n" + word
			}
			r.emit(protocol.MainUpdate{Update: protocol.SessionUpdate{
				SessionUpdate: "agent_message_chunk",
				Content:       mustJSON(protocol.Object{{Key: "type", Value: "text"}, {Key: "text", Value: word}}),
				MessageID:     &messageID,
			}})
		}
		r.mu.Lock()
		if r.stop == stop {
			r.stop = nil
		}
		r.mu.Unlock()
		r.emit(protocol.MainTurnEnded{SessionID: sessionID, StopReason: protocol.StopEndTurn})
	}()
}

func mustJSON(value any) []byte {
	encoded, err := protocol.Marshal(value)
	if err != nil {
		panic(err)
	}
	return encoded
}

func (r *ReplayAgent) Cancel() {
	r.stopTimer()
	r.mu.Lock()
	sessionID := r.sessionID
	r.mu.Unlock()
	r.emit(protocol.MainTurnEnded{SessionID: sessionID, StopReason: protocol.StopCancelled})
}

func (r *ReplayAgent) Steer(string, []protocol.PromptImage)           {}
func (r *ReplayAgent) ResolvePermission(string, *string)              {}
func (r *ReplayAgent) AnswerQuestion(string, protocol.QuestionAnswer) {}
func (r *ReplayAgent) NewSession()                                    {}
func (r *ReplayAgent) Resume(string)                                  {}
func (r *ReplayAgent) Authenticate(string)                            {}
func (r *ReplayAgent) RetryAuth()                                     {}
func (r *ReplayAgent) Dispose()                                       { r.stopTimer() }
func (r *ReplayAgent) ListSessions()                                  { r.emit(protocol.MainSessions{}) }
func (r *ReplayAgent) SetConfig(string, protocol.ConfigValue) ([]protocol.SessionConfigOption, bool) {
	return nil, false
}

var _ Agent = (*ReplayAgent)(nil)
