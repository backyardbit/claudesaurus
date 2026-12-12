package acp

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The methods the app uses. It advertises no file system or terminal support, so it handles none
// of the client's fs/* and terminal/* methods.
const (
	MethodInitialize        = "initialize"
	MethodAuthenticate      = "authenticate"
	MethodSessionNew        = "session/new"
	MethodSessionLoad       = "session/load"
	MethodSessionList       = "session/list"
	MethodSessionPrompt     = "session/prompt"
	MethodSessionCancel     = "session/cancel"
	MethodSetConfigOption   = "session/set_config_option"
	MethodSessionSteering   = "_session/steering"
	MethodSessionUpdate     = "session/update"
	MethodRequestPermission = "session/request_permission"
	MethodElicitationCreate = "elicitation/create"
	MethodElicitationDone   = "elicitation/complete"
	MethodAuthStatusUpdate  = "auth/status_update"
)

// Do sends a request, holds the next message back as Call does, and reads the response as T.
func Do[T any](ctx context.Context, c *Conn, method string, params any) (T, func(), error) {
	var decoded T
	result, release, err := c.Call(ctx, method, params)
	if err != nil {
		return decoded, release, err
	}
	if err := json.Unmarshal(result, &decoded); err != nil {
		return decoded, release, fmt.Errorf("%s: unreadable response: %w", method, err)
	}
	return decoded, release, nil
}

func do[T any](ctx context.Context, c *Conn, method string, params any) (T, error) {
	decoded, release, err := Do[T](ctx, c, method, params)
	release()
	return decoded, err
}

// Implementation names a client or an agent.
type Implementation struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version"`
}

type InitializeRequest struct {
	ProtocolVersion    int            `json:"protocolVersion"`
	ClientInfo         Implementation `json:"clientInfo"`
	ClientCapabilities any            `json:"clientCapabilities"`
}

// AuthMethod is a way to sign in that an agent offers.
type AuthMethod struct {
	ID          string
	Name        string
	Description *string
	// Type is "terminal" for a sign-in the client runs in a terminal, and "" or "agent" for one
	// the agent runs itself through authenticate.
	Type string
	// Args and Env are a terminal sign-in's extra arguments and variables, Env in the order the
	// agent wrote them.
	Args []string
	Env  []EnvVariable
}

// InitializeResponse is what the app reads of an agent's answer to initialize. Like the
// TypeScript SDK it is forgiving: a capability of the wrong type reads as not there.
type InitializeResponse struct {
	// AgentVersion is agentInfo.version, or "".
	AgentVersion string
	// LoadSession, ListSessions, SystemPrompt and EmbeddedContext are the capabilities
	// loadSession, sessionCapabilities.list, sessionCapabilities.systemPrompt and
	// promptCapabilities.embeddedContext.
	LoadSession     bool
	ListSessions    bool
	SystemPrompt    bool
	EmbeddedContext bool
	AuthMethods     []AuthMethod
	// Meta is the response's _meta.
	Meta json.RawMessage
}

// truthy is JavaScript's Boolean(value) for a JSON value.
func truthy(data json.RawMessage) bool {
	if protocol.IsNull(data) {
		return false
	}
	if value, ok := protocol.AsBool(data); ok {
		return value
	}
	if text, ok := protocol.AsString(data); ok {
		return text != ""
	}
	if number, ok := protocol.AsNumber(data); ok {
		return number != 0
	}
	return true
}

func (r *InitializeResponse) UnmarshalJSON(data []byte) error {
	if !protocol.IsObject(data) {
		return fmt.Errorf("not an object")
	}
	capabilities := protocol.Field(data, "agentCapabilities")
	sessions := protocol.Field(capabilities, "sessionCapabilities")
	next := InitializeResponse{
		LoadSession:     truthy(protocol.Field(capabilities, "loadSession")),
		ListSessions:    truthy(protocol.Field(sessions, "list")),
		SystemPrompt:    truthy(protocol.Field(sessions, "systemPrompt")),
		EmbeddedContext: truthy(protocol.Field(protocol.Field(capabilities, "promptCapabilities"), "embeddedContext")),
		AuthMethods:     []AuthMethod{},
		Meta:            protocol.Field(data, "_meta"),
	}
	next.AgentVersion, _ = protocol.AsString(protocol.Field(protocol.Field(data, "agentInfo"), "version"))
	methods, _ := protocol.AsArray(protocol.Field(data, "authMethods"))
	for _, raw := range methods {
		id, okID := protocol.AsString(protocol.Field(raw, "id"))
		name, okName := protocol.AsString(protocol.Field(raw, "name"))
		if !okID || !okName {
			continue
		}
		method := AuthMethod{ID: id, Name: name, Description: protocol.OptionalString(protocol.Field(raw, "description"))}
		method.Type, _ = protocol.AsString(protocol.Field(raw, "type"))
		args, _ := protocol.AsArray(protocol.Field(raw, "args"))
		for _, arg := range args {
			if text, ok := protocol.AsString(arg); ok {
				method.Args = append(method.Args, text)
			}
		}
		env, _ := protocol.ObjectMembers(protocol.Field(raw, "env"))
		for _, member := range env {
			if value, ok := protocol.AsString(member.Value); ok {
				method.Env = append(method.Env, EnvVariable{Name: member.Key, Value: value})
			}
		}
		next.AuthMethods = append(next.AuthMethods, method)
	}
	*r = next
	return nil
}

// EnvVariable is one variable of an environment.
type EnvVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// McpServer is an MCP server the agent starts over stdio for a session.
type McpServer struct {
	Name    string        `json:"name"`
	Command string        `json:"command"`
	Args    []string      `json:"args"`
	Env     []EnvVariable `json:"env"`
}

func (s McpServer) MarshalJSON() ([]byte, error) {
	type plain McpServer
	fields := plain(s)
	if fields.Args == nil {
		fields.Args = []string{}
	}
	if fields.Env == nil {
		fields.Env = []EnvVariable{}
	}
	return protocol.Marshal(fields)
}

// ContentBlock is one block of a prompt.
type ContentBlock = protocol.Object

func TextBlock(text string) ContentBlock {
	return ContentBlock{{Key: "type", Value: "text"}, {Key: "text", Value: text}}
}

func ImageBlock(image protocol.PromptImage) ContentBlock {
	return ContentBlock{{Key: "type", Value: "image"}, {Key: "data", Value: image.Data}, {Key: "mimeType", Value: image.MimeType}}
}

func ResourceBlock(uri, mimeType, text string) ContentBlock {
	return ContentBlock{
		{Key: "type", Value: "resource"},
		{Key: "resource", Value: protocol.Object{{Key: "uri", Value: uri}, {Key: "mimeType", Value: mimeType}, {Key: "text", Value: text}}},
	}
}

// SystemPrompt is text for the agent's system prompt. Mode is "append".
type SystemPrompt struct {
	Mode    string         `json:"mode"`
	Content []ContentBlock `json:"content"`
}

// SessionRequest is the params of session/new, and with a SessionID of session/load.
type SessionRequest struct {
	SessionID    string
	Cwd          string
	McpServers   []McpServer
	Meta         any
	SystemPrompt *SystemPrompt
}

func (r SessionRequest) MarshalJSON() ([]byte, error) {
	fields := protocol.Object{}
	if r.SessionID != "" {
		fields = append(fields, protocol.Member{Key: "sessionId", Value: r.SessionID})
	}
	servers := r.McpServers
	if servers == nil {
		servers = []McpServer{}
	}
	fields = append(fields, protocol.Member{Key: "cwd", Value: r.Cwd}, protocol.Member{Key: "mcpServers", Value: servers})
	if r.Meta != nil {
		fields = append(fields, protocol.Member{Key: "_meta", Value: r.Meta})
	}
	if r.SystemPrompt != nil {
		fields = append(fields, protocol.Member{Key: "systemPrompt", Value: r.SystemPrompt})
	}
	return protocol.Marshal(fields)
}

// SessionResponse is the answer to session/new and session/load. Only session/new gives a
// SessionID.
type SessionResponse struct {
	SessionID     string
	ConfigOptions []protocol.SessionConfigOption
}

func (r *SessionResponse) UnmarshalJSON(data []byte) error {
	*r = SessionResponse{ConfigOptions: protocol.DecodeConfigOptions(protocol.Field(data, "configOptions"))}
	r.SessionID, _ = protocol.AsString(protocol.Field(data, "sessionId"))
	return nil
}

type ListSessionsRequest struct {
	Cwd    string  `json:"cwd"`
	Cursor *string `json:"cursor"`
}

// ListedSession is one session of a session/list page.
type ListedSession struct {
	SessionID string
	Title     *string
	UpdatedAt *string
}

type ListSessionsResponse struct {
	Sessions   []ListedSession
	NextCursor *string
}

func (r *ListSessionsResponse) UnmarshalJSON(data []byte) error {
	items, ok := protocol.AsArray(protocol.Field(data, "sessions"))
	if !ok {
		return fmt.Errorf("no list of sessions")
	}
	next := ListSessionsResponse{Sessions: []ListedSession{}, NextCursor: protocol.OptionalString(protocol.Field(data, "nextCursor"))}
	for _, item := range items {
		id, ok := protocol.AsString(protocol.Field(item, "sessionId"))
		if !ok {
			return fmt.Errorf("a session without an id")
		}
		next.Sessions = append(next.Sessions, ListedSession{
			SessionID: id,
			Title:     protocol.OptionalString(protocol.Field(item, "title")),
			UpdatedAt: protocol.OptionalString(protocol.Field(item, "updatedAt")),
		})
	}
	*r = next
	return nil
}

type PromptRequest struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

type PromptResponse struct {
	StopReason protocol.StopReason `json:"stopReason"`
}

// SteerRequest is the params of _session/steering: a prompt to add to the turn that is running.
type SteerRequest struct {
	SessionID string
	Prompt    []ContentBlock
}

func (r SteerRequest) MarshalJSON() ([]byte, error) {
	idle := protocol.Object{{Key: "idleBehavior", Value: "promptRequired"}}
	return protocol.Marshal(protocol.Object{
		{Key: "sessionId", Value: r.SessionID},
		{Key: "prompt", Value: r.Prompt},
		{Key: "_meta", Value: protocol.Object{{Key: "steering", Value: idle}}},
	})
}

// SteerResponse's Outcome is "injected", "promptRequired" or "startedNewTurn".
type SteerResponse struct {
	Outcome string `json:"outcome"`
}

// SetConfigOptionRequest is the params of session/set_config_option.
type SetConfigOptionRequest struct {
	SessionID string
	ConfigID  string
	Value     protocol.ConfigValue
}

func (r SetConfigOptionRequest) MarshalJSON() ([]byte, error) {
	fields := protocol.Object{{Key: "sessionId", Value: r.SessionID}, {Key: "configId", Value: r.ConfigID}}
	if r.Value.IsBool {
		fields = append(fields, protocol.Member{Key: "type", Value: "boolean"})
	}
	return protocol.Marshal(append(fields, protocol.Member{Key: "value", Value: r.Value}))
}

type SetConfigOptionResponse struct {
	ConfigOptions []protocol.SessionConfigOption
}

func (r *SetConfigOptionResponse) UnmarshalJSON(data []byte) error {
	options := protocol.Field(data, "configOptions")
	if _, ok := protocol.AsArray(options); !ok {
		return fmt.Errorf("no list of config options")
	}
	*r = SetConfigOptionResponse{ConfigOptions: protocol.DecodeConfigOptions(options)}
	return nil
}

// Initialize, Authenticate and the rest below send one request each and release the connection
// as soon as the response is in. Code that must act on a response before the agent's next message
// uses Do instead.

func (c *Conn) Initialize(ctx context.Context, request InitializeRequest) (InitializeResponse, error) {
	return do[InitializeResponse](ctx, c, MethodInitialize, request)
}

func (c *Conn) Authenticate(ctx context.Context, methodID string) error {
	_, err := c.Request(ctx, MethodAuthenticate, protocol.Object{{Key: "methodId", Value: methodID}})
	return err
}

func (c *Conn) NewSession(ctx context.Context, request SessionRequest) (SessionResponse, error) {
	request.SessionID = ""
	return do[SessionResponse](ctx, c, MethodSessionNew, request)
}

func (c *Conn) LoadSession(ctx context.Context, request SessionRequest) (SessionResponse, error) {
	return do[SessionResponse](ctx, c, MethodSessionLoad, request)
}

func (c *Conn) ListSessions(ctx context.Context, request ListSessionsRequest) (ListSessionsResponse, error) {
	return do[ListSessionsResponse](ctx, c, MethodSessionList, request)
}

func (c *Conn) Prompt(ctx context.Context, request PromptRequest) (PromptResponse, error) {
	return do[PromptResponse](ctx, c, MethodSessionPrompt, request)
}

func (c *Conn) Steer(ctx context.Context, request SteerRequest) (SteerResponse, error) {
	return do[SteerResponse](ctx, c, MethodSessionSteering, request)
}

func (c *Conn) SetConfigOption(ctx context.Context, request SetConfigOptionRequest) (SetConfigOptionResponse, error) {
	return do[SetConfigOptionResponse](ctx, c, MethodSetConfigOption, request)
}

// Cancel tells the agent to stop the session's turn.
func (c *Conn) Cancel(sessionID string) error {
	return c.Notify(MethodSessionCancel, protocol.Object{{Key: "sessionId", Value: sessionID}})
}

// SessionNotification is the params of session/update.
type SessionNotification struct {
	SessionID string                 `json:"sessionId"`
	Update    protocol.SessionUpdate `json:"update"`
}

// PermissionRequest is the params of session/request_permission.
type PermissionRequest struct {
	SessionID string                      `json:"sessionId"`
	ToolCall  protocol.ToolCallUpdate     `json:"toolCall"`
	Options   []protocol.PermissionOption `json:"options"`
}

// PermissionSelected answers a permission request with one of its options.
func PermissionSelected(optionID string) any {
	return protocol.Object{{Key: "outcome", Value: protocol.Object{{Key: "outcome", Value: "selected"}, {Key: "optionId", Value: optionID}}}}
}

// PermissionCancelled answers a permission request the user never answered.
func PermissionCancelled() any {
	return protocol.Object{{Key: "outcome", Value: protocol.Object{{Key: "outcome", Value: "cancelled"}}}}
}

// ElicitationRequest is the params of elicitation/create: a form to fill in when Mode is "form",
// a link to open when it is "url".
type ElicitationRequest struct {
	Mode    string
	Message string
	// ToolCallID is "" when the question belongs to no tool call.
	ToolCallID      string
	RequestedSchema protocol.QuestionForm
	URL             string
	ElicitationID   string
}

func (r *ElicitationRequest) UnmarshalJSON(data []byte) error {
	mode, okMode := protocol.AsString(protocol.Field(data, "mode"))
	message, okMessage := protocol.AsString(protocol.Field(data, "message"))
	if !okMode || !okMessage {
		return fmt.Errorf("an elicitation has a mode and a message")
	}
	next := ElicitationRequest{Mode: mode, Message: message}
	next.ToolCallID, _ = protocol.AsString(protocol.Field(data, "toolCallId"))
	switch mode {
	case "form":
		schema := protocol.Field(data, "requestedSchema")
		if !protocol.IsObject(schema) {
			return fmt.Errorf("a form elicitation has a schema")
		}
		next.RequestedSchema = protocol.QuestionForm(schema)
	case "url":
		var okURL, okID bool
		next.URL, okURL = protocol.AsString(protocol.Field(data, "url"))
		next.ElicitationID, okID = protocol.AsString(protocol.Field(data, "elicitationId"))
		if !okURL || !okID {
			return fmt.Errorf("a url elicitation has a url and an id")
		}
	}
	*r = next
	return nil
}
