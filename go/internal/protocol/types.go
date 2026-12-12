package protocol

import (
	"encoding/json"
	"fmt"
)

// Drawing is how the page reaches the terminal: "tiles" or "patches".
type Drawing string

const (
	DrawingTiles   Drawing = "tiles"
	DrawingPatches Drawing = "patches"
)

// StopReason is why a turn ended: one of ACP's stop reasons, or "error".
type StopReason string

const (
	StopEndTurn   StopReason = "end_turn"
	StopCancelled StopReason = "cancelled"
	StopError     StopReason = "error"
)

type PromptImage struct {
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

type PastSession struct {
	SessionID string  `json:"sessionId"`
	Title     *string `json:"title"`
	UpdatedAt *string `json:"updatedAt"`
}

type AccountInfo struct {
	Label string  `json:"label"`
	Email *string `json:"email"`
}

type AgentFeatures struct {
	Resume          bool `json:"resume"`
	Steer           bool `json:"steer"`
	SystemPrompt    bool `json:"systemPrompt"`
	EmbeddedContext bool `json:"embeddedContext"`
}

type AgentIdentity struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AgentChoice struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Version     string  `json:"version"`
	Description *string `json:"description"`
}

// QuestionForm is an elicitation's requestedSchema: a JSON object, kept as the bytes it came in
// as so that its properties stay in the order the page shows them in.
type QuestionForm json.RawMessage

func (f QuestionForm) MarshalJSON() ([]byte, error) {
	if len(f) == 0 {
		return []byte("null"), nil
	}
	return f, nil
}

func (f *QuestionForm) UnmarshalJSON(data []byte) error {
	*f = QuestionForm(clone(data))
	return nil
}

// Properties lists the form's fields in the order they are asked.
func (f QuestionForm) Properties() []RawMember {
	members, _ := ObjectMembers(Field(f, "properties"))
	return members
}

// PropertyKeys lists the names of the form's fields in the order they are asked.
func (f QuestionForm) PropertyKeys() []string {
	keys := []string{}
	for _, member := range f.Properties() {
		keys = append(keys, member.Key)
	}
	return keys
}

const (
	AskForm = "form"
	AskLink = "link"
)

// Ask is a question for the user: a form to fill in, or a link to open.
type Ask struct {
	Kind       string
	ToolCallID *string
	Message    string
	// Form is set when Kind is AskForm.
	Form QuestionForm
	// URL and ElicitationID are set when Kind is AskLink.
	URL           string
	ElicitationID string
}

// Question is an Ask with the id its answer is sent back under.
type Question struct {
	RequestID string
	Ask
}

type questionForm struct {
	RequestID  string       `json:"requestId"`
	Kind       string       `json:"kind"`
	ToolCallID *string      `json:"toolCallId"`
	Message    string       `json:"message"`
	Form       QuestionForm `json:"form"`
}

type questionLink struct {
	RequestID     string  `json:"requestId"`
	Kind          string  `json:"kind"`
	ToolCallID    *string `json:"toolCallId"`
	Message       string  `json:"message"`
	URL           string  `json:"url"`
	ElicitationID string  `json:"elicitationId"`
}

func (q Question) MarshalJSON() ([]byte, error) {
	if q.Kind == AskLink {
		return Marshal(questionLink{q.RequestID, q.Kind, q.ToolCallID, q.Message, q.URL, q.ElicitationID})
	}
	return Marshal(questionForm{q.RequestID, q.Kind, q.ToolCallID, q.Message, q.Form})
}

func (q *Question) UnmarshalJSON(data []byte) error {
	var fields struct {
		RequestID     string       `json:"requestId"`
		Kind          string       `json:"kind"`
		ToolCallID    *string      `json:"toolCallId"`
		Message       string       `json:"message"`
		Form          QuestionForm `json:"form"`
		URL           string       `json:"url"`
		ElicitationID string       `json:"elicitationId"`
	}
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields.Kind != AskForm && fields.Kind != AskLink {
		return fmt.Errorf("protocol: question of unknown kind %q", fields.Kind)
	}
	*q = Question{
		RequestID: fields.RequestID,
		Ask: Ask{
			Kind:          fields.Kind,
			ToolCallID:    fields.ToolCallID,
			Message:       fields.Message,
			Form:          fields.Form,
			URL:           fields.URL,
			ElicitationID: fields.ElicitationID,
		},
	}
	return nil
}

const (
	AnswerAccept  = "accept"
	AnswerDecline = "decline"
	AnswerCancel  = "cancel"
)

// QuestionAnswer is the user's reply to a question. Content, a JSON object keyed by the form's
// fields, is only there for an accepted form.
type QuestionAnswer struct {
	Action  string          `json:"action"`
	Content json.RawMessage `json:"content,omitempty"`
}

func (a QuestionAnswer) MarshalJSON() ([]byte, error) {
	if len(a.Content) == 0 {
		return Marshal(Object{{"action", a.Action}})
	}
	return Marshal(Object{{"action", a.Action}, {"content", a.Content}})
}

// Values reads one field of an accepted answer as a list of strings: a string is a list of one,
// and anything else is empty.
func (a QuestionAnswer) Values(key string) []string {
	value := Field(a.Content, key)
	if text, ok := AsString(value); ok {
		return []string{text}
	}
	items, ok := AsArray(value)
	if !ok {
		return []string{}
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := AsString(item)
		if !ok {
			return []string{}
		}
		values = append(values, text)
	}
	return values
}

const (
	AuthAgent    = "agent"
	AuthTerminal = "terminal"
)

type AuthChoice struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Kind        string  `json:"kind"`
}

type AuthRequest struct {
	Methods []AuthChoice `json:"methods"`
	Status  *string      `json:"status"`
	Command *string      `json:"command"`
}

func (a AuthRequest) MarshalJSON() ([]byte, error) {
	type plain AuthRequest
	fields := plain(a)
	if fields.Methods == nil {
		fields.Methods = []AuthChoice{}
	}
	return Marshal(fields)
}

type SessionInfo struct {
	SessionID      string                `json:"sessionId"`
	Cwd            string                `json:"cwd"`
	Agent          AgentIdentity         `json:"agent"`
	AgentVersion   string                `json:"agentVersion"`
	Features       AgentFeatures         `json:"features"`
	ConfigOptions  []SessionConfigOption `json:"configOptions"`
	LoadingHistory bool                  `json:"loadingHistory"`
}

func (s SessionInfo) MarshalJSON() ([]byte, error) {
	type plain SessionInfo
	fields := plain(s)
	if fields.ConfigOptions == nil {
		fields.ConfigOptions = []SessionConfigOption{}
	}
	return Marshal(fields)
}

type SubagentStatus string

const (
	SubagentStarting  SubagentStatus = "starting"
	SubagentWorking   SubagentStatus = "working"
	SubagentBlocked   SubagentStatus = "blocked"
	SubagentAsking    SubagentStatus = "asking"
	SubagentDone      SubagentStatus = "done"
	SubagentFailed    SubagentStatus = "failed"
	SubagentCancelled SubagentStatus = "cancelled"
	SubagentClosed    SubagentStatus = "closed"
)

type SubagentInfo struct {
	ID        string         `json:"id"`
	AgentID   string         `json:"agentId"`
	AgentName string         `json:"agentName"`
	Title     string         `json:"title"`
	Status    SubagentStatus `json:"status"`
	Activity  *string        `json:"activity"`
	StartedAt int64          `json:"startedAt"`
	EndedAt   *int64         `json:"endedAt"`
	Branch    *string        `json:"branch"`
	// Host is the machine a subagent runs on, by its label in Rex. Nil is this one.
	Host *string `json:"host"`
}

// Connector is an agent's connector as the chat's settings show it: the version that runs, the
// Codex CLI beside it when the app manages that, and what an update would change.
type Connector struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Version string  `json:"version"`
	CLI     *string `json:"cli"`
	// Changes are what is different in the newest version known, such as "2.14.0 → 2.16.0".
	Changes []string `json:"changes"`
	// Status is "current", "available", "installing", "reconnect" or "failed".
	Status string `json:"status"`
	// Problem is why the last update failed. It is left out when there is none.
	Problem *string `json:"problem,omitempty"`
}

// MarshalJSON writes Changes as a list when it is empty.
func (c Connector) MarshalJSON() ([]byte, error) {
	type plain Connector
	fields := plain(c)
	if fields.Changes == nil {
		fields.Changes = []string{}
	}
	return Marshal(fields)
}

// ConnectorState is every connector the chat knows of, whether it is looking for updates, and
// what kept it from looking.
type ConnectorState struct {
	Connectors []Connector `json:"connectors"`
	Checking   bool        `json:"checking"`
	Problem    *string     `json:"problem"`
}

// MarshalJSON writes Connectors as a list when it is empty.
func (s ConnectorState) MarshalJSON() ([]byte, error) {
	type plain ConnectorState
	fields := plain(s)
	if fields.Connectors == nil {
		fields.Connectors = []Connector{}
	}
	return Marshal(fields)
}

// ProjectChoice is a Claude Code Project as the chat's /project menu lists it.
type ProjectChoice struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Icon           *string `json:"icon"`
	Color          *string `json:"color"`
	HasUnread      bool    `json:"hasUnread"`
	WaitingCount   float64 `json:"waitingCount"`
	LastActivityAt *string `json:"lastActivityAt"`
}

// WorkflowState is where one agent of a Claude workflow stands.
type WorkflowState string

const (
	WorkflowWorking     WorkflowState = "working"
	WorkflowDone        WorkflowState = "done"
	WorkflowFailed      WorkflowState = "failed"
	WorkflowStoppedWork WorkflowState = "stopped"
)

// WorkflowStatus is where a whole workflow run stands.
type WorkflowStatus string

const (
	WorkflowRunning   WorkflowStatus = "running"
	WorkflowCompleted WorkflowStatus = "completed"
	WorkflowRunFailed WorkflowStatus = "failed"
	WorkflowStopped   WorkflowStatus = "stopped"
)

// WorkflowAgentReport is one agent of a workflow run. Times are in milliseconds since 1970.
type WorkflowAgentReport struct {
	Label     string        `json:"label"`
	Phase     *string       `json:"phase"`
	State     WorkflowState `json:"state"`
	StartedAt *float64      `json:"startedAt"`
	EndedAt   *float64      `json:"endedAt"`
	Tokens    *float64      `json:"tokens"`
	ToolCalls *float64      `json:"toolCalls"`
	Activity  *string       `json:"activity"`
	Attempt   float64       `json:"attempt"`
}

// WorkflowReport is a run of Claude's Workflow tool, as its files on disk tell it.
type WorkflowReport struct {
	Status      WorkflowStatus        `json:"status"`
	Name        *string               `json:"name"`
	Description *string               `json:"description"`
	Phases      []string              `json:"phases"`
	StartedAt   *float64              `json:"startedAt"`
	EndedAt     *float64              `json:"endedAt"`
	Agents      []WorkflowAgentReport `json:"agents"`
}

// MarshalJSON writes the lists as lists when they are empty.
func (r WorkflowReport) MarshalJSON() ([]byte, error) {
	type plain WorkflowReport
	fields := plain(r)
	if fields.Phases == nil {
		fields.Phases = []string{}
	}
	if fields.Agents == nil {
		fields.Agents = []WorkflowAgentReport{}
	}
	return Marshal(fields)
}

type BackgroundCommand struct {
	ID          string  `json:"id"`
	Command     *string `json:"command"`
	Description *string `json:"description"`
	StartedAt   int64   `json:"startedAt"`
	EndedAt     *int64  `json:"endedAt"`
	ExitCode    *int    `json:"exitCode"`
	Awaited     bool    `json:"awaited"`
}

// ConfigValue is a config option's value: a choice's id, or on or off.
type ConfigValue struct {
	Text   string
	On     bool
	IsBool bool
}

// TextValue is the value of a select option.
func TextValue(text string) ConfigValue { return ConfigValue{Text: text} }

// BoolValue is the value of a boolean option.
func BoolValue(on bool) ConfigValue { return ConfigValue{On: on, IsBool: true} }

func (v ConfigValue) MarshalJSON() ([]byte, error) {
	if v.IsBool {
		return Marshal(v.On)
	}
	return Marshal(v.Text)
}

func (v *ConfigValue) UnmarshalJSON(data []byte) error {
	if text, ok := AsString(data); ok {
		*v = TextValue(text)
		return nil
	}
	var on bool
	if err := json.Unmarshal(data, &on); err != nil {
		return fmt.Errorf("protocol: a config value is a string or a boolean")
	}
	*v = BoolValue(on)
	return nil
}

// Ptr returns a pointer to a value, for the fields that are null when they have none.
func Ptr[T any](value T) *T { return &value }
