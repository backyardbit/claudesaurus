package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
	"github.com/backyardbit/claudesaurus/go/internal/hosts"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/launcher"
	"github.com/backyardbit/claudesaurus/go/internal/mcp"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/projects"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/subagents"
	"github.com/backyardbit/claudesaurus/go/internal/updater"
)

// src/main/main.ts: the chat's main process. It starts the agent, keeps what the page needs to
// be shown again, and passes messages between the page, the agent, the chat's socket and the
// pane's terminal.
//
// The TypeScript runs on one thread. Here mu stands in for it: everything below that touches
// the chat's state runs with mu held, and so do the timers of the pieces that have them, which
// get a clock that takes mu. What must not wait for mu (the agent's messages, which it emits
// with its own lock held, and the subagent manager's news) is queued and handled in order by
// one goroutine. Nothing waits for the agent with mu held: its slow calls run on goroutines.

// runtimeEnvPrefixes are variables an agent must not inherit: those of the TypeScript app's
// runtime, which it has no use for, and those of the debug page, whose streams are the chat's.
var runtimeEnvPrefixes = []string{"ELECTRON_", "PIXEL_", "CHROME_", page.TransportEnv}

// transient are the messages a reloaded page is not shown again.
var transient = map[string]bool{
	"sessions":            true,
	"agents":              true,
	"projects":            true,
	"celebrate":           true,
	"subagents":           true,
	"background":          true,
	"backgroundTask":      true,
	"backgroundTaskEnded": true,
	"selfTurnEnded":       true,
}

type chat struct {
	// mu is the one thread of main.ts. See the note above.
	mu      sync.Mutex
	ctx     context.Context
	session launcher.ChatSession
	flags   launcher.ChatFlags
	cwd     string
	rex     *rex.Client
	page    page.Page
	write   func(sequence string)
	events  tasks

	socket     *chatsocket.Socket
	socketPath string
	subagents  *subagents.Manager
	background *agent.BackgroundWork
	workflows  *agent.WorkflowRuns
	autoClose  *agent.AutoClose
	status     *agent.StatusReporter
	resume     *agent.ResumeReporter
	store      *agent.SessionStore
	settings   agent.Settings
	debug      *agent.DebugCapture
	updater    *updater.Updater
	claude     claudeAdapter
	connectors *agent.Connectors

	agent agent.Agent
	// generation counts the agents started, so that what one emitted before it was replaced
	// is dropped.
	generation int

	// parentSocket is the socket of the chat that started this one on another machine, "" for
	// any other chat. isSubagent says that another chat started this one, on either machine.
	parentSocket string
	isSubagent   bool

	draft            *string
	subagentList     []subagents.Subagent
	updates          []string
	turnRunning      bool
	canSteer         bool
	reply            string
	replyEnded       bool
	history          []protocol.MainMessage
	pageReady        bool
	sessionID        string
	canResumeSession bool
	hasConversation  bool
	pendingResumeID  *string
	currentEffort    *string
	readyUpdate      *updater.ReadyUpdate
	firstAgentID     string
	currentAgentID   string
	quitting         bool

	// What the subagent manager and the agent's permission handler ask for from their own
	// goroutines, kept where they can read it without mu.
	shared struct {
		agentID, sessionID atomic.Value
		currentModel, mode atomic.Pointer[string]
	}
}

// tasks is a queue of calls made in order, each with the chat's lock held.
type tasks struct {
	mu      sync.Mutex
	waiting []func()
	more    chan struct{}
}

func (c *chat) post(task func()) {
	c.events.mu.Lock()
	c.events.waiting = append(c.events.waiting, task)
	c.events.mu.Unlock()
	select {
	case c.events.more <- struct{}{}:
	default:
	}
}

func (c *chat) drain() {
	for range c.events.more {
		for {
			c.events.mu.Lock()
			waiting := c.events.waiting
			c.events.waiting = nil
			c.events.mu.Unlock()
			if len(waiting) == 0 {
				break
			}
			for _, task := range waiting {
				c.do(task)
			}
		}
	}
}

// do runs a call as the chat's one thread.
func (c *chat) do(call func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	call()
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (c *chat) setAgentID(id string) {
	c.currentAgentID = id
	c.shared.agentID.Store(id)
}

func (c *chat) setSessionID(id string) {
	c.sessionID = id
	c.shared.sessionID.Store(id)
}

// RunChat is the chat: one run of src/main/main.ts. It returns the process's exit status once
// the page is closed.
func RunChat(ctx context.Context, session launcher.ChatSession, terminal *terminal) int {
	c := &chat{ctx: ctx, session: session, flags: session.Flags, cwd: session.Cwd, rex: rex.FromEnv()}
	c.events.more = make(chan struct{}, 1)
	c.shared.agentID.Store("")
	c.shared.sessionID.Store("")
	resumeToken := agent.TakeResumeToken(nil)
	c.write = terminalWriter()
	c.claude = findClaudeAdapter(session.NodePath)
	c.connectors = c.claude.connectors(agent.ConnectorOptions{
		Notify: func(state protocol.ConnectorState) {
			c.post(func() {
				if c.pageReady && !c.quitting {
					page.Send(c.page, protocol.MainConnectors{State: state})
				}
			})
		},
		Verify: func(release agent.Release) error {
			prepared, err := agent.PrepareLaunch(release, c.claude.install, installer{}, func(string) {}, "")
			if err != nil {
				return err
			}
			return agent.VerifyLaunch(prepared.Launch, agentEnv())
		},
	})

	// A subagent on another machine is told where the chat that started it listens, and which
	// folder to work in: the one that chat is in, by its path under the home folder.
	if c.flags.ParentSocket != nil && *c.flags.ParentSocket != "" {
		c.parentSocket = chatsocket.ExpandHome(*c.flags.ParentSocket)
	}
	c.isSubagent = c.flags.ResultFile != nil || c.parentSocket != ""
	folderMissing := ""
	if c.flags.Folder != nil {
		folder := *c.flags.Folder
		if !filepath.IsAbs(folder) {
			folder = filepath.Join(paths.Home(), folder)
		}
		folder = filepath.Clean(folder)
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			folderMissing = folder
		} else if os.Chdir(folder) == nil {
			if cwd, err := os.Getwd(); err == nil {
				c.cwd = cwd
			}
		}
	}

	c.draft = rex.TakeDraftFile(text(c.flags.DraftFile))
	firstPrompt := rex.TakeDraftFile(text(c.flags.PromptFile))
	if folderMissing != "" {
		firstPrompt = nil
		if c.rex.Block != "" {
			// There is nowhere to work: say so here and to the chat that asked, and stop.
			name, _ := os.Hostname()
			reason := folderMissing + " does not exist on " + name
			c.write(reason + ".\r\n")
			c.tellParent(chatsocket.Message{Type: chatsocket.SubagentFailed, From: c.rex.Block, Reason: reason})
			return 1
		}
	}

	c.pendingResumeID = c.flags.Resume
	c.store = agent.NewSessionStore(agent.SessionsFile(), nil)
	c.settings = agent.LoadSettings(agent.SettingsFile())

	requested := c.settings.Agent
	if c.flags.Resume != nil {
		if stored, known := c.store.Get(*c.flags.Resume); known && stored.Agent != nil {
			requested = *stored.Agent
		}
	}
	if c.flags.Agent != nil {
		requested = *c.flags.Agent
	}
	c.firstAgentID = agent.ResolveAgentID(requested)
	c.setAgentID(c.firstAgentID)

	opened, err := page.Open(page.Options{
		Name:     "Claudesaurus",
		HTML:     filepath.Join("ui", "index.html"),
		Terminal: terminal.take(),
		Cells:    session.Cells,
		Render:   session.Render,
		DebugDir: session.DebugDir,
		Rex:      c.rex,
	})
	if err != nil {
		os.Stderr.WriteString("claudesaurus: " + err.Error() + "\n")
		return 1
	}
	c.page = opened

	clock := agent.SerialClock(&c.mu)
	c.workflows = agent.NewWorkflowRuns(c.emit, clock)
	c.background = agent.NewBackgroundWork(agent.BackgroundOptions{
		Emit: c.emit,
		Wake: c.queueUpdate,
		HoldChanged: func() {
			c.status.Hold(c.background.Held())
			if c.autoClose != nil {
				c.autoClose.Consider()
			}
		},
		Clock: clock,
	})
	if c.isSubagent {
		c.autoClose = agent.NewAutoClose(func() bool {
			if !c.canResumeSession || len(c.updates) > 0 || c.background.Held() != nil {
				return true
			}
			for _, subagent := range c.subagentList {
				if subagent.IsLive() {
					return true
				}
			}
			return false
		}, func() { c.quit(true) }, clock)
	}

	c.subagents = subagents.New(subagents.Options{
		Cwd:          c.cwd,
		Rex:          c.rex,
		Registry:     registry{},
		StatusApp:    agent.StatusApp,
		DefaultAgent: func() string { return c.shared.agentID.Load().(string) },
		CurrentModel: func() *string { return c.shared.currentModel.Load() },
		ChatSocket: func() string {
			path, _ := c.socket.Path()
			return path
		},
		Hosts: &hosts.Preparer{OwnVersion: session.Version},
		ModeCeiling: func() *int {
			mode := c.shared.mode.Load()
			if mode == nil {
				return nil
			}
			rank := agent.ModeRank(*mode)
			return &rank
		},
		ChatTitle: func() *string {
			sessionID := c.shared.sessionID.Load().(string)
			if sessionID == "" {
				return nil
			}
			stored, _ := c.store.Get(sessionID)
			return stored.Title
		},
		Theme: func() rex.Theme { return agent.RexTheme(c.page.Theme()) },
		// The manager's news comes from its own goroutines, and from inside calls the chat
		// makes with its lock held, so it waits its turn.
		OnChange: func(list []subagents.Subagent) {
			c.post(func() {
				c.subagentList = list
				if c.sessionID != "" {
					subagents.Save(c.sessionID, list)
				}
				c.emit(protocol.MainSubagents{Subagents: infos(list)})
				if c.autoClose != nil {
					c.autoClose.Consider()
				}
			})
		},
		OnFinished: func(message string) { c.post(func() { c.queueUpdate(message) }) },
	})

	listenAt := ""
	if c.flags.ChatSocket != nil && *c.flags.ChatSocket != "" {
		listenAt = chatsocket.ExpandHome(*c.flags.ChatSocket)
	}
	c.socket = chatsocket.NewAt(c.subagents.Handler(subagents.Chat{
		Celebrate: func(pullRequest *int64) {
			var number *int
			if pullRequest != nil {
				number = protocol.Ptr(int(*pullRequest))
			}
			c.do(func() { c.emit(protocol.MainCelebrate{PR: number}) })
		},
		WaitForBackground: func(ids []string, waiting bool) (answer string, err error) {
			c.do(func() { answer = c.background.WaitFor(ids, waiting) })
			return answer, nil
		},
		ParentBlock:  text(c.flags.ParentBlock),
		ParentSocket: c.parentSocket,
		Asked: func() {
			c.do(func() {
				if c.autoClose != nil {
					c.autoClose.Asked()
				}
			})
		},
		ParentMessage: func(wrapped string) {
			c.do(func() {
				if c.autoClose != nil {
					c.autoClose.Answered()
				}
				c.queueUpdate(wrapped)
			})
		},
		Draft: func(text string) { c.do(func() { c.takeDraft(text) }) },
	}), listenAt)
	if path, err := c.socket.Path(); err == nil {
		c.socketPath = path
		if c.rex.Block != "" {
			chatsocket.Publish(c.rex.Block, path)
		}
	}

	c.status = agent.NewStatusReporter(c.write, nil)
	token := resumeToken
	if session.Replay != "" {
		token = ""
	}
	c.resume = agent.NewResumeReporter(agent.ResumeOptions{
		Write:   c.write,
		Token:   token,
		Pid:     agent.OwnerPid(nil),
		Command: agent.ResumeCommand(nil),
		Cwd:     c.cwd,
	})
	continued := make(chan os.Signal, 1)
	signal.Notify(continued, syscall.SIGCONT)
	defer signal.Stop(continued)
	go func() {
		for range continued {
			c.do(c.resume.Rereport)
		}
	}()

	if session.DebugDir != "" {
		c.debug, _ = agent.StartDebugCapture(session.DebugDir)
	}
	c.page.SetDrawing(c.settings.Drawing)

	go c.drain()
	c.do(func() {
		if session.Replay != "" {
			replay := agent.NewReplayAgent(session.Replay, c.emitter())
			c.agent = replay
			go replay.Start()
		} else {
			var resumeTarget *agent.ResumeTarget
			if c.flags.Resume != nil {
				resumeTarget = &agent.ResumeTarget{SessionID: *c.flags.Resume}
			} else if c.flags.Continue {
				resumeTarget = agent.LatestSession()
			}
			startup := []agent.StartupSetting{}
			for _, setting := range []struct {
				name  string
				value *string
			}{{"model", c.flags.Model}, {"effort", c.flags.Effort}, {"mode", c.flags.Mode}} {
				if setting.value != nil {
					startup = append(startup, agent.StartupSetting{Name: setting.name, Value: *setting.value})
				}
			}
			c.agent = c.startAgent(c.firstAgentID, resumeTarget, startup, firstPrompt)
		}
		if session.StartUpdater != nil {
			c.updater = session.StartUpdater(func(update updater.ReadyUpdate) {
				c.do(func() {
					c.readyUpdate = &update
					c.note("updateReady", update)
					if c.pageReady {
						page.Send(c.page, protocol.MainUpdateReady{Version: update.Version})
					}
				})
			})
		}
	})

	ipc := pr.NewIPC(pr.IPCOptions{
		Cwd:   c.cwd,
		Theme: func() any { return themeOrNil(c.page.Theme()) },
		SendDraft: func(_ context.Context, text string) bool {
			c.do(func() { c.takeDraft(text) })
			return true
		},
		OnCopy:    c.page.SetClipboard,
		OnQuit:    func() { c.do(func() { c.quit(true) }) },
		Panes:     panes{c.rex},
		Worktrees: pool{c.rex},
	})
	c.page.Run(ctx, page.Handler{
		Receive: func(channel string, args []json.RawMessage) {
			switch channel {
			case page.ChannelUI:
				if message, err := page.UiMessage(args); err == nil {
					c.do(func() { c.fromPage(message) })
				}
			case page.ChannelPR:
				if len(args) > 0 {
					ipc.Send(true, operation(args), args[1:]...)
				}
			}
		},
		Invoke: func(ctx context.Context, channel string, args []json.RawMessage) (any, error) {
			if channel != page.ChannelPR || len(args) == 0 {
				return nil, errors.New("This window takes no such requests.")
			}
			return ipc.Invoke(ctx, true, operation(args), args[1:]...)
		},
		Quit:   func() { c.do(func() { c.quit(true) }) },
		Resize: func(size page.Size) { c.do(func() { c.note("resize", size) }) },
		Theme:  func(theme agent.TerminalTheme) { c.subagents.Retheme(theme) },
		Focus: func(focused bool) {
			c.do(func() {
				c.note("focus", focused)
				c.status.Focus(focused)
				if c.autoClose != nil {
					c.autoClose.Focus(focused)
				}
			})
		},
		Reloaded: func() { c.do(func() { c.pageReady = false }) },
		Note:     func(label string, value any) { c.do(func() { c.note(label, value) }) },
	})
	// The page is closed. Whatever closed it without going through quit (the context ending)
	// still has to leave the pane clean.
	c.do(func() { c.quit(true) })
	return 0
}

// operation is the first argument of a view's request: what it asks for.
func operation(args []json.RawMessage) string {
	name, _ := protocol.AsString(args[0])
	return name
}

func infos(list []subagents.Subagent) []protocol.SubagentInfo {
	shown := make([]protocol.SubagentInfo, len(list))
	for i, subagent := range list {
		shown[i] = subagents.InfoOf(subagent)
	}
	return shown
}

func (c *chat) note(label string, value any) {
	if c.debug != nil {
		c.debug.Note(label, value)
	}
}

// takeDraft puts text in the composer: now, or when the page is ready for it.
func (c *chat) takeDraft(text string) {
	if c.pageReady {
		page.Send(c.page, protocol.MainDraft{Text: text})
	} else {
		c.draft = &text
	}
}

func (c *chat) canDeliver() bool {
	return !c.turnRunning || (c.canSteer && !c.background.InSelfTurn())
}

// queueUpdate takes a message for the agent that is not the user's: about a subagent, a
// background command, or from the agent that started this one.
func (c *chat) queueUpdate(text string) {
	c.updates = append(c.updates, text)
	if c.canDeliver() {
		c.deliverUpdates()
	}
}

func (c *chat) deliverUpdates() {
	if len(c.updates) == 0 || c.sessionID == "" {
		return
	}
	text := strings.Join(c.updates, "\n\n")
	c.updates = nil
	c.emit(protocol.MainUserMessage{Text: text, Images: []protocol.PromptImage{}})
	if c.turnRunning {
		go c.agent.Steer(text, nil)
	} else {
		c.background.PromptStarting()
		c.prompt(text, nil)
	}
}

// prompt sends a prompt without waiting for its turn, behind the prompts sent before it.
func (c *chat) prompt(text string, images []protocol.PromptImage) {
	if run := c.agent.Reserve(text, images); run != nil {
		go run()
	}
}

func (c *chat) rememberModel(options []protocol.SessionConfigOption) {
	for _, option := range options {
		if option.CategoryText() == "thought_level" {
			if option.Type == protocol.ConfigSelect {
				c.currentEffort = protocol.Ptr(option.CurrentValue.Text)
			}
			break
		}
	}
	for _, option := range options {
		if option.ID == "model" || option.CategoryText() == "model" {
			if option.Type == protocol.ConfigSelect {
				c.shared.currentModel.Store(protocol.Ptr(option.CurrentValue.Text))
			}
			break
		}
	}
	if mode := agent.ModeOption(options); mode != nil {
		c.shared.mode.Store(protocol.Ptr(mode.CurrentValue.Text))
	}
}

// tellParent sends a message to the chat that started this one on another machine, over the
// socket Rex forwards. A subagent on the same machine has no such socket, and nothing to tell:
// its parent reads its files.
func (c *chat) tellParent(message chatsocket.Message) {
	if c.parentSocket != "" {
		chatsocket.Send(c.parentSocket, message)
	}
}

// recordReply keeps a subagent's last reply for the chat that started it: the text after the
// turn's last tool call. It goes in the result file, and to a parent on another machine over
// its socket.
func (c *chat) recordReply(message protocol.MainMessage) {
	if !c.isSubagent {
		return
	}
	switch message := message.(type) {
	case protocol.MainTurnStarted:
		c.reply, c.replyEnded = "", false
	case protocol.MainUpdate:
		switch message.Update.SessionUpdate {
		case "tool_call":
			c.replyEnded = true
		case "agent_message_chunk":
			chunk, isText := message.Update.ChunkText()
			if !isText {
				return
			}
			if c.replyEnded && jsfmt.Trim(chunk) != "" {
				c.reply, c.replyEnded = "", false
			}
			c.reply += chunk
		}
	case protocol.MainTurnEnded:
		var sessionID *string
		if c.canResumeSession && message.SessionID != "" {
			sessionID = &message.SessionID
		}
		if c.rex.Block != "" {
			told := chatsocket.Message{Type: chatsocket.SubagentReply, From: c.rex.Block, Reply: c.reply, SessionID: sessionID}
			go c.tellParent(told)
		}
		if c.flags.ResultFile == nil {
			return
		}
		file := *c.flags.ResultFile
		if os.WriteFile(file, []byte(c.reply), 0o666) == nil && sessionID != nil {
			os.WriteFile(subagents.SessionFile(file), []byte(*sessionID), 0o666)
		}
	}
}

// jsTime is Date.parse(text) || 0 for the forms agents write a session's time in.
func jsTime(text *string) int64 {
	if text == nil {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02"} {
		if parsed, err := time.Parse(layout, *text); err == nil {
			return parsed.UnixMilli()
		}
	}
	return 0
}

// describeSessions gives past sessions the titles the chat remembers for them, and the times of
// those the agent gave none, newest first.
func (c *chat) describeSessions(sessions []protocol.PastSession) []protocol.PastSession {
	described := make([]protocol.PastSession, len(sessions))
	for i, past := range sessions {
		stored, known := c.store.Get(past.SessionID)
		if known && stored.Title != nil && *stored.Title != "" {
			past.Title = stored.Title
		}
		if past.UpdatedAt == nil && known {
			past.UpdatedAt = protocol.Ptr(time.UnixMilli(int64(stored.UpdatedAt)).UTC().Format("2006-01-02T15:04:05.000Z"))
		}
		described[i] = past
	}
	sort.SliceStable(described, func(a, b int) bool {
		return jsTime(described[a].UpdatedAt) > jsTime(described[b].UpdatedAt)
	})
	return described
}

func (c *chat) rememberSession(text *string) {
	if c.sessionID == "" {
		return
	}
	c.store.Update(c.sessionID, agent.SessionChange{Agent: &c.currentAgentID})
	if text == nil || *text == "" {
		return
	}
	if stored, _ := c.store.Get(c.sessionID); stored.Title == nil || *stored.Title == "" {
		title := jsfmt.Clip(jsfmt.Trim(jsfmt.CollapseSpace(*text)), 80)
		c.store.Update(c.sessionID, agent.SessionChange{Title: &title})
		c.subagents.Retitle()
	}
}

func (c *chat) reportResume() {
	state := agent.ResumeState{Kind: "chat", AgentID: c.currentAgentID, SessionID: c.pendingResumeID}
	if c.canResumeSession && c.hasConversation && c.sessionID != "" {
		state.SessionID = &c.sessionID
	}
	if state.SessionID == nil && c.currentAgentID == c.firstAgentID {
		state.Model, state.Effort, state.Mode = text(c.flags.Model), text(c.flags.Effort), text(c.flags.Mode)
	}
	c.resume.Update(state)
}

// emit takes a message on its way to the page: it records it, lets everything that follows the
// conversation see it, and sends it on once the page is ready.
func (c *chat) emit(message protocol.MainMessage) {
	if c.quitting {
		// The pane's status is cleared and its page closed: nothing is left to tell.
		return
	}
	if sessions, ok := message.(protocol.MainSessions); ok {
		message = protocol.MainSessions{Sessions: c.describeSessions(sessions.Sessions)}
	}
	if c.debug != nil {
		c.debug.Record(message)
	}
	c.recordReply(message)
	c.status.Observe(message)

	switch message := message.(type) {
	case protocol.MainConnecting:
		c.shared.currentModel.Store(nil)
		c.shared.mode.Store(nil)
		c.currentEffort = nil
		c.history = nil
		c.setAgentID(message.Agent.ID)
		c.setSessionID("")
		c.canResumeSession, c.hasConversation = false, false
		c.reportResume()
	case protocol.MainSession:
		c.pendingResumeID = nil
		c.setSessionID(message.Session.SessionID)
		c.setAgentID(message.Session.Agent.ID)
		c.canResumeSession = message.Session.Features.Resume
		c.hasConversation = message.Session.LoadingHistory
		kept := c.history[:0:0]
		for _, earlier := range c.history {
			if earlier.MessageType() == "account" {
				kept = append(kept, earlier)
			}
		}
		c.history = kept
		c.page.SetTitle("Claudesaurus")
		if c.hasConversation {
			c.rememberSession(nil)
		}
		c.reportResume()
	case protocol.MainUserMessage:
		c.hasConversation = true
		c.rememberSession(&message.Text)
		c.reportResume()
	case protocol.MainUpdate:
		update := message.Update
		if !c.hasConversation && (update.SessionUpdate == "user_message_chunk" || update.SessionUpdate == "agent_message_chunk") {
			c.hasConversation = true
			c.reportResume()
		}
		if update.SessionUpdate == "session_info_update" && update.Title != nil && *update.Title != "" {
			c.page.SetTitle("Claudesaurus · " + *update.Title)
			if c.sessionID != "" {
				c.store.Update(c.sessionID, agent.SessionChange{Title: update.Title})
			}
			c.subagents.Retitle()
		}
		if update.SessionUpdate == "usage_update" && c.sessionID != "" && update.Used != nil && update.Size != nil {
			c.store.Update(c.sessionID, agent.SessionChange{Used: update.Used, Size: update.Size})
		}
	}

	if !transient[message.MessageType()] {
		c.history = append(c.history, message)
	}
	c.background.Observe(message)
	c.workflows.Observe(message)
	if c.pageReady {
		page.Send(c.page, message)
	}

	switch message := message.(type) {
	case protocol.MainSession:
		c.canSteer = message.Session.Features.Steer
		c.turnRunning = false
		c.updates = nil
		c.subagents.Restore(subagents.Load(message.Session.SessionID))
		c.rememberModel(message.Session.ConfigOptions)
	case protocol.MainConfigOptions:
		c.rememberModel(message.ConfigOptions)
	case protocol.MainUpdate:
		switch message.Update.SessionUpdate {
		case "config_option_update", "current_mode_update":
			raw, err := protocol.Marshal(message.Update)
			if err != nil {
				break
			}
			if message.Update.SessionUpdate == "config_option_update" {
				c.rememberModel(protocol.DecodeConfigOptions(protocol.Field(raw, "configOptions")))
			} else if mode, ok := protocol.AsString(protocol.Field(raw, "currentModeId")); ok {
				c.shared.mode.Store(&mode)
			}
		}
	case protocol.MainTurnStarted:
		c.turnRunning = true
		if c.autoClose != nil {
			c.autoClose.TurnStarted()
		}
		c.subagents.TurnStarted()
	case protocol.MainTurnEnded:
		c.turnRunning = false
		if message.StopReason != protocol.StopCancelled {
			c.deliverUpdates()
		}
		if !c.turnRunning && c.autoClose != nil {
			c.autoClose.TurnEnded(message.StopReason)
		}
	case protocol.MainHistoryLoaded:
		if c.autoClose != nil {
			c.autoClose.HistoryLoaded()
		}
		if c.sessionID == "" {
			break
		}
		if stored, _ := c.store.Get(c.sessionID); stored.Used != nil && stored.Size != nil {
			usage, _ := protocol.Marshal(protocol.Object{
				{Key: "sessionUpdate", Value: "usage_update"},
				{Key: "used", Value: *stored.Used},
				{Key: "size", Value: *stored.Size},
			})
			if update, err := protocol.ParseSessionUpdate(string(usage)); err == nil {
				c.emit(protocol.MainUpdate{Update: update})
			}
		}
	}
}

// emitter is the way in for an agent's messages. The agent emits them with its own lock held,
// so they wait their turn; those of an agent that has been replaced since are dropped.
func (c *chat) emitter() func(message protocol.MainMessage) {
	c.generation++
	generation := c.generation
	return func(message protocol.MainMessage) {
		c.post(func() {
			if generation == c.generation {
				c.emit(message)
			}
		})
	}
}

// agentEnv is the environment an agent is started in: this process's, without what is the
// terminal's or this app's own.
func agentEnv() []string {
	env := []string{}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		keep := name != agent.Osc7577TokenEnv && name != agent.ThemeEnv
		for _, prefix := range runtimeEnvPrefixes {
			keep = keep && !strings.HasPrefix(name, prefix)
		}
		if keep {
			env = append(env, entry)
		}
	}
	return env
}

// startAgent starts an agent and its first session. The caller holds the lock.
func (c *chat) startAgent(agentID string, target *agent.ResumeTarget, startup []agent.StartupSetting, prompt *string) agent.Agent {
	// The release the agent was started from, until the connectors are told it connected.
	var release atomic.Pointer[agent.Release]
	emit := c.emitter()
	guide := agent.SystemPromptAppend
	if c.isSubagent {
		guide += "\n\n" + agent.SubagentPromptAppend
	}
	started := agent.NewSession(agent.Options{
		Cwd:   c.cwd,
		Env:   agentEnv(),
		Agent: protocol.AgentIdentity{ID: agentID, Name: agent.AgentName(agentID, nil)},
		Prepare: func(report func(detail string)) (agent.Prepared, error) {
			resolved, err := c.connectors.Resolve(agentID)
			if err != nil {
				return agent.Prepared{}, err
			}
			release.Store(&resolved)
			return agent.PrepareLaunch(resolved, c.claude.install, installer{}, report, "")
		},
		StartupConfig:      startup,
		DefaultMode:        c.settings.Mode,
		Resume:             target,
		SystemPromptAppend: guide,
		McpServers:         []acp.McpServer{c.mcpServer()},
		FirstPrompt:        prompt,
		ModeCeiling:        c.flags.ModeCeiling,
		ApprovesEverything: func() bool {
			return agent.ApprovesEverything(agentID, text(c.shared.mode.Load()))
		},
		OpenTerminal: func(command agent.LaunchCommand, label string) (<-chan bool, bool) {
			if c.rex.Block == "" {
				return nil, false
			}
			finished := make(chan bool, 1)
			go func() {
				succeeded, _ := c.rex.OpenPane(c.ctx, rexLaunch(command), c.cwd, label)
				finished <- succeeded
			}()
			return finished, true
		},
		// Called with the agent's lock held: the link is opened without it.
		OpenInBrowser: func(url string) { go c.openInBrowser(url) },
		Emit: func(message protocol.MainMessage) {
			switch message.(type) {
			case protocol.MainSession, protocol.MainAuth:
				// It answered: what it was started from is a release that works.
				if connected := release.Swap(nil); connected != nil {
					go c.connectors.Connected(*connected)
				}
			}
			emit(message)
		},
	})
	go started.Start()
	return started
}

func rexLaunch(command agent.LaunchCommand) rex.Launch {
	launch := rex.Launch{Command: command.Command, Args: command.Args}
	for _, variable := range command.Env {
		launch.Env = append(launch.Env, rex.EnvVar{Name: variable.Name, Value: variable.Value})
	}
	return launch
}

// mcpServer is the chat's own MCP server as the agent is to start it: this program again, told
// by EntryEnv to be the server (see Apps), with the chat's socket to reach it by.
func (c *chat) mcpServer() acp.McpServer {
	program, err := os.Executable()
	if err != nil {
		program = os.Args[0]
	}
	config := mcp.Config(program, []string{}, c.socketPath, c.flags.ParentBlock != nil)
	server := acp.McpServer{Name: config.Name, Command: config.Command, Args: config.Args}
	server.Env = append(server.Env, acp.EnvVariable{Name: launcher.EntryEnv, Value: mcpEntry})
	for _, variable := range config.Env {
		server.Env = append(server.Env, acp.EnvVariable{Name: variable.Name, Value: variable.Value})
	}
	return server
}

// updateConnector installs the update of an agent's connector, and then moves this chat to it
// when that is the agent it runs and nothing would be lost: otherwise it says what is left to
// do. It is called without the lock.
func (c *chat) updateConnector(id string) {
	var previous agent.Agent
	var session string
	c.do(func() { previous, session = c.agent, c.sessionID })
	if !c.connectors.Update(id) {
		return
	}
	c.do(func() {
		if c.quitting {
			return
		}
		if id != c.currentAgentID || previous != c.agent || session != c.sessionID {
			page.Send(c.page, protocol.MainToast{Text: agent.AgentName(id, nil) + " updated"})
			return
		}
		busy := c.turnRunning || c.background.Held() != nil || len(c.updates) > 0
		for _, command := range c.background.List() {
			busy = busy || command.EndedAt == nil
		}
		for _, subagent := range c.subagentList {
			busy = busy || subagent.IsLive()
		}
		if busy {
			page.Send(c.page, protocol.MainToast{Text: "Update installed. Reconnect when the chat is idle."})
			return
		}
		if c.hasConversation && !c.canResumeSession {
			page.Send(c.page, protocol.MainToast{Text: "Update installed for the next chat."})
			return
		}
		if c.hasConversation && session != "" {
			c.reconnect(&session)
		} else {
			c.reconnect(nil)
		}
	})
}

// reconnect starts the agent again, with the model, effort and mode it had, and the session
// given if there is one. The caller holds the lock.
func (c *chat) reconnect(resumeID *string) {
	startup := []agent.StartupSetting{}
	for _, setting := range []struct {
		name  string
		value *string
	}{{"model", c.shared.currentModel.Load()}, {"effort", c.currentEffort}, {"mode", c.shared.mode.Load()}} {
		if setting.value != nil && *setting.value != "" {
			startup = append(startup, agent.StartupSetting{Name: setting.name, Value: *setting.value})
		}
	}
	c.pendingResumeID = resumeID
	c.agent.Dispose()
	var target *agent.ResumeTarget
	if resumeID != nil && *resumeID != "" {
		target = &agent.ResumeTarget{SessionID: *resumeID}
	}
	c.agent = c.startAgent(c.currentAgentID, target, startup, nil)
}

// quit closes the chat. The caller holds the lock. clearResume is false for a restart, which
// wants the terminal to remember the pane.
func (c *chat) quit(clearResume bool) {
	if c.quitting {
		return
	}
	c.quitting = true
	c.connectors.Stop()
	if c.updater != nil {
		c.updater.Stop()
	}
	if c.rex.Block != "" && c.socketPath != "" {
		chatsocket.Unpublish(c.rex.Block, c.socketPath)
	}
	c.socket.Close()
	c.subagents.Dispose()
	c.workflows.Dispose()
	c.background.Dispose()
	c.store.Flush()
	c.status.Clear()
	if clearResume {
		c.resume.Clear()
	}
	// Bumping the generation drops whatever the agent still had on its way.
	c.generation++
	if c.agent != nil {
		c.agent.Dispose()
	}
	c.page.Stop()
}

func (c *chat) restart() {
	var sessionID *string
	if c.canResumeSession && c.hasConversation && c.sessionID != "" {
		sessionID = &c.sessionID
	}
	if err := c.session.Restart(sessionID, c.currentAgentID, c.readyUpdate); err != nil {
		message := err.Error()
		if !errors.Is(err, launcher.ErrNoRestartFile) {
			message = "Could not restart: " + message
		}
		c.emit(protocol.MainError{Message: message, Fatal: false})
		return
	}
	c.quit(false)
}

// openInBrowser opens a link on the computer the user sits at, through Rex, and failing that
// leaves it on the clipboard and says so.
func (c *chat) openInBrowser(url string) {
	if c.rex.Block != "" {
		err := c.rex.OpenInClient(c.ctx, url)
		if err == nil {
			return
		}
		c.do(func() { c.note("openInRexClient", err.Error()) })
	}
	c.page.SetClipboard(url)
	page.Send(c.page, protocol.MainToast{Text: "Link copied: open it in your browser"})
}

// fromPage takes a message from the page. The caller holds the lock.
func (c *chat) fromPage(message protocol.UiMessage) {
	if c.quitting {
		return
	}
	switch message := message.(type) {
	case protocol.UiReady:
		c.pageReady = true
		page.Send(c.page, protocol.MainConnectors{State: c.connectors.State()})
		if c.readyUpdate != nil {
			page.Send(c.page, protocol.MainUpdateReady{Version: c.readyUpdate.Version})
		}
		if c.draft != nil {
			page.Send(c.page, protocol.MainDraft{Text: *c.draft})
			c.draft = nil
		}
		for _, earlier := range c.history {
			page.Send(c.page, earlier)
		}
		page.Send(c.page, protocol.MainSubagents{Subagents: infos(c.subagentList)})
		commands := []protocol.BackgroundCommand{}
		for _, command := range c.background.List() {
			commands = append(commands, agent.BackgroundInfo(command))
		}
		page.Send(c.page, protocol.MainBackground{Commands: commands})
	case protocol.UiPrompt:
		c.userWrote(message.Text, message.Images, true)
	case protocol.UiSteer:
		c.userWrote(message.Text, message.Images, false)
	case protocol.UiCancel:
		c.subagents.StopThisTurn()
		c.background.Cancel()
		c.agent.Cancel()
	case protocol.UiPermission:
		c.agent.ResolvePermission(message.RequestID, message.OptionID)
	case protocol.UiAnswer:
		c.agent.AnswerQuestion(message.RequestID, message.Answer)
	case protocol.UiSetConfig:
		go c.agent.SetConfig(message.ConfigID, message.Value)
	case protocol.UiNewSession:
		if c.connectors.NeedsReconnect(c.currentAgentID) {
			c.reconnect(nil)
		} else {
			go c.agent.NewSession()
		}
	case protocol.UiListSessions:
		go c.agent.ListSessions()
	case protocol.UiResume:
		if c.connectors.NeedsReconnect(c.currentAgentID) {
			c.reconnect(&message.SessionID)
		} else {
			go c.agent.Resume(message.SessionID)
		}
	case protocol.UiCheckConnectors:
		go c.connectors.Check()
	case protocol.UiUpdateConnector:
		go c.updateConnector(message.AgentID)
	case protocol.UiListAgents:
		version := c.claude.install.Version
		go func() {
			choices := agent.AgentChoices(version)
			c.do(func() { c.emit(protocol.MainAgents{Agents: choices}) })
		}()
	case protocol.UiListProjects:
		if c.currentAgentID != agent.ClaudeID {
			break
		}
		go func() {
			listed := listProjects(c.ctx, &projects.Client{}, projects.ClaudeIconFontURL)
			c.do(func() { c.emit(listed) })
		}()
	case protocol.UiOpenProject:
		if c.currentAgentID != agent.ClaudeID {
			break
		}
		project, theme := message.ProjectID, agent.RexTheme(c.page.Theme())
		go func() {
			if _, err := c.rex.OpenProjectsPane(c.ctx, c.cwd, project, theme); err != nil {
				page.Send(c.page, protocol.MainToast{Text: err.Error()})
			}
		}()
	case protocol.UiSwitchAgent:
		c.agent.Dispose()
		c.pendingResumeID = nil
		c.setAgentID(message.AgentID)
		c.settings.Agent = message.AgentID
		agent.SaveSettings(c.settings, agent.SettingsFile())
		c.agent = c.startAgent(message.AgentID, nil, nil, nil)
	case protocol.UiAuthenticate:
		go c.agent.Authenticate(message.MethodID)
	case protocol.UiRetryAuth:
		go c.agent.RetryAuth()
	case protocol.UiSetDrawing:
		c.settings.Drawing = message.Drawing
		agent.SaveSettings(c.settings, agent.SettingsFile())
		c.page.SetDrawing(c.settings.Drawing)
	case protocol.UiCopy:
		c.page.SetClipboard(message.Text)
	case protocol.UiOpenLink:
		c.page.SetClipboard(message.URL)
		page.Send(c.page, protocol.MainToast{Text: "Link copied"})
	case protocol.UiFocusSubagent:
		go c.subagents.Focus(message.ID)
	case protocol.UiLooked:
		if c.autoClose != nil {
			c.autoClose.Looked()
		}
	case protocol.UiRestart:
		c.restart()
	case protocol.UiQuit:
		c.quit(true)
	}
}

// userWrote sends what the user wrote to the agent: as a turn of its own, or into the turn that
// is running.
func (c *chat) userWrote(text string, images []protocol.PromptImage, asPrompt bool) {
	if c.autoClose != nil {
		c.autoClose.UserWrote()
	}
	if images == nil {
		images = []protocol.PromptImage{}
	}
	c.emit(protocol.MainUserMessage{Text: text, Images: images})
	if asPrompt || c.background.InSelfTurn() {
		c.background.PromptStarting()
		c.prompt(text, images)
	} else {
		go c.agent.Steer(text, images)
	}
}
