package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/mcp"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// ResumeTarget is the session to reopen when the agent starts: a given one, or the latest.
type ResumeTarget struct {
	// SessionID is the session to reopen. It is "" for the latest one.
	SessionID string
}

// LatestSession is the ResumeTarget for the session used last in the working directory.
func LatestSession() *ResumeTarget { return &ResumeTarget{} }

// Options are what a Session is made of.
type Options struct {
	// Cwd is the directory the agent works in.
	Cwd string
	// Env is the agent's environment, as os.Environ gives it; nil is this process's.
	Env []string
	// Agent is the agent's registry id, and its name until Prepare gives a better one.
	Agent protocol.AgentIdentity
	// Prepare works out how to start the agent, reporting what it is doing meanwhile. See
	// PrepareLaunch.
	Prepare func(report func(detail string)) (Prepared, error)
	// StartupConfig are the settings asked for on the command line, in the order to apply them.
	StartupConfig []StartupSetting
	// DefaultMode is the mode setting: ModeAuto puts each new session in the agent's auto mode,
	// unless StartupConfig names a mode.
	DefaultMode string
	// Resume is the session to reopen, or nil for a new one.
	Resume *ResumeTarget
	// SystemPromptAppend is the guide to the chat: added to the agent's system prompt when it
	// takes one, and otherwise sent ahead of the first prompt of each session.
	SystemPromptAppend string
	// McpServers are the MCP servers the agent starts for each session.
	McpServers []acp.McpServer
	// FirstPrompt is a prompt to send as soon as the first session is open.
	FirstPrompt *string
	// ModeCeiling keeps a subagent's mode at or under its parent's (see ModeRank).
	ModeCeiling *int
	// ApprovesEverything reports whether to allow every permission request without showing it:
	// see ApprovesEverything. Nil is never. It is called without the session's lock.
	ApprovesEverything func() bool
	// OpenTerminal runs a sign-in command in a terminal the user can type in. The channel gets
	// one value when it is over: whether the command succeeded. It reports false when there is
	// no terminal to open (rex.Client.OpenPane, outside Rex).
	OpenTerminal func(command LaunchCommand, label string) (finished <-chan bool, ok bool)
	// OpenInBrowser opens a link the user agreed to open. Like Emit it is called with the
	// session's lock held.
	OpenInBrowser func(url string)
	// Emit takes each message for the page, in order. It is called with the session's lock held,
	// which is what keeps the order, so it must not call back into the Session before it
	// returns: hand the message on, or answer from another goroutine.
	Emit func(message protocol.MainMessage)
}

const (
	stderrTailUnits = 4000
	contextURI      = "claudesaurus://display-guide"
	maxSessionPages = 20
	notSent         = "A message waiting for the last turn was not sent, since the chat changed."
)

// IsAutoAllowed reports whether a permission request is for one of the chat's own tools, which
// an agent may call without asking. See mcp.IsAutoAllowed, which knows the tools and the names
// agents give them.
func IsAutoAllowed(toolCall protocol.ToolCallUpdate) bool {
	title := ""
	if toolCall.Title != nil {
		title = *toolCall.Title
	}
	return mcp.IsAutoAllowed(title, toolCall.Meta)
}

// clientCapabilities is what the chat tells an agent it can do.
var clientCapabilities = protocol.Object{
	{Key: "fs", Value: protocol.Object{{Key: "readTextFile", Value: false}, {Key: "writeTextFile", Value: false}}},
	{Key: "terminal", Value: false},
	{Key: "auth", Value: protocol.Object{{Key: "terminal", Value: true}}},
	{Key: "elicitation", Value: protocol.Object{{Key: "form", Value: protocol.Object{}}, {Key: "url", Value: protocol.Object{}}}},
	{Key: "session", Value: protocol.Object{
		{Key: "notices", Value: protocol.Object{}},
		{Key: "compaction", Value: protocol.Object{}},
		{Key: "promptSuggestions", Value: protocol.Object{}},
	}},
	{Key: "_meta", Value: protocol.Object{{Key: "terminal_output", Value: true}}},
}

// TerminalLogin is the command that signs in through a terminal: the agent's own command, with
// the sign-in method's arguments after its own and the method's variables over its own.
func TerminalLogin(launch LaunchCommand, method acp.AuthMethod) LaunchCommand {
	login := LaunchCommand{
		Command: launch.Command,
		Args:    append(append([]string{}, launch.Args...), method.Args...),
		Env:     append([]acp.EnvVariable{}, launch.Env...),
	}
	for _, variable := range method.Env {
		login.SetEnv(variable.Name, variable.Value)
	}
	return login
}

var (
	bareWord   = regexp.MustCompile(`^[\w@%+=:,./-]+$`)
	identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

func quoted(word string) string { return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'" }

func shellWord(word string) string {
	if bareWord.MatchString(word) {
		return word
	}
	return quoted(word)
}

// ShellCommand writes a command the way it would be typed in a shell, for the user to run
// themselves. Variables go in front as NAME=value, or through env when a name is not one a
// shell would take.
func ShellCommand(command LaunchCommand) string {
	program := shellWord(command.Command)
	if strings.Contains(command.Command, "=") {
		program = quoted(command.Command)
	}
	words := []string{program}
	for _, arg := range command.Args {
		words = append(words, shellWord(arg))
	}
	plain := true
	for _, variable := range command.Env {
		plain = plain && identifier.MatchString(variable.Name)
	}
	parts := []string{}
	if !plain {
		parts = append(parts, "env")
	}
	for _, variable := range command.Env {
		if plain {
			parts = append(parts, variable.Name+"="+shellWord(variable.Value))
		} else {
			parts = append(parts, shellWord(variable.Name+"="+variable.Value))
		}
	}
	return strings.Join(append(parts, words...), " ")
}

// ordered is a map that remembers the order its keys were added in, as a JavaScript Map does.
type ordered[V any] struct {
	keys   []string
	values map[string]V
}

func (o *ordered[V]) set(key string, value V) {
	if o.values == nil {
		o.values = map[string]V{}
	}
	if _, ok := o.values[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

func (o *ordered[V]) get(key string) (V, bool) {
	value, ok := o.values[key]
	return value, ok
}

func (o *ordered[V]) delete(key string) bool {
	if _, ok := o.values[key]; !ok {
		return false
	}
	delete(o.values, key)
	for i, known := range o.keys {
		if known == key {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
	return true
}

func (o *ordered[V]) clear() { o.keys, o.values = nil, nil }

type pendingQuestion struct {
	asked   protocol.Ask
	resolve func(answer protocol.QuestionAnswer)
}

// Session runs one agent for the chat: it starts the agent, opens sessions with it, sends it
// the user's prompts, and passes what it says and asks on to the page. It ports createAgent of
// src/main/agent.ts. All its methods are safe to call from any goroutine.
type Session struct {
	options Options

	mu             sync.Mutex
	child          *exec.Cmd
	conn           *acp.Conn
	sessionID      string
	agent          protocol.AgentIdentity
	agentVersion   string
	features       protocol.AgentFeatures
	launch         *LaunchCommand
	authMethods    []acp.AuthMethod
	auth           *protocol.AuthRequest
	contextPending bool
	stderrTail     []byte
	disposed       bool
	// pendingPermissions and pendingQuestions are the requests the user has yet to answer, by
	// the id the page knows each by. openedLinks are the links the user opened that the agent
	// has yet to call done: elicitation id to that id.
	pendingPermissions ordered[*acp.Responder]
	pendingQuestions   ordered[pendingQuestion]
	openedLinks        ordered[string]
	// turns is closed when the last turn asked for has ended.
	turns       chan struct{}
	firstPrompt *string
}

// NewSession makes a session. Nothing runs until Start.
func NewSession(options Options) *Session {
	turns := make(chan struct{})
	close(turns)
	return &Session{options: options, agent: options.Agent, turns: turns, firstPrompt: options.FirstPrompt}
}

var _ Agent = (*Session)(nil)

// flow is one train of work that sends the agent a request, acts on the response, and sends the
// next. The agent's next message is held back from when a response arrives until the flow sends
// its next request or ends (see acp.Conn.Call), so that what the flow does with a response takes
// effect first, as it does on the TypeScript's one thread. A flow must call done before it
// waits on anything else.
type flow struct{ release func() }

func (f *flow) done() {
	if f.release != nil {
		f.release()
		f.release = nil
	}
}

func call[T any](f *flow, conn *acp.Conn, method string, params any) (T, error) {
	f.done()
	result, release, err := acp.Do[T](context.Background(), conn, method, params)
	f.release = release
	return result, err
}

// emit sends a message to the page. The caller holds the lock.
func (s *Session) emit(message protocol.MainMessage) {
	if !s.disposed {
		s.options.Emit(message)
	}
}

// reportError shows an error in the chat. The caller holds the lock.
func (s *Session) reportError(message string, fatal bool) {
	s.emit(protocol.MainError{Fatal: fatal, Message: message})
}

func (s *Session) locked(do func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	do()
}

// cancelPendingPrompts answers everything the user has yet to answer as cancelled, and takes it
// off the page. The caller holds the lock.
func (s *Session) cancelPendingPrompts() {
	for _, requestID := range s.pendingPermissions.keys {
		s.pendingPermissions.values[requestID].Reply(acp.PermissionCancelled())
		s.emit(protocol.MainPermissionClosed{RequestID: requestID})
	}
	s.pendingPermissions.clear()
	for _, requestID := range s.pendingQuestions.keys {
		s.pendingQuestions.values[requestID].resolve(protocol.QuestionAnswer{Action: protocol.AnswerCancel})
		s.emit(protocol.MainQuestionClosed{RequestID: requestID})
	}
	s.pendingQuestions.clear()
	for _, elicitationID := range s.openedLinks.keys {
		s.emit(protocol.MainQuestionClosed{RequestID: s.openedLinks.values[elicitationID]})
	}
	s.openedLinks.clear()
}

// askUser puts a question to the user and replies to the agent's request with their answer, as
// respond words it. It runs on the connection's reading goroutine, so it only asks: the answer
// comes through AnswerQuestion.
func (s *Session) askUser(asked protocol.Ask, reply *acp.Responder, respond func(protocol.QuestionAnswer) any) {
	requestID := randomUUID()
	s.locked(func() {
		s.pendingQuestions.set(requestID, pendingQuestion{asked: asked, resolve: func(answer protocol.QuestionAnswer) {
			reply.Reply(respond(answer))
		}})
		s.emit(protocol.MainQuestion{Question: protocol.Question{RequestID: requestID, Ask: asked}})
	})
	context.AfterFunc(reply.Context(), func() {
		s.locked(func() {
			if !s.pendingQuestions.delete(requestID) {
				return
			}
			reply.Reply(respond(protocol.QuestionAnswer{Action: protocol.AnswerCancel}))
			s.emit(protocol.MainQuestionClosed{RequestID: requestID})
		})
	})
}

// gatedReader holds back the end of the agent's output until its exit has been reported, or half
// a second has passed, so that "the agent exited" reaches the chat before the errors of the
// requests that were waiting on it.
type gatedReader struct {
	io.Reader
	gate <-chan struct{}
}

func (g gatedReader) Read(p []byte) (int, error) {
	n, err := g.Reader.Read(p)
	if err != nil && n == 0 {
		select {
		case <-g.gate:
		case <-time.After(500 * time.Millisecond):
		}
	}
	return n, err
}

// connect starts the agent and a connection to it. When the agent cannot be started it says so
// in the chat, and returns a connection that is closed already.
func (s *Session) connect(command LaunchCommand) *acp.Conn {
	conn := acp.New()
	s.handle(conn)

	env := s.options.Env
	if env == nil {
		env = os.Environ()
	}
	env = append([]string{}, env...)
	for _, variable := range command.Env {
		env = append(env, variable.Name+"="+variable.Value)
	}
	child := exec.Command(lookPath(command.Command, env), command.Args...)
	child.Dir = s.options.Cwd
	child.Env = env

	fail := func(err error) *acp.Conn {
		s.locked(func() {
			s.conn = conn
			s.reportError(fmt.Sprintf("Could not start %s: %s", s.agent.Name, ErrorMessage(err)), true)
		})
		conn.Close()
		return conn
	}
	stdin, err := child.StdinPipe()
	if err != nil {
		return fail(err)
	}
	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		return fail(err)
	}
	stderr, stderrWriter, err := os.Pipe()
	if err != nil {
		stdout.Close()
		stdoutWriter.Close()
		return fail(err)
	}
	child.Stdout, child.Stderr = stdoutWriter, stderrWriter
	err = child.Start()
	stdoutWriter.Close()
	stderrWriter.Close()
	if err != nil {
		stdout.Close()
		stderr.Close()
		return fail(err)
	}

	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		defer stderr.Close()
		buffer := make([]byte, 4096)
		for {
			n, err := stderr.Read(buffer)
			if n > 0 {
				s.locked(func() {
					// Four bytes hold at least one UTF-16 unit, so this keeps the last 4000
					// units and more.
					s.stderrTail = append(s.stderrTail, buffer[:n]...)
					if over := len(s.stderrTail) - 4*stderrTailUnits; over > 0 {
						s.stderrTail = append([]byte(nil), s.stderrTail[over:]...)
					}
				})
			}
			if err != nil {
				return
			}
		}
	}()

	exited := make(chan struct{})
	go func() {
		defer close(exited)
		waitErr := child.Wait()
		select {
		case <-stderrDone:
		case <-time.After(100 * time.Millisecond):
		}
		s.locked(func() {
			if s.disposed {
				return
			}
			s.cancelPendingPrompts()
			message := fmt.Sprintf("%s exited (%s).", s.agent.Name, exitReason(child.ProcessState, waitErr))
			tail := jsfmt.Trim(utf16Tail(validUTF8(s.stderrTail), stderrTailUnits))
			if detail := lastLines(tail, 6); detail != "" {
				message += "\n" + detail
			}
			s.reportError(message, true)
		})
	}()

	disposed := false
	s.locked(func() {
		s.child = child
		s.conn = conn
		disposed = s.disposed
	})
	conn.Start(gatedReader{Reader: stdout, gate: exited}, stdin)
	if disposed {
		// Dispose came while the agent was starting, and found nothing to stop.
		s.Dispose()
	}
	go func() {
		<-conn.Done()
		stdin.Close()
		<-exited
		stdout.Close()
	}()
	return conn
}

// handle registers what the session does with the agent's requests and notifications. The
// handlers run on the connection's reading goroutine, in the order the messages arrived.
func (s *Session) handle(conn *acp.Conn) {
	conn.OnNotification(acp.MethodSessionUpdate, func(_ string, params json.RawMessage) {
		var notification acp.SessionNotification
		if json.Unmarshal(params, &notification) != nil {
			return
		}
		s.locked(func() {
			if s.sessionID != "" && notification.SessionID == s.sessionID {
				s.emit(protocol.MainUpdate{Update: notification.Update})
			}
		})
	})

	conn.OnRequest(acp.MethodRequestPermission, func(_ string, params json.RawMessage, reply *acp.Responder) {
		var request acp.PermissionRequest
		if err := json.Unmarshal(params, &request); err != nil {
			reply.Fail(acp.InvalidParams(err.Error()))
			return
		}
		kinds := []string{}
		if s.options.ApprovesEverything != nil && s.options.ApprovesEverything() {
			kinds = []string{"allow_once", "allow_always"}
		} else if IsAutoAllowed(request.ToolCall) {
			kinds = []string{"allow_once"}
		}
		for _, kind := range kinds {
			for _, option := range request.Options {
				if option.Kind == kind {
					reply.Reply(acp.PermissionSelected(option.OptionID))
					return
				}
			}
		}
		requestID := randomUUID()
		s.locked(func() {
			s.pendingPermissions.set(requestID, reply)
			s.emit(protocol.MainPermissionRequest{RequestID: requestID, ToolCall: request.ToolCall, Options: request.Options})
		})
		context.AfterFunc(reply.Context(), func() {
			s.locked(func() {
				if !s.pendingPermissions.delete(requestID) {
					return
				}
				reply.Reply(acp.PermissionCancelled())
				s.emit(protocol.MainPermissionClosed{RequestID: requestID})
			})
		})
	})

	conn.OnRequest(acp.MethodElicitationCreate, func(_ string, params json.RawMessage, reply *acp.Responder) {
		var request acp.ElicitationRequest
		if err := json.Unmarshal(params, &request); err != nil {
			reply.Fail(acp.InvalidParams(err.Error()))
			return
		}
		var toolCallID *string
		if request.ToolCallID != "" {
			toolCallID = &request.ToolCallID
		}
		asIs := func(answer protocol.QuestionAnswer) any { return answer }
		switch {
		case request.Mode == "form":
			s.askUser(protocol.Ask{Kind: protocol.AskForm, ToolCallID: toolCallID, Message: request.Message, Form: request.RequestedSchema}, reply, asIs)
		case request.Mode == "url" && isWebLink(request.URL):
			s.askUser(protocol.Ask{
				Kind:          protocol.AskLink,
				ToolCallID:    toolCallID,
				Message:       request.Message,
				URL:           request.URL,
				ElicitationID: request.ElicitationID,
			}, reply, asIs)
		default:
			reply.Reply(protocol.QuestionAnswer{Action: protocol.AnswerCancel})
		}
	})

	conn.OnNotification(acp.MethodElicitationDone, func(_ string, params json.RawMessage) {
		elicitationID, ok := protocol.AsString(protocol.Field(params, "elicitationId"))
		if !ok {
			return
		}
		s.locked(func() {
			requestID, ok := s.openedLinks.get(elicitationID)
			if !ok {
				return
			}
			s.openedLinks.delete(elicitationID)
			s.emit(protocol.MainQuestionClosed{RequestID: requestID})
		})
	})

	conn.OnRequest(GrokQuestionMethod, func(_ string, params json.RawMessage, reply *acp.Responder) {
		var question GrokQuestion
		if err := json.Unmarshal(params, &question); err != nil {
			reply.Fail(acp.InvalidParams(err.Error()))
			return
		}
		s.askUser(GrokAsk(question), reply, func(answer protocol.QuestionAnswer) any { return GrokReply(question, answer) })
	})

	conn.OnRequest(CursorQuestionMethod, func(_ string, params json.RawMessage, reply *acp.Responder) {
		var question CursorQuestion
		if err := json.Unmarshal(params, &question); err != nil {
			reply.Fail(acp.InvalidParams(err.Error()))
			return
		}
		s.askUser(CursorAsk(question), reply, func(answer protocol.QuestionAnswer) any { return CursorReply(question, answer) })
	})

	conn.OnNotification("*", func(method string, params json.RawMessage) {
		s.locked(func() {
			if note, ok := ParseGrokNotification(method, params); ok {
				if task := GrokMessage(note, s.sessionID); task != nil {
					s.emit(task)
				}
			}
			if method != acp.MethodAuthStatusUpdate {
				return
			}
			if account, ok := activeAccount(params); ok {
				if account.Label == "" {
					account.Label = s.agent.Name
				}
				s.emit(protocol.MainAccount{Account: account})
			}
		})
	})
}

// lookPath finds a program named without a directory on the PATH of the environment it is to
// run in, as Node does, where Go would look on this process's. A program it cannot find is
// returned as it is, for the start to fail on.
func lookPath(program string, env []string) string {
	if strings.ContainsRune(program, os.PathSeparator) {
		return program
	}
	path, found := "", false
	for _, variable := range env {
		if value, ok := strings.CutPrefix(variable, "PATH="); ok {
			path, found = value, true
		}
	}
	if !found {
		return program
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		candidate := filepath.Join(dir, program)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate
		}
	}
	return program
}

// isWebLink reports whether a link is one to open in a browser.
func isWebLink(link string) bool {
	parsed, err := url.Parse(link)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// activeAccount reads the account an auth/status_update names: the active one, or the first.
// Its label is "" when the agent gives none. It reports false when there is no account, or the
// accounts are not as the agent should send them.
func activeAccount(params json.RawMessage) (protocol.AccountInfo, bool) {
	accounts, _ := protocol.AsArray(protocol.Field(params, "accounts"))
	found := []protocol.AccountInfo{}
	chosen := -1
	for i, raw := range accounts {
		label, okLabel := optionalField(raw, "label", protocol.AsString)
		email, okEmail := optionalField(raw, "email", protocol.AsString)
		active, okActive := optionalField(raw, "active", protocol.AsBool)
		if !protocol.IsObject(raw) || !okLabel || !okEmail || !okActive {
			return protocol.AccountInfo{}, false
		}
		account := protocol.AccountInfo{Email: email}
		if label != nil {
			account.Label = *label
		}
		found = append(found, account)
		if chosen < 0 && active != nil && *active {
			chosen = i
		}
	}
	if len(found) == 0 {
		return protocol.AccountInfo{}, false
	}
	if chosen < 0 {
		chosen = 0
	}
	return found[chosen], true
}

// optionalField reads a field that may be missing. It reports false when the field is there
// and is not what read takes: null included.
func optionalField[T any](raw json.RawMessage, key string, read func([]byte) (T, bool)) (*T, bool) {
	value := protocol.Field(raw, key)
	if value == nil {
		return nil, true
	}
	got, ok := read(value)
	if !ok {
		return nil, false
	}
	return &got, true
}

func (s *Session) sessionRequest(sessionID string, features protocol.AgentFeatures) acp.SessionRequest {
	tools := make([]string, len(mcp.AutoAllowed))
	for i, tool := range mcp.AutoAllowed {
		tools[i] = mcp.ClaudePrefix + tool
	}
	options := protocol.Object{{Key: "allowedTools", Value: tools}}
	request := acp.SessionRequest{
		SessionID:  sessionID,
		Cwd:        s.options.Cwd,
		McpServers: s.options.McpServers,
		Meta:       protocol.Object{{Key: "claudeCode", Value: protocol.Object{{Key: "options", Value: options}}}},
	}
	if features.SystemPrompt {
		request.SystemPrompt = &acp.SystemPrompt{Mode: "append", Content: []acp.ContentBlock{acp.TextBlock(s.options.SystemPromptAppend)}}
	}
	return request
}

// announce makes a session the current one and tells the page. The caller holds the lock.
func (s *Session) announce(sessionID string, configOptions []protocol.SessionConfigOption, loadingHistory bool) {
	s.sessionID = sessionID
	s.auth = nil
	s.contextPending = !s.features.SystemPrompt
	s.emit(protocol.MainSession{Session: protocol.SessionInfo{
		SessionID:      sessionID,
		Cwd:            s.options.Cwd,
		Agent:          s.agent,
		AgentVersion:   s.agentVersion,
		Features:       s.features,
		ConfigOptions:  configOptions,
		LoadingHistory: loadingHistory,
	}})
}

// finishSession sets a session up once it is open: the command line's settings, the auto mode,
// the mode ceiling, and then the first prompt.
func (s *Session) finishSession(f *flow, configOptions []protocol.SessionConfigOption) {
	current := configOptions
	apply := func(change *ConfigChange) {
		if change == nil {
			return
		}
		if next, ok := s.setConfig(f, change.ConfigID, protocol.TextValue(change.Value)); ok {
			current = next
		}
	}
	applied, skipped := PickStartupConfig(s.options.StartupConfig, current)
	for i := range applied {
		apply(&applied[i])
	}
	asksMode := false
	for _, setting := range s.options.StartupConfig {
		asksMode = asksMode || setting.Name == "mode"
	}
	if !asksMode && s.options.DefaultMode == ModeAuto {
		apply(AutoMode(current, s.options.ModeCeiling))
	}
	if s.options.ModeCeiling != nil {
		apply(ModeWithin(current, *s.options.ModeCeiling))
	}
	var send func()
	s.locked(func() {
		if len(skipped) > 0 {
			flags := make([]string, len(skipped))
			for i, name := range skipped {
				flags[i] = "--" + name
			}
			s.reportError(fmt.Sprintf("%s has no setting for %s.", s.agent.Name, strings.Join(flags, ", ")), false)
		}
		text := s.firstPrompt
		s.firstPrompt = nil
		if text != nil {
			s.emit(protocol.MainUserMessage{Text: *text})
			send = s.reserveTurn(*text, nil)
		}
	})
	if send != nil {
		go send()
	}
}

// openSession opens a new session, or loads a past one when given its id.
func (s *Session) openSession(f *flow, conn *acp.Conn, sessionID string) error {
	var features protocol.AgentFeatures
	s.locked(func() {
		features = s.features
		if sessionID != "" {
			s.announce(sessionID, nil, true)
		}
	})
	if sessionID != "" {
		session, err := call[acp.SessionResponse](f, conn, acp.MethodSessionLoad, s.sessionRequest(sessionID, features))
		if err != nil {
			return err
		}
		s.locked(func() {
			s.emit(protocol.MainHistoryLoaded{})
			s.emit(protocol.MainConfigOptions{ConfigOptions: session.ConfigOptions})
		})
		s.finishSession(f, session.ConfigOptions)
		return nil
	}
	session, err := call[acp.SessionResponse](f, conn, acp.MethodSessionNew, s.sessionRequest("", features))
	if err != nil {
		return err
	}
	s.locked(func() { s.announce(session.SessionID, session.ConfigOptions, false) })
	s.finishSession(f, session.ConfigOptions)
	return nil
}

// pastSessions lists the sessions of the working directory, the one used last first.
func (s *Session) pastSessions(f *flow, conn *acp.Conn) ([]protocol.PastSession, error) {
	sessions := []protocol.PastSession{}
	var cursor *string
	for page := 0; page < maxSessionPages; page++ {
		listed, err := call[acp.ListSessionsResponse](f, conn, acp.MethodSessionList, acp.ListSessionsRequest{Cwd: s.options.Cwd, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, session := range listed.Sessions {
			sessions = append(sessions, protocol.PastSession{SessionID: session.SessionID, Title: session.Title, UpdatedAt: session.UpdatedAt})
		}
		cursor = listed.NextCursor
		if cursor == nil || *cursor == "" {
			break
		}
	}
	when := func(session protocol.PastSession) string {
		if session.UpdatedAt == nil {
			return ""
		}
		return *session.UpdatedAt
	}
	sort.SliceStable(sessions, func(a, b int) bool { return when(sessions[a]) > when(sessions[b]) })
	return sessions, nil
}

// showAuth shows the sign-in panel, with a line of status and a command to run when there is
// one. The caller holds the lock.
func (s *Session) showAuth(status, command *string) {
	methods := make([]protocol.AuthChoice, len(s.authMethods))
	for i, method := range s.authMethods {
		kind := protocol.AuthAgent
		if method.Type == "terminal" {
			kind = protocol.AuthTerminal
		}
		methods[i] = protocol.AuthChoice{ID: method.ID, Name: method.Name, Description: method.Description, Kind: kind}
	}
	s.auth = &protocol.AuthRequest{Methods: methods, Status: status, Command: command}
	s.emit(protocol.MainAuth{Auth: *s.auth})
}

func isAuthRequired(err error) bool {
	var failure *acp.RPCError
	return errors.As(err, &failure) && failure.Code == acp.CodeAuthRequired
}

// openFirst opens the session the chat starts with: the one to resume when there is one and
// the agent can, and otherwise a new one. An agent that wants the user signed in first gets
// the sign-in panel instead of an error.
func (s *Session) openFirst(f *flow, conn *acp.Conn) error {
	err := func() error {
		sessionID := ""
		if resume := s.options.Resume; resume != nil {
			var canResume bool
			s.locked(func() {
				canResume = s.features.Resume
				if !canResume {
					s.reportError(s.agent.Name+" cannot reopen past sessions, so this is a new one.", false)
				}
			})
			if canResume && resume.SessionID != "" {
				sessionID = resume.SessionID
			} else if canResume {
				past, err := s.pastSessions(f, conn)
				if err != nil {
					return err
				}
				if len(past) > 0 {
					sessionID = past[0].SessionID
				}
			}
		}
		return s.openSession(f, conn, sessionID)
	}()
	if err == nil {
		return nil
	}
	handled := false
	s.locked(func() {
		if !isAuthRequired(err) || len(s.authMethods) == 0 {
			return
		}
		handled = true
		var status *string
		if s.auth != nil {
			status = protocol.Ptr("Still not signed in: " + ErrorMessage(err))
		}
		s.showAuth(status, nil)
	})
	if handled {
		return nil
	}
	return err
}

// promptBlocks makes the blocks of a prompt: its images, then its text. The first prompt of a
// session to an agent that takes no system prompt carries the guide in front. The caller holds
// the lock.
func (s *Session) promptBlocks(text string, images []protocol.PromptImage) []acp.ContentBlock {
	blocks := []acp.ContentBlock{}
	if s.contextPending {
		s.contextPending = false
		guide := s.options.SystemPromptAppend
		if s.features.EmbeddedContext {
			blocks = append(blocks, acp.ResourceBlock(contextURI, "text/markdown", guide))
		} else {
			blocks = append(blocks, acp.TextBlock(guide+"\n\n---\n\n"))
		}
	}
	for _, image := range images {
		blocks = append(blocks, acp.ImageBlock(image))
	}
	if text != "" {
		blocks = append(blocks, acp.TextBlock(text))
	}
	return blocks
}

// reserveTurn takes the next turn for a prompt, and returns the function that runs it: it
// waits for the turns before it, sends the prompt, and returns when the turn has ended. Turns
// run in the order they were reserved. It returns nil when there is no session to prompt. The
// caller holds the lock.
func (s *Session) reserveTurn(text string, images []protocol.PromptImage) func() {
	if s.conn == nil || s.sessionID == "" {
		return nil
	}
	conn, sessionID := s.conn, s.sessionID
	blocks := s.promptBlocks(text, images)
	previous, ended := s.turns, make(chan struct{})
	s.turns = ended
	return func() {
		defer close(ended)
		<-previous
		stale := false
		s.locked(func() {
			if stale = sessionID != s.sessionID; stale {
				s.reportError(notSent, false)
				return
			}
			s.emit(protocol.MainTurnStarted{SessionID: sessionID})
		})
		if stale {
			return
		}
		response, release, err := acp.Do[acp.PromptResponse](context.Background(), conn, acp.MethodSessionPrompt, acp.PromptRequest{SessionID: sessionID, Prompt: blocks})
		defer release()
		s.locked(func() {
			if err != nil {
				s.reportError(ErrorMessage(err), false)
				s.emit(protocol.MainTurnEnded{SessionID: sessionID, StopReason: protocol.StopError})
				return
			}
			s.emit(protocol.MainTurnEnded{SessionID: sessionID, StopReason: response.StopReason})
		})
	}
}

func (s *Session) setConfig(f *flow, configID string, value protocol.ConfigValue) ([]protocol.SessionConfigOption, bool) {
	var conn *acp.Conn
	var sessionID string
	s.locked(func() { conn, sessionID = s.conn, s.sessionID })
	if conn == nil || sessionID == "" {
		return nil, false
	}
	response, err := call[acp.SetConfigOptionResponse](f, conn, acp.MethodSetConfigOption, acp.SetConfigOptionRequest{SessionID: sessionID, ConfigID: configID, Value: value})
	ok := err == nil
	s.locked(func() {
		if err != nil {
			s.reportError(fmt.Sprintf("Could not change %s: %s", configID, ErrorMessage(err)), false)
			return
		}
		s.emit(protocol.MainConfigOptions{ConfigOptions: response.ConfigOptions})
	})
	return response.ConfigOptions, ok
}

func (s *Session) retryAuth(f *flow) {
	var conn *acp.Conn
	s.locked(func() {
		if s.conn == nil || s.auth == nil {
			return
		}
		conn = s.conn
		s.showAuth(protocol.Ptr("Trying again…"), nil)
	})
	if conn == nil {
		return
	}
	if err := s.openFirst(f, conn); err != nil {
		s.locked(func() {
			if !s.disposed {
				s.showAuth(protocol.Ptr(ErrorMessage(err)), nil)
			}
		})
	}
}

// Start starts the agent and opens its first session. It returns when the session is open, or
// could not be opened, or waits for the user to sign in.
func (s *Session) Start() {
	f := &flow{}
	defer f.done()
	s.locked(func() { s.emit(protocol.MainConnecting{Agent: s.agent}) })
	err := func() error {
		prepared, err := s.options.Prepare(func(detail string) {
			s.locked(func() { s.emit(protocol.MainConnecting{Agent: s.agent, Detail: &detail}) })
		})
		if err != nil {
			return err
		}
		disposed := false
		s.locked(func() {
			if disposed = s.disposed; disposed {
				return
			}
			s.agent.Name = prepared.Name
			s.launch = &prepared.Launch
			s.emit(protocol.MainConnecting{Agent: s.agent, Detail: protocol.Ptr("Starting " + s.agent.Name + "…")})
		})
		if disposed {
			return nil
		}
		conn := s.connect(prepared.Launch)
		initialized, err := call[acp.InitializeResponse](f, conn, acp.MethodInitialize, initializeRequest())
		if err != nil {
			return err
		}
		s.locked(func() {
			s.agentVersion = initialized.AgentVersion
			s.features = AgentFeatures(initialized)
			s.authMethods = initialized.AuthMethods
		})
		return s.openFirst(f, conn)
	}()
	if err != nil {
		s.locked(func() {
			s.reportError(fmt.Sprintf("Could not start a %s session: %s", s.agent.Name, ErrorMessage(err)), true)
		})
	}
}

// initializeRequest is how the chat introduces itself to an agent.
func initializeRequest() acp.InitializeRequest {
	return acp.InitializeRequest{
		ProtocolVersion:    1,
		ClientInfo:         acp.Implementation{Name: "claudesaurus", Title: "Claudesaurus", Version: "0.1.0"},
		ClientCapabilities: clientCapabilities,
	}
}

// verifyTimeout is how long a connector gets to answer before VerifyLaunch stops it.
var verifyTimeout = 120 * time.Second

// VerifyLaunch starts a connector and reports whether it answers ACP's initialize, which is
// what makes a new version of one safe to keep. env is the environment to start it in, the
// process's own when nil; the command's variables are added to it. The connector is stopped
// before VerifyLaunch returns.
func VerifyLaunch(command LaunchCommand, env []string) error {
	if env == nil {
		env = os.Environ()
	}
	env = append([]string{}, env...)
	for _, variable := range command.Env {
		env = append(env, variable.Name+"="+variable.Value)
	}
	child := exec.Command(lookPath(command.Command, env), command.Args...)
	child.Env = env
	stdin, err := child.StdinPipe()
	if err != nil {
		return err
	}
	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	child.Stdout = stdoutWriter
	err = child.Start()
	stdoutWriter.Close()
	if err != nil {
		return err
	}
	stop := func() {
		if child.Process.Signal(syscall.SIGTERM) != nil {
			child.Process.Kill()
		}
	}
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		child.Wait()
	}()
	timeout := time.AfterFunc(verifyTimeout, stop)
	defer timeout.Stop()

	conn := acp.New()
	conn.Start(stdout, stdin)
	initialized := make(chan error, 1)
	go func() {
		_, err := conn.Request(context.Background(), acp.MethodInitialize, initializeRequest())
		initialized <- err
	}()
	stopped := errors.New("Connector stopped during initialization.")
	select {
	case err = <-initialized:
		if err != nil {
			// A connector that stopped also closed the connection: say the first of the two.
			select {
			case <-exited:
				err = stopped
			case <-time.After(100 * time.Millisecond):
			}
		}
	case <-exited:
		err = stopped
	}
	conn.Close()
	stdin.Close()
	stop()
	return err
}

// Authenticate signs in with one of the agent's methods: in a terminal pane for a method that
// needs one, and otherwise by asking the agent, which opens a browser. It carries on to open
// the session once signed in.
func (s *Session) Authenticate(methodID string) {
	f := &flow{}
	defer f.done()
	var conn *acp.Conn
	var method *acp.AuthMethod
	var launch LaunchCommand
	var name string
	s.locked(func() {
		for i := range s.authMethods {
			if s.authMethods[i].ID == methodID {
				method = &s.authMethods[i]
				break
			}
		}
		if s.conn == nil || s.launch == nil || method == nil {
			return
		}
		conn, launch, name = s.conn, *s.launch, s.agent.Name
	})
	if conn == nil {
		return
	}
	if method.Type == "terminal" {
		login := TerminalLogin(launch, *method)
		finished, ok := s.options.OpenTerminal(login, name+" sign-in")
		if !ok {
			s.locked(func() {
				s.showAuth(protocol.Ptr("Run this in a terminal to sign in, then choose Try again."), protocol.Ptr(ShellCommand(login)))
			})
			return
		}
		s.locked(func() {
			s.showAuth(protocol.Ptr("Sign in in the pane that opened below this one. This carries on when it closes."), nil)
		})
		if <-finished {
			s.retryAuth(f)
			return
		}
		s.locked(func() {
			if !s.disposed {
				s.showAuth(protocol.Ptr("The sign-in pane closed without signing in."), nil)
			}
		})
		return
	}
	s.locked(func() {
		s.showAuth(protocol.Ptr(fmt.Sprintf("Signing in with %s. Finish in the browser window that opens.", method.Name)), nil)
	})
	_, err := call[json.RawMessage](f, conn, acp.MethodAuthenticate, protocol.Object{{Key: "methodId", Value: methodID}})
	if err == nil {
		err = s.openFirst(f, conn)
	}
	if err != nil {
		s.locked(func() {
			if !s.disposed {
				s.showAuth(protocol.Ptr("Could not sign in: "+ErrorMessage(err)), nil)
			}
		})
	}
}

// RetryAuth tries again to open the session, for a user who has signed in meanwhile.
func (s *Session) RetryAuth() {
	f := &flow{}
	defer f.done()
	s.retryAuth(f)
}

// Prompt sends a prompt, after any turn still running, and returns when its turn has ended.
func (s *Session) Prompt(text string, images []protocol.PromptImage) {
	if run := s.Reserve(text, images); run != nil {
		run()
	}
}

// Reserve takes the next turn for a prompt and returns the function that runs it: it waits for
// the turns reserved before it, sends the prompt, and returns when the turn has ended. It is nil
// when there is no session to prompt. Turns run in the order of the calls to Reserve, which is
// how a caller that must not wait keeps its prompts in order: Reserve at once, run on a
// goroutine.
func (s *Session) Reserve(text string, images []protocol.PromptImage) (run func()) {
	s.locked(func() { run = s.reserveTurn(text, images) })
	return run
}

// Steer adds a prompt to the turn that is running, for an agent that can take one. When no
// turn is running after all, the agent says so and the prompt is sent as a turn of its own.
func (s *Session) Steer(text string, images []protocol.PromptImage) {
	f := &flow{}
	defer f.done()
	var conn *acp.Conn
	var request acp.SteerRequest
	s.locked(func() {
		if s.conn == nil || s.sessionID == "" || !s.features.Steer {
			return
		}
		conn = s.conn
		request = acp.SteerRequest{SessionID: s.sessionID, Prompt: s.promptBlocks(text, images)}
	})
	if conn == nil {
		return
	}
	response, err := call[acp.SteerResponse](f, conn, acp.MethodSessionSteering, request)
	if err != nil {
		s.locked(func() { s.reportError(ErrorMessage(err), false) })
		return
	}
	if response.Outcome == "promptRequired" {
		var run func()
		s.locked(func() { run = s.reserveTurn(text, images) })
		f.done()
		if run != nil {
			run()
		}
	}
}

// Cancel stops the turn that is running, and withdraws what it was asking the user.
func (s *Session) Cancel() {
	var conn *acp.Conn
	var sessionID string
	s.locked(func() {
		if s.conn == nil || s.sessionID == "" {
			return
		}
		conn, sessionID = s.conn, s.sessionID
		s.cancelPendingPrompts()
	})
	if conn != nil {
		conn.Cancel(sessionID)
	}
}

func (s *Session) ResolvePermission(requestID string, optionID *string) {
	s.locked(func() {
		reply, ok := s.pendingPermissions.get(requestID)
		if !ok {
			return
		}
		s.pendingPermissions.delete(requestID)
		if optionID == nil {
			reply.Reply(acp.PermissionCancelled())
		} else {
			reply.Reply(acp.PermissionSelected(*optionID))
		}
		s.emit(protocol.MainPermissionClosed{RequestID: requestID})
	})
}

// AnswerQuestion gives the agent the user's answer to a question. A link the user agrees to
// open is opened, and stays on the page until the agent says the sign-in behind it is done, or
// the page dismisses it by answering once more.
func (s *Session) AnswerQuestion(requestID string, answer protocol.QuestionAnswer) {
	s.locked(func() {
		pending, ok := s.pendingQuestions.get(requestID)
		if !ok {
			for _, elicitationID := range append([]string(nil), s.openedLinks.keys...) {
				if s.openedLinks.values[elicitationID] != requestID {
					continue
				}
				s.openedLinks.delete(elicitationID)
				s.emit(protocol.MainQuestionClosed{RequestID: requestID})
			}
			return
		}
		s.pendingQuestions.delete(requestID)
		if pending.asked.Kind == protocol.AskLink && answer.Action == protocol.AnswerAccept {
			s.options.OpenInBrowser(pending.asked.URL)
			s.openedLinks.set(pending.asked.ElicitationID, requestID)
			pending.resolve(answer)
			return
		}
		pending.resolve(answer)
		s.emit(protocol.MainQuestionClosed{RequestID: requestID})
	})
}

func (s *Session) SetConfig(configID string, value protocol.ConfigValue) ([]protocol.SessionConfigOption, bool) {
	f := &flow{}
	defer f.done()
	return s.setConfig(f, configID, value)
}

// reopen runs one of the calls that replace the session: it withdraws what the old session was
// asking the user, and shows an error when the new one cannot be opened.
func (s *Session) reopen(sessionID, failure string) {
	f := &flow{}
	defer f.done()
	var conn *acp.Conn
	s.locked(func() {
		if conn = s.conn; conn != nil {
			s.cancelPendingPrompts()
		}
	})
	if conn == nil {
		return
	}
	if err := s.openSession(f, conn, sessionID); err != nil {
		s.locked(func() { s.reportError(failure+": "+ErrorMessage(err), false) })
	}
}

func (s *Session) NewSession() { s.reopen("", "Could not start a new session") }

func (s *Session) Resume(sessionID string) {
	s.reopen(sessionID, "Could not open session "+sessionID)
}

func (s *Session) ListSessions() {
	f := &flow{}
	defer f.done()
	var conn *acp.Conn
	s.locked(func() { conn = s.conn })
	if conn == nil {
		return
	}
	sessions, err := s.pastSessions(f, conn)
	s.locked(func() {
		s.emit(protocol.MainSessions{Sessions: sessions})
		if err != nil {
			s.reportError("Could not list sessions: "+ErrorMessage(err), false)
		}
	})
}

// Dispose stops the agent. Nothing reaches the page after it.
func (s *Session) Dispose() {
	var conn *acp.Conn
	var child *exec.Cmd
	s.locked(func() {
		s.disposed = true
		s.cancelPendingPrompts()
		conn, child = s.conn, s.child
	})
	if conn != nil {
		conn.Close()
	}
	if child != nil && child.Process != nil {
		if child.Process.Signal(syscall.SIGTERM) != nil {
			child.Process.Kill()
		}
	}
}
