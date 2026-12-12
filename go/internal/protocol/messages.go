// The variants of UiMessage and MainMessage, in the order src/shared/protocol.ts lists them. Each
// encodes with "type" first and then its fields in the order the TypeScript writes them.

package protocol

import (
	"encoding/json"
	"fmt"
)

// UiMessage is a message from the page to the main process.
type UiMessage interface {
	// MessageType is the message's "type".
	MessageType() string
	isUiMessage()
}

// UiReady is the UiMessage of type "ready".
type UiReady struct{}

func (UiReady) MessageType() string { return "ready" }
func (UiReady) isUiMessage()        {}
func (m UiReady) MarshalJSON() ([]byte, error) {
	type plain UiReady
	return tagged("ready", plain(m))
}

// UiPrompt is the UiMessage of type "prompt".
type UiPrompt struct {
	Text   string        `json:"text"`
	Images []PromptImage `json:"images"`
}

func (UiPrompt) MessageType() string { return "prompt" }
func (UiPrompt) isUiMessage()        {}
func (m UiPrompt) MarshalJSON() ([]byte, error) {
	type plain UiPrompt
	fields := plain(m)
	if fields.Images == nil {
		fields.Images = []PromptImage{}
	}
	return tagged("prompt", fields)
}

// UiSteer is the UiMessage of type "steer".
type UiSteer struct {
	Text   string        `json:"text"`
	Images []PromptImage `json:"images"`
}

func (UiSteer) MessageType() string { return "steer" }
func (UiSteer) isUiMessage()        {}
func (m UiSteer) MarshalJSON() ([]byte, error) {
	type plain UiSteer
	fields := plain(m)
	if fields.Images == nil {
		fields.Images = []PromptImage{}
	}
	return tagged("steer", fields)
}

// UiCancel is the UiMessage of type "cancel".
type UiCancel struct{}

func (UiCancel) MessageType() string { return "cancel" }
func (UiCancel) isUiMessage()        {}
func (m UiCancel) MarshalJSON() ([]byte, error) {
	type plain UiCancel
	return tagged("cancel", plain(m))
}

// UiPermission is the UiMessage of type "permission".
type UiPermission struct {
	RequestID string  `json:"requestId"`
	OptionID  *string `json:"optionId"`
}

func (UiPermission) MessageType() string { return "permission" }
func (UiPermission) isUiMessage()        {}
func (m UiPermission) MarshalJSON() ([]byte, error) {
	type plain UiPermission
	return tagged("permission", plain(m))
}

// UiAnswer is the UiMessage of type "answer".
type UiAnswer struct {
	RequestID string         `json:"requestId"`
	Answer    QuestionAnswer `json:"answer"`
}

func (UiAnswer) MessageType() string { return "answer" }
func (UiAnswer) isUiMessage()        {}
func (m UiAnswer) MarshalJSON() ([]byte, error) {
	type plain UiAnswer
	return tagged("answer", plain(m))
}

// UiSetConfig is the UiMessage of type "setConfig".
type UiSetConfig struct {
	ConfigID string      `json:"configId"`
	Value    ConfigValue `json:"value"`
}

func (UiSetConfig) MessageType() string { return "setConfig" }
func (UiSetConfig) isUiMessage()        {}
func (m UiSetConfig) MarshalJSON() ([]byte, error) {
	type plain UiSetConfig
	return tagged("setConfig", plain(m))
}

// UiNewSession is the UiMessage of type "newSession".
type UiNewSession struct{}

func (UiNewSession) MessageType() string { return "newSession" }
func (UiNewSession) isUiMessage()        {}
func (m UiNewSession) MarshalJSON() ([]byte, error) {
	type plain UiNewSession
	return tagged("newSession", plain(m))
}

// UiListSessions is the UiMessage of type "listSessions".
type UiListSessions struct{}

func (UiListSessions) MessageType() string { return "listSessions" }
func (UiListSessions) isUiMessage()        {}
func (m UiListSessions) MarshalJSON() ([]byte, error) {
	type plain UiListSessions
	return tagged("listSessions", plain(m))
}

// UiResume is the UiMessage of type "resume".
type UiResume struct {
	SessionID string `json:"sessionId"`
}

func (UiResume) MessageType() string { return "resume" }
func (UiResume) isUiMessage()        {}
func (m UiResume) MarshalJSON() ([]byte, error) {
	type plain UiResume
	return tagged("resume", plain(m))
}

// UiListAgents is the UiMessage of type "listAgents".
type UiListAgents struct{}

func (UiListAgents) MessageType() string { return "listAgents" }
func (UiListAgents) isUiMessage()        {}
func (m UiListAgents) MarshalJSON() ([]byte, error) {
	type plain UiListAgents
	return tagged("listAgents", plain(m))
}

// UiCheckConnectors is the UiMessage of type "checkConnectors".
type UiCheckConnectors struct{}

func (UiCheckConnectors) MessageType() string { return "checkConnectors" }
func (UiCheckConnectors) isUiMessage()        {}
func (m UiCheckConnectors) MarshalJSON() ([]byte, error) {
	type plain UiCheckConnectors
	return tagged("checkConnectors", plain(m))
}

// UiUpdateConnector is the UiMessage of type "updateConnector".
type UiUpdateConnector struct {
	AgentID string `json:"agentId"`
}

func (UiUpdateConnector) MessageType() string { return "updateConnector" }
func (UiUpdateConnector) isUiMessage()        {}
func (m UiUpdateConnector) MarshalJSON() ([]byte, error) {
	type plain UiUpdateConnector
	return tagged("updateConnector", plain(m))
}

// UiListProjects is the UiMessage of type "listProjects".
type UiListProjects struct{}

func (UiListProjects) MessageType() string { return "listProjects" }
func (UiListProjects) isUiMessage()        {}
func (m UiListProjects) MarshalJSON() ([]byte, error) {
	type plain UiListProjects
	return tagged("listProjects", plain(m))
}

// UiOpenProject is the UiMessage of type "openProject".
type UiOpenProject struct {
	ProjectID string `json:"projectId"`
}

func (UiOpenProject) MessageType() string { return "openProject" }
func (UiOpenProject) isUiMessage()        {}
func (m UiOpenProject) MarshalJSON() ([]byte, error) {
	type plain UiOpenProject
	return tagged("openProject", plain(m))
}

// UiSwitchAgent is the UiMessage of type "switchAgent".
type UiSwitchAgent struct {
	AgentID string `json:"agentId"`
}

func (UiSwitchAgent) MessageType() string { return "switchAgent" }
func (UiSwitchAgent) isUiMessage()        {}
func (m UiSwitchAgent) MarshalJSON() ([]byte, error) {
	type plain UiSwitchAgent
	return tagged("switchAgent", plain(m))
}

// UiAuthenticate is the UiMessage of type "authenticate".
type UiAuthenticate struct {
	MethodID string `json:"methodId"`
}

func (UiAuthenticate) MessageType() string { return "authenticate" }
func (UiAuthenticate) isUiMessage()        {}
func (m UiAuthenticate) MarshalJSON() ([]byte, error) {
	type plain UiAuthenticate
	return tagged("authenticate", plain(m))
}

// UiRetryAuth is the UiMessage of type "retryAuth".
type UiRetryAuth struct{}

func (UiRetryAuth) MessageType() string { return "retryAuth" }
func (UiRetryAuth) isUiMessage()        {}
func (m UiRetryAuth) MarshalJSON() ([]byte, error) {
	type plain UiRetryAuth
	return tagged("retryAuth", plain(m))
}

// UiSetDrawing is the UiMessage of type "setDrawing".
type UiSetDrawing struct {
	Drawing Drawing `json:"drawing"`
}

func (UiSetDrawing) MessageType() string { return "setDrawing" }
func (UiSetDrawing) isUiMessage()        {}
func (m UiSetDrawing) MarshalJSON() ([]byte, error) {
	type plain UiSetDrawing
	return tagged("setDrawing", plain(m))
}

// UiCopy is the UiMessage of type "copy".
type UiCopy struct {
	Text string `json:"text"`
}

func (UiCopy) MessageType() string { return "copy" }
func (UiCopy) isUiMessage()        {}
func (m UiCopy) MarshalJSON() ([]byte, error) {
	type plain UiCopy
	return tagged("copy", plain(m))
}

// UiOpenLink is the UiMessage of type "openLink".
type UiOpenLink struct {
	URL string `json:"url"`
}

func (UiOpenLink) MessageType() string { return "openLink" }
func (UiOpenLink) isUiMessage()        {}
func (m UiOpenLink) MarshalJSON() ([]byte, error) {
	type plain UiOpenLink
	return tagged("openLink", plain(m))
}

// UiFocusSubagent is the UiMessage of type "focusSubagent".
type UiFocusSubagent struct {
	ID string `json:"id"`
}

func (UiFocusSubagent) MessageType() string { return "focusSubagent" }
func (UiFocusSubagent) isUiMessage()        {}
func (m UiFocusSubagent) MarshalJSON() ([]byte, error) {
	type plain UiFocusSubagent
	return tagged("focusSubagent", plain(m))
}

// UiLooked is the UiMessage of type "looked".
type UiLooked struct{}

func (UiLooked) MessageType() string { return "looked" }
func (UiLooked) isUiMessage()        {}
func (m UiLooked) MarshalJSON() ([]byte, error) {
	type plain UiLooked
	return tagged("looked", plain(m))
}

// UiRestart is the UiMessage of type "restart".
type UiRestart struct{}

func (UiRestart) MessageType() string { return "restart" }
func (UiRestart) isUiMessage()        {}
func (m UiRestart) MarshalJSON() ([]byte, error) {
	type plain UiRestart
	return tagged("restart", plain(m))
}

// UiQuit is the UiMessage of type "quit".
type UiQuit struct{}

func (UiQuit) MessageType() string { return "quit" }
func (UiQuit) isUiMessage()        {}
func (m UiQuit) MarshalJSON() ([]byte, error) {
	type plain UiQuit
	return tagged("quit", plain(m))
}

// DecodeUiMessage reads one UiMessage from its JSON.
func DecodeUiMessage(data []byte) (UiMessage, error) {
	kind, err := typeOf(data)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "ready":
		return UiReady{}, nil
	case "prompt":
		type plain UiPrompt
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiPrompt(m), nil
	case "steer":
		type plain UiSteer
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiSteer(m), nil
	case "cancel":
		return UiCancel{}, nil
	case "permission":
		type plain UiPermission
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiPermission(m), nil
	case "answer":
		type plain UiAnswer
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiAnswer(m), nil
	case "setConfig":
		type plain UiSetConfig
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiSetConfig(m), nil
	case "newSession":
		return UiNewSession{}, nil
	case "listSessions":
		return UiListSessions{}, nil
	case "resume":
		type plain UiResume
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiResume(m), nil
	case "listAgents":
		return UiListAgents{}, nil
	case "checkConnectors":
		return UiCheckConnectors{}, nil
	case "updateConnector":
		type plain UiUpdateConnector
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiUpdateConnector(m), nil
	case "listProjects":
		return UiListProjects{}, nil
	case "openProject":
		type plain UiOpenProject
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiOpenProject(m), nil
	case "switchAgent":
		type plain UiSwitchAgent
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiSwitchAgent(m), nil
	case "authenticate":
		type plain UiAuthenticate
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiAuthenticate(m), nil
	case "retryAuth":
		return UiRetryAuth{}, nil
	case "setDrawing":
		type plain UiSetDrawing
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiSetDrawing(m), nil
	case "copy":
		type plain UiCopy
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiCopy(m), nil
	case "openLink":
		type plain UiOpenLink
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiOpenLink(m), nil
	case "focusSubagent":
		type plain UiFocusSubagent
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return UiFocusSubagent(m), nil
	case "looked":
		return UiLooked{}, nil
	case "restart":
		return UiRestart{}, nil
	case "quit":
		return UiQuit{}, nil
	}
	return nil, fmt.Errorf("protocol: unknown UiMessage type %q", kind)
}

// EncodeUiMessage writes one UiMessage as the JSON the TypeScript side writes for it.
func EncodeUiMessage(message UiMessage) ([]byte, error) { return Marshal(message) }

// MainMessage is a message from the main process to the page.
type MainMessage interface {
	// MessageType is the message's "type".
	MessageType() string
	isMainMessage()
}

// MainConnecting is the MainMessage of type "connecting".
type MainConnecting struct {
	Agent  AgentIdentity `json:"agent"`
	Detail *string       `json:"detail"`
}

func (MainConnecting) MessageType() string { return "connecting" }
func (MainConnecting) isMainMessage()      {}
func (m MainConnecting) MarshalJSON() ([]byte, error) {
	type plain MainConnecting
	return tagged("connecting", plain(m))
}

// MainAuth is the MainMessage of type "auth".
type MainAuth struct {
	Auth AuthRequest `json:"auth"`
}

func (MainAuth) MessageType() string { return "auth" }
func (MainAuth) isMainMessage()      {}
func (m MainAuth) MarshalJSON() ([]byte, error) {
	type plain MainAuth
	return tagged("auth", plain(m))
}

// MainAgents is the MainMessage of type "agents".
type MainAgents struct {
	Agents []AgentChoice `json:"agents"`
}

func (MainAgents) MessageType() string { return "agents" }
func (MainAgents) isMainMessage()      {}
func (m MainAgents) MarshalJSON() ([]byte, error) {
	type plain MainAgents
	fields := plain(m)
	if fields.Agents == nil {
		fields.Agents = []AgentChoice{}
	}
	return tagged("agents", fields)
}

// MainConnectors is the MainMessage of type "connectors".
type MainConnectors struct {
	State ConnectorState `json:"state"`
}

func (MainConnectors) MessageType() string { return "connectors" }
func (MainConnectors) isMainMessage()      {}
func (m MainConnectors) MarshalJSON() ([]byte, error) {
	type plain MainConnectors
	return tagged("connectors", plain(m))
}

// MainProjects is the MainMessage of type "projects": the Claude Code Projects for the chat's
// /project menu, or the problem that kept them from being listed. IconFont is the address of
// the font the Claude desktop app draws their icons with, when it is installed.
type MainProjects struct {
	Projects []ProjectChoice `json:"projects"`
	Problem  *string         `json:"problem"`
	IconFont *string         `json:"iconFont"`
}

func (MainProjects) MessageType() string { return "projects" }
func (MainProjects) isMainMessage()      {}
func (m MainProjects) MarshalJSON() ([]byte, error) {
	type plain MainProjects
	return tagged("projects", plain(m))
}

// MainSession is the MainMessage of type "session".
type MainSession struct {
	Session SessionInfo `json:"session"`
}

func (MainSession) MessageType() string { return "session" }
func (MainSession) isMainMessage()      {}
func (m MainSession) MarshalJSON() ([]byte, error) {
	type plain MainSession
	return tagged("session", plain(m))
}

// MainAccount is the MainMessage of type "account".
type MainAccount struct {
	Account AccountInfo `json:"account"`
}

func (MainAccount) MessageType() string { return "account" }
func (MainAccount) isMainMessage()      {}
func (m MainAccount) MarshalJSON() ([]byte, error) {
	type plain MainAccount
	return tagged("account", plain(m))
}

// MainHistoryLoaded is the MainMessage of type "historyLoaded".
type MainHistoryLoaded struct{}

func (MainHistoryLoaded) MessageType() string { return "historyLoaded" }
func (MainHistoryLoaded) isMainMessage()      {}
func (m MainHistoryLoaded) MarshalJSON() ([]byte, error) {
	type plain MainHistoryLoaded
	return tagged("historyLoaded", plain(m))
}

// MainUpdateReady is the MainMessage of type "updateReady".
type MainUpdateReady struct {
	Version string `json:"version"`
}

func (MainUpdateReady) MessageType() string { return "updateReady" }
func (MainUpdateReady) isMainMessage()      {}
func (m MainUpdateReady) MarshalJSON() ([]byte, error) {
	type plain MainUpdateReady
	return tagged("updateReady", plain(m))
}

// MainDraft is the MainMessage of type "draft".
type MainDraft struct {
	Text string `json:"text"`
}

func (MainDraft) MessageType() string { return "draft" }
func (MainDraft) isMainMessage()      {}
func (m MainDraft) MarshalJSON() ([]byte, error) {
	type plain MainDraft
	return tagged("draft", plain(m))
}

// MainToast is the MainMessage of type "toast".
type MainToast struct {
	Text string `json:"text"`
}

func (MainToast) MessageType() string { return "toast" }
func (MainToast) isMainMessage()      {}
func (m MainToast) MarshalJSON() ([]byte, error) {
	type plain MainToast
	return tagged("toast", plain(m))
}

// MainCelebrate is the MainMessage of type "celebrate".
type MainCelebrate struct {
	PR *int `json:"pr"`
}

func (MainCelebrate) MessageType() string { return "celebrate" }
func (MainCelebrate) isMainMessage()      {}
func (m MainCelebrate) MarshalJSON() ([]byte, error) {
	type plain MainCelebrate
	return tagged("celebrate", plain(m))
}

// MainSubagents is the MainMessage of type "subagents".
type MainSubagents struct {
	Subagents []SubagentInfo `json:"subagents"`
}

func (MainSubagents) MessageType() string { return "subagents" }
func (MainSubagents) isMainMessage()      {}
func (m MainSubagents) MarshalJSON() ([]byte, error) {
	type plain MainSubagents
	fields := plain(m)
	if fields.Subagents == nil {
		fields.Subagents = []SubagentInfo{}
	}
	return tagged("subagents", fields)
}

// MainBackground is the MainMessage of type "background".
type MainBackground struct {
	Commands []BackgroundCommand `json:"commands"`
}

func (MainBackground) MessageType() string { return "background" }
func (MainBackground) isMainMessage()      {}
func (m MainBackground) MarshalJSON() ([]byte, error) {
	type plain MainBackground
	fields := plain(m)
	if fields.Commands == nil {
		fields.Commands = []BackgroundCommand{}
	}
	return tagged("background", fields)
}

// MainWorkflowRun is the MainMessage of type "workflowRun".
type MainWorkflowRun struct {
	ToolCallID string         `json:"toolCallId"`
	Report     WorkflowReport `json:"report"`
}

func (MainWorkflowRun) MessageType() string { return "workflowRun" }
func (MainWorkflowRun) isMainMessage()      {}
func (m MainWorkflowRun) MarshalJSON() ([]byte, error) {
	type plain MainWorkflowRun
	return tagged("workflowRun", plain(m))
}

// MainBackgroundTask is the MainMessage of type "backgroundTask".
type MainBackgroundTask struct {
	ToolCallID string  `json:"toolCallId"`
	TaskID     string  `json:"taskId"`
	Command    *string `json:"command"`
}

func (MainBackgroundTask) MessageType() string { return "backgroundTask" }
func (MainBackgroundTask) isMainMessage()      {}
func (m MainBackgroundTask) MarshalJSON() ([]byte, error) {
	type plain MainBackgroundTask
	return tagged("backgroundTask", plain(m))
}

// MainBackgroundTaskEnded is the MainMessage of type "backgroundTaskEnded".
type MainBackgroundTaskEnded struct {
	TaskID   string  `json:"taskId"`
	ExitCode *int    `json:"exitCode"`
	Output   *string `json:"output"`
}

func (MainBackgroundTaskEnded) MessageType() string { return "backgroundTaskEnded" }
func (MainBackgroundTaskEnded) isMainMessage()      {}
func (m MainBackgroundTaskEnded) MarshalJSON() ([]byte, error) {
	type plain MainBackgroundTaskEnded
	return tagged("backgroundTaskEnded", plain(m))
}

// MainSelfTurnEnded is the MainMessage of type "selfTurnEnded".
type MainSelfTurnEnded struct{}

func (MainSelfTurnEnded) MessageType() string { return "selfTurnEnded" }
func (MainSelfTurnEnded) isMainMessage()      {}
func (m MainSelfTurnEnded) MarshalJSON() ([]byte, error) {
	type plain MainSelfTurnEnded
	return tagged("selfTurnEnded", plain(m))
}

// MainSessions is the MainMessage of type "sessions".
type MainSessions struct {
	Sessions []PastSession `json:"sessions"`
}

func (MainSessions) MessageType() string { return "sessions" }
func (MainSessions) isMainMessage()      {}
func (m MainSessions) MarshalJSON() ([]byte, error) {
	type plain MainSessions
	fields := plain(m)
	if fields.Sessions == nil {
		fields.Sessions = []PastSession{}
	}
	return tagged("sessions", fields)
}

// MainConfigOptions is the MainMessage of type "configOptions".
type MainConfigOptions struct {
	ConfigOptions []SessionConfigOption `json:"configOptions"`
}

func (MainConfigOptions) MessageType() string { return "configOptions" }
func (MainConfigOptions) isMainMessage()      {}
func (m MainConfigOptions) MarshalJSON() ([]byte, error) {
	type plain MainConfigOptions
	fields := plain(m)
	if fields.ConfigOptions == nil {
		fields.ConfigOptions = []SessionConfigOption{}
	}
	return tagged("configOptions", fields)
}

// MainUserMessage is the MainMessage of type "userMessage".
type MainUserMessage struct {
	Text   string        `json:"text"`
	Images []PromptImage `json:"images"`
}

func (MainUserMessage) MessageType() string { return "userMessage" }
func (MainUserMessage) isMainMessage()      {}
func (m MainUserMessage) MarshalJSON() ([]byte, error) {
	type plain MainUserMessage
	fields := plain(m)
	if fields.Images == nil {
		fields.Images = []PromptImage{}
	}
	return tagged("userMessage", fields)
}

// MainUpdate is the MainMessage of type "update".
type MainUpdate struct {
	Update SessionUpdate `json:"update"`
}

func (MainUpdate) MessageType() string { return "update" }
func (MainUpdate) isMainMessage()      {}
func (m MainUpdate) MarshalJSON() ([]byte, error) {
	type plain MainUpdate
	return tagged("update", plain(m))
}

// MainPermissionRequest is the MainMessage of type "permissionRequest".
type MainPermissionRequest struct {
	RequestID string             `json:"requestId"`
	ToolCall  ToolCallUpdate     `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

func (MainPermissionRequest) MessageType() string { return "permissionRequest" }
func (MainPermissionRequest) isMainMessage()      {}
func (m MainPermissionRequest) MarshalJSON() ([]byte, error) {
	type plain MainPermissionRequest
	fields := plain(m)
	if fields.Options == nil {
		fields.Options = []PermissionOption{}
	}
	return tagged("permissionRequest", fields)
}

// MainPermissionClosed is the MainMessage of type "permissionClosed".
type MainPermissionClosed struct {
	RequestID string `json:"requestId"`
}

func (MainPermissionClosed) MessageType() string { return "permissionClosed" }
func (MainPermissionClosed) isMainMessage()      {}
func (m MainPermissionClosed) MarshalJSON() ([]byte, error) {
	type plain MainPermissionClosed
	return tagged("permissionClosed", plain(m))
}

// MainQuestion is the MainMessage of type "question".
type MainQuestion struct {
	Question Question `json:"question"`
}

func (MainQuestion) MessageType() string { return "question" }
func (MainQuestion) isMainMessage()      {}
func (m MainQuestion) MarshalJSON() ([]byte, error) {
	type plain MainQuestion
	return tagged("question", plain(m))
}

// MainQuestionClosed is the MainMessage of type "questionClosed".
type MainQuestionClosed struct {
	RequestID string `json:"requestId"`
}

func (MainQuestionClosed) MessageType() string { return "questionClosed" }
func (MainQuestionClosed) isMainMessage()      {}
func (m MainQuestionClosed) MarshalJSON() ([]byte, error) {
	type plain MainQuestionClosed
	return tagged("questionClosed", plain(m))
}

// MainTurnStarted is the MainMessage of type "turnStarted".
type MainTurnStarted struct {
	SessionID string `json:"sessionId"`
}

func (MainTurnStarted) MessageType() string { return "turnStarted" }
func (MainTurnStarted) isMainMessage()      {}
func (m MainTurnStarted) MarshalJSON() ([]byte, error) {
	type plain MainTurnStarted
	return tagged("turnStarted", plain(m))
}

// MainTurnEnded is the MainMessage of type "turnEnded".
type MainTurnEnded struct {
	SessionID  string     `json:"sessionId"`
	StopReason StopReason `json:"stopReason"`
}

func (MainTurnEnded) MessageType() string { return "turnEnded" }
func (MainTurnEnded) isMainMessage()      {}
func (m MainTurnEnded) MarshalJSON() ([]byte, error) {
	type plain MainTurnEnded
	return tagged("turnEnded", plain(m))
}

// MainError is the MainMessage of type "error".
type MainError struct {
	Fatal   bool   `json:"fatal"`
	Message string `json:"message"`
}

func (MainError) MessageType() string { return "error" }
func (MainError) isMainMessage()      {}
func (m MainError) MarshalJSON() ([]byte, error) {
	type plain MainError
	return tagged("error", plain(m))
}

// DecodeMainMessage reads one MainMessage from its JSON.
func DecodeMainMessage(data []byte) (MainMessage, error) {
	kind, err := typeOf(data)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "connecting":
		type plain MainConnecting
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainConnecting(m), nil
	case "auth":
		type plain MainAuth
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainAuth(m), nil
	case "agents":
		type plain MainAgents
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainAgents(m), nil
	case "connectors":
		type plain MainConnectors
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainConnectors(m), nil
	case "projects":
		type plain MainProjects
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainProjects(m), nil
	case "session":
		type plain MainSession
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainSession(m), nil
	case "account":
		type plain MainAccount
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainAccount(m), nil
	case "historyLoaded":
		return MainHistoryLoaded{}, nil
	case "updateReady":
		type plain MainUpdateReady
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainUpdateReady(m), nil
	case "draft":
		type plain MainDraft
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainDraft(m), nil
	case "toast":
		type plain MainToast
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainToast(m), nil
	case "celebrate":
		type plain MainCelebrate
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainCelebrate(m), nil
	case "subagents":
		type plain MainSubagents
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainSubagents(m), nil
	case "background":
		type plain MainBackground
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainBackground(m), nil
	case "workflowRun":
		type plain MainWorkflowRun
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainWorkflowRun(m), nil
	case "backgroundTask":
		type plain MainBackgroundTask
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainBackgroundTask(m), nil
	case "backgroundTaskEnded":
		type plain MainBackgroundTaskEnded
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainBackgroundTaskEnded(m), nil
	case "selfTurnEnded":
		return MainSelfTurnEnded{}, nil
	case "sessions":
		type plain MainSessions
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainSessions(m), nil
	case "configOptions":
		type plain MainConfigOptions
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainConfigOptions(m), nil
	case "userMessage":
		type plain MainUserMessage
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainUserMessage(m), nil
	case "update":
		type plain MainUpdate
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainUpdate(m), nil
	case "permissionRequest":
		type plain MainPermissionRequest
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainPermissionRequest(m), nil
	case "permissionClosed":
		type plain MainPermissionClosed
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainPermissionClosed(m), nil
	case "question":
		type plain MainQuestion
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainQuestion(m), nil
	case "questionClosed":
		type plain MainQuestionClosed
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainQuestionClosed(m), nil
	case "turnStarted":
		type plain MainTurnStarted
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainTurnStarted(m), nil
	case "turnEnded":
		type plain MainTurnEnded
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainTurnEnded(m), nil
	case "error":
		type plain MainError
		var m plain
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return MainError(m), nil
	}
	return nil, fmt.Errorf("protocol: unknown MainMessage type %q", kind)
}

// EncodeMainMessage writes one MainMessage as the JSON the TypeScript side writes for it.
func EncodeMainMessage(message MainMessage) ([]byte, error) { return Marshal(message) }
