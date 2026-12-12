package subagents

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/worktree"
)

// Registry is what the manager needs to know about agents: the agent package's registry, which
// internal/app hands it.
type Registry interface {
	// ResolveAgentID turns the name a caller gave an agent (claude, codex, …) into its id.
	ResolveAgentID(name string) string
	// IsSupported reports whether Claudesaurus can run the agent.
	IsSupported(id string) bool
	// UnsupportedAgent is the refusal for an agent that IsSupported turns down.
	UnsupportedAgent(id string) string
	// AgentName is the agent's display name, without consulting the ACP registry.
	AgentName(id string) string
}

// Request is a subagent to start.
type Request struct {
	// Agent is the agent to run, nil or "" for the chat's own.
	Agent *string
	Title string
	Task  string
	// Model is the model to start it with, nil for the default.
	Model *string
	// Isolation is "shared" or "worktree".
	Isolation string
}

// Options is what a chat gives its Manager. Every function is called from any goroutine.
type Options struct {
	// Cwd is the chat's folder.
	Cwd string
	// Rex makes the rex calls. Its Block is the chat's own pane.
	Rex      *rex.Client
	Registry Registry
	// StatusApp names the app an agent reports its status as (statusApp of status.ts).
	StatusApp func(agentID string) string
	// DefaultAgent is the id of the chat's own agent.
	DefaultAgent func() string
	// CurrentModel is the model the chat runs, nil if unknown.
	CurrentModel func() *string
	// ModeCeiling is the rank of the chat's permission mode, which its subagents may not
	// exceed, nil if unknown.
	ModeCeiling func() *int
	// ChatTitle is the title of the chat's session, nil while it has none.
	ChatTitle func() *string
	// Theme is the chat's terminal theme; it may be nil, and may return nil for no theme.
	Theme func() rex.Theme
	// OnChange is told the whole list after every change, in the order of the changes.
	OnChange func(subagents []Subagent)
	// OnFinished is given a message for the chat's agent about subagents that finished,
	// asked or wait on a prompt.
	OnFinished func(message string)

	// SocketOf finds the chat socket of a pane; chatsocket.SocketOf unless set.
	SocketOf func(block string) string
	// Send sends to a chat socket; chatsocket.Send unless set.
	Send func(socketPath string, message chatsocket.Message) (*string, error)
}

type delays struct {
	wake, reconcile, restart, tidy time.Duration
}

var turnOver = map[string]bool{"idle": true, "done": true, "error": true}

// Manager runs the subagents of one chat.
type Manager struct {
	options Options
	delays  delays
	ctx     context.Context

	mu         sync.Mutex
	subagents  []Subagent
	watching   bool
	watcher    io.Closer
	rexSession string
	opening    int
	disposed   bool
	gone       map[string]bool
	noticed    []string
	wakeTimer  *time.Timer
	reconcile  chan struct{}
	thisTurn   []string
	stopping   map[string]bool
	reopening  map[string]bool
	pending    [][]Subagent
	delivering bool
}

// New makes the manager of a chat's subagents.
func New(options Options) *Manager {
	if options.SocketOf == nil {
		options.SocketOf = chatsocket.SocketOf
	}
	if options.Send == nil {
		options.Send = chatsocket.Send
	}
	if options.OnChange == nil {
		options.OnChange = func([]Subagent) {}
	}
	if options.OnFinished == nil {
		options.OnFinished = func(string) {}
	}
	return &Manager{
		options: options,
		delays: delays{
			wake:      1500 * time.Millisecond,
			reconcile: 5 * time.Second,
			restart:   2 * time.Second,
			tidy:      time.Second,
		},
		ctx:       context.Background(),
		gone:      map[string]bool{},
		stopping:  map[string]bool{},
		reopening: map[string]bool{},
	}
}

func now() int64 { return time.Now().UnixMilli() }

// The functions named …Locked are called with mu held. Nothing that waits on Rex, git or a
// socket runs with mu held.

func (m *Manager) byIDLocked(id string) (Subagent, bool) {
	for _, s := range m.subagents {
		if s.ID == id {
			return s, true
		}
	}
	return Subagent{}, false
}

func (m *Manager) inPaneLocked(block string) (Subagent, bool) {
	for _, s := range m.subagents {
		if s.pane() == block {
			return s, true
		}
	}
	return Subagent{}, false
}

func (m *Manager) byID(id string) (Subagent, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.byIDLocked(id)
}

func (m *Manager) liveLocked() []Subagent {
	var live []Subagent
	for _, s := range m.subagents {
		if s.IsLive() {
			live = append(live, s)
		}
	}
	return live
}

func (m *Manager) label() string {
	return SessionName(m.options.ChatTitle(), m.options.Cwd)
}

func (m *Manager) theme() rex.Theme {
	if m.options.Theme == nil {
		return nil
	}
	return m.options.Theme()
}

// syncReconcileLocked keeps a ticker running while a subagent is live: events can be missed,
// so every live pane is asked for its status now and then.
func (m *Manager) syncReconcileLocked() {
	needs := !m.disposed && len(m.liveLocked()) > 0
	if needs && m.reconcile == nil {
		stop := make(chan struct{})
		m.reconcile = stop
		go func() {
			ticker := time.NewTicker(m.delays.reconcile)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					m.checkLive()
				}
			}
		}()
	} else if !needs && m.reconcile != nil {
		close(m.reconcile)
		m.reconcile = nil
	}
}

func (m *Manager) checkLive() {
	m.mu.Lock()
	live := m.liveLocked()
	m.mu.Unlock()
	for _, s := range live {
		go m.check(s, true)
	}
}

// tellAgentLocked queues a subagent for the next message to the agent, which goes out a
// moment later so that subagents finishing together share one message.
func (m *Manager) tellAgentLocked(id string) {
	if !slices.Contains(m.noticed, id) {
		m.noticed = append(m.noticed, id)
	}
	if m.wakeTimer == nil {
		m.wakeTimer = time.AfterFunc(m.delays.wake, m.wake)
	}
}

func (m *Manager) wake() {
	m.mu.Lock()
	m.wakeTimer = nil
	if m.disposed {
		m.mu.Unlock()
		return
	}
	var due []Subagent
	for _, s := range m.subagents {
		if slices.Contains(m.noticed, s.ID) && (s.Question != nil || s.Status == Blocked || !s.IsLive()) {
			due = append(due, s)
		}
	}
	m.noticed = nil
	m.mu.Unlock()
	if len(due) == 0 {
		return
	}
	updates := make([]Update, len(due))
	for i, s := range due {
		updates[i] = Update{Subagent: s, Reply: lastReply(s.ResultFile)}
	}
	m.options.OnFinished(UpdateMessage(updates))
}

func (m *Manager) changeLocked(next []Subagent) {
	m.subagents = next
	m.syncReconcileLocked()
	m.pending = append(m.pending, slices.Clone(next))
}

// flush hands OnChange the lists queued by changeLocked, in order and without holding mu, so
// that OnChange may call back into the manager.
func (m *Manager) flush() {
	m.mu.Lock()
	if m.delivering {
		m.mu.Unlock()
		return
	}
	m.delivering = true
	for len(m.pending) > 0 {
		list := m.pending[0]
		m.pending = m.pending[1:]
		m.mu.Unlock()
		m.options.OnChange(list)
		m.mu.Lock()
	}
	m.delivering = false
	m.mu.Unlock()
}

type step func(Subagent) (Subagent, bool)

func (m *Manager) updateLocked(id string, change step, notify bool) {
	index := slices.IndexFunc(m.subagents, func(s Subagent) bool { return s.ID == id })
	if index < 0 {
		return
	}
	before := m.subagents[index]
	after, changed := change(before)
	if !changed {
		return
	}
	if after.Status == Done && before.Status != Done {
		line, _, _ := strings.Cut(lastReply(after.ResultFile), "\n")
		if line != "" {
			summary := jsfmt.Slice(line, summaryLength)
			after.Activity = &summary
		}
	}
	next := slices.Clone(m.subagents)
	next[index] = after
	m.changeLocked(next)
	if !notify {
		return
	}
	finished := before.IsLive() && !after.IsLive() && after.Status != Cancelled
	if finished || (before.Status != Blocked && after.Status == Blocked) {
		m.tellAgentLocked(after.ID)
	}
}

func (m *Manager) update(id string, change step, notify bool) {
	m.mu.Lock()
	m.updateLocked(id, change, notify)
	m.mu.Unlock()
	m.flush()
}

func paneStatus(record rex.StatusRecord, at int64) step {
	return func(s Subagent) (Subagent, bool) { return ApplyPaneStatus(s, record.State, record.Msg, at) }
}

func paneClosed(at int64) step {
	return func(s Subagent) (Subagent, bool) { return ApplyPaneClosed(s, at) }
}

func (m *Manager) onEvent(line []byte) {
	event, ok := rex.ParseEvent(line)
	if !ok {
		return
	}
	at := now()
	defer m.flush()
	m.mu.Lock()
	defer m.mu.Unlock()
	subagent, found := m.inPaneLocked(event.Block)
	if event.Type == "block_closed" {
		m.gone[event.Block] = true
	}
	if !found {
		return
	}
	if event.Type == "block_closed" {
		m.updateLocked(subagent.ID, paneClosed(at), true)
		time.AfterFunc(m.delays.tidy, m.tidy)
		return
	}
	if event.Name != "program_status_changed" || event.Record == nil {
		return
	}
	if m.stopping[subagent.ID] {
		if turnOver[event.Record.State] {
			delete(m.stopping, subagent.ID)
		}
		return
	}
	m.updateLocked(subagent.ID, paneStatus(*event.Record, at), true)
}

// watch follows Rex's events, and starts over two seconds after the stream ends.
func (m *Manager) watch(reconnecting bool) {
	m.mu.Lock()
	if m.watching || m.disposed {
		m.mu.Unlock()
		return
	}
	m.watching = true
	var live []Subagent
	if reconnecting {
		live = m.liveLocked()
	}
	m.mu.Unlock()

	stream, err := m.options.Rex.Events(m.ctx)
	if err == nil {
		m.mu.Lock()
		m.watcher = stream
		disposed := m.disposed
		m.mu.Unlock()
		if disposed {
			stream.Close()
		}
	}
	go func() {
		if err == nil {
			reader := bufio.NewReader(stream)
			for {
				line, err := reader.ReadBytes('\n')
				if len(line) > 0 {
					m.onEvent(line)
				}
				if err != nil {
					break
				}
			}
			stream.Close()
		}
		m.mu.Lock()
		m.watcher = nil
		m.watching = false
		m.mu.Unlock()
		time.AfterFunc(m.delays.restart, func() { m.watch(true) })
	}()
	for _, s := range live {
		go m.check(s, true)
	}
}

// check asks a subagent's pane for its status. A pane that does not answer counts as closed.
func (m *Manager) check(subagent Subagent, notify bool) {
	m.mu.Lock()
	stopping := m.stopping[subagent.ID]
	m.mu.Unlock()
	if stopping {
		return
	}
	at := now()
	records, err := m.options.Rex.ProgramStatus(m.ctx, subagent.pane())
	if err != nil {
		m.update(subagent.ID, paneClosed(at), notify)
		return
	}
	if record := PickStatusRecord(records, subagent.AgentID, m.options.StatusApp); record != nil {
		m.update(subagent.ID, paneStatus(*record, at), notify)
	}
}

func (m *Manager) paneExists(ctx context.Context, id string) bool {
	m.mu.Lock()
	gone := m.gone[id]
	m.mu.Unlock()
	if gone {
		return false
	}
	exists := m.options.Rex.BlockExists(ctx, id)
	if !exists {
		m.mu.Lock()
		m.gone[id] = true
		m.mu.Unlock()
	}
	return exists
}

func (m *Manager) sessionWindows(session string) (windows int, ok bool) {
	windows, err := m.options.Rex.SessionWindows(m.ctx, session)
	return windows, err == nil
}

// openPane opens a pane for a subagent: a window in the chat's subagents session, or the
// first window of a new one.
func (m *Manager) openPane(title, cwd string, args []string) (string, error) {
	client := m.options.Rex
	if client.Block == "" {
		return "", errors.New("Subagents need Claudesaurus running in Rex.")
	}
	m.mu.Lock()
	m.opening++
	session := m.rexSession
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.opening--
		m.mu.Unlock()
	}()
	theme := m.theme()
	envArgs := rex.ThemeEnvArgs(theme)
	if session != "" {
		if _, ok := m.sessionWindows(session); !ok {
			session = ""
		}
	}
	block := ""
	if session != "" {
		opened, err := client.RunInSession(m.ctx, session, title, cwd, envArgs, args)
		if err != nil {
			return "", err
		}
		if opened.Window != "" {
			_ = client.RenameWindow(m.ctx, session, opened.Window, title)
		}
		if len(opened.Blocks) > 0 {
			block = opened.Blocks[0]
		}
	} else {
		created, first, err := client.NewSession(m.ctx, m.label(), title, cwd, envArgs, args)
		if err != nil {
			return "", err
		}
		m.mu.Lock()
		m.rexSession = created
		m.mu.Unlock()
		block = first
	}
	if block == "" {
		return "", errors.New("Rex opened no pane for the subagent.")
	}
	go client.SetBlockTheme(m.ctx, block, theme)
	return block, nil
}

// tidy ends the subagents session once it is empty and nothing is about to use it.
func (m *Manager) tidy() {
	m.mu.Lock()
	session := m.rexSession
	busy := session == "" || len(m.liveLocked()) > 0 || m.opening > 0
	m.mu.Unlock()
	if busy {
		return
	}
	windows, ok := m.sessionWindows(session)
	m.mu.Lock()
	if (ok && windows > 0) || session != m.rexSession {
		m.mu.Unlock()
		return
	}
	m.rexSession = ""
	m.mu.Unlock()
	if ok {
		_ = m.options.Rex.KillSession(m.ctx, session)
	}
}

func (m *Manager) sessionOf(block string) string {
	session, err := m.options.Rex.SessionOf(m.ctx, block)
	if err != nil {
		return ""
	}
	return session
}

func (m *Manager) subagentCommand(agentID, resultFile string) ([]string, error) {
	command, err := m.options.Rex.Command()
	if err != nil {
		return nil, err
	}
	command = append(slices.Clone(command), "--agent", agentID, "--result-file", resultFile)
	if block := m.options.Rex.Block; block != "" {
		command = append(command, "--parent-block", block)
	}
	if ceiling := m.options.ModeCeiling(); ceiling != nil {
		command = append(command, "--mode-ceiling", strconv.Itoa(*ceiling))
	}
	return command, nil
}

func writePrompt(folder, text string) (string, error) {
	inner, err := os.MkdirTemp(folder, "prompt-")
	if err != nil {
		return "", err
	}
	file := filepath.Join(inner, "prompt.md")
	return file, os.WriteFile(file, []byte(text), 0o666)
}

// reopen starts a finished subagent's chat again in a new pane, resuming its session, with
// prompt as its next message if there is one. It returns the new pane.
func (m *Manager) reopen(subagent Subagent, prompt *string) (string, error) {
	session, _ := os.ReadFile(SessionFile(subagent.ResultFile))
	if len(session) == 0 {
		return "", fmt.Errorf(`"%s" is no longer running and cannot be reopened.`, subagent.Title)
	}
	m.mu.Lock()
	if m.reopening[subagent.ID] {
		m.mu.Unlock()
		return "", fmt.Errorf(`"%s" is already reopening.`, subagent.Title)
	}
	m.reopening[subagent.ID] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.reopening, subagent.ID)
		m.mu.Unlock()
	}()

	args, err := m.subagentCommand(subagent.AgentID, subagent.ResultFile)
	if err != nil {
		return "", err
	}
	args = append(args, "--resume", string(session))
	if prompt != nil {
		file, err := writePrompt(filepath.Dir(subagent.ResultFile), *prompt)
		if err != nil {
			return "", err
		}
		args = append(args, "--prompt-file", file)
	}
	m.watch(false)
	if subagent.Worktree != nil {
		owner := worktree.Owner{Title: subagent.Title, Pane: subagent.pane(), Worktree: *subagent.Worktree}
		if err := worktree.Reclaim(m.ctx, m.options.Cwd, owner, m.paneExists); err != nil {
			return "", err
		}
	}
	cwd := m.options.Cwd
	if subagent.Cwd != nil {
		cwd = *subagent.Cwd
	}
	pane, err := m.openPane(subagent.Title, cwd, args)
	if err != nil {
		return "", err
	}
	if subagent.Worktree != nil {
		if err := worktree.Occupy(subagent.Worktree.Path, pane); err != nil {
			return "", err
		}
	}
	m.update(subagent.ID, func(s Subagent) (Subagent, bool) {
		s.Pane = &pane
		return s, true
	}, false)
	return pane, nil
}

func (m *Manager) cancelLocked(ids []string) []Subagent {
	at := now()
	var stopped []Subagent
	for _, id := range ids {
		subagent, found := m.byIDLocked(id)
		if !found || !subagent.IsLive() {
			continue
		}
		stopped = append(stopped, subagent)
		m.updateLocked(id, func(s Subagent) (Subagent, bool) { return ended(s, Cancelled, at), true }, false)
		m.stopping[id] = true
		pane := subagent.pane()
		go func() { _ = m.options.Rex.SendEscape(m.ctx, pane) }()
	}
	return stopped
}

// Spawn starts a subagent and returns what to tell the agent that asked for it.
func (m *Manager) Spawn(request Request) (string, error) {
	named := request.Agent != nil && *request.Agent != ""
	agentID := m.options.DefaultAgent()
	if named {
		agentID = m.options.Registry.ResolveAgentID(*request.Agent)
	}
	if !m.options.Registry.IsSupported(agentID) {
		return "", errors.New(m.options.Registry.UnsupportedAgent(agentID))
	}
	folder, err := os.MkdirTemp("", "claudesaurus-subagent-")
	if err != nil {
		return "", err
	}
	resultFile := filepath.Join(folder, "reply.md")
	model := request.Model
	if model == nil && !named {
		model = m.options.CurrentModel()
	}
	args, err := m.subagentCommand(agentID, resultFile)
	if err != nil {
		return "", err
	}
	promptFile, err := writePrompt(folder, request.Task)
	if err != nil {
		return "", err
	}
	args = append(args, "--prompt-file", promptFile)
	if model != nil && *model != "" {
		args = append(args, "--model", *model)
	}
	cwd := m.options.Cwd
	var isolated *worktree.Worktree
	if request.Isolation == "worktree" {
		taken, err := worktree.Take(m.ctx, m.options.Cwd, request.Title, m.paneExists)
		if err != nil {
			return "", err
		}
		isolated, cwd = &taken.Worktree, taken.Cwd
	}
	m.watch(false)
	id, err := m.openPane(request.Title, cwd, args)
	if err != nil {
		return "", err
	}
	if isolated != nil {
		if err := worktree.Occupy(isolated.Path, id); err != nil {
			return "", err
		}
	}
	name := m.options.Registry.AgentName(agentID)
	created := Subagent{
		ID: id, AgentID: agentID, AgentName: name, Title: request.Title, Status: Starting,
		StartedAt: now(), ResultFile: resultFile, Worktree: isolated, Pane: &id, Cwd: &cwd,
	}
	m.mu.Lock()
	m.thisTurn = append(m.thisTurn, id)
	m.changeLocked(append(slices.Clone(m.subagents), created))
	m.mu.Unlock()
	m.flush()
	go m.check(created, true)
	where := ""
	if isolated != nil {
		where = " It works in the git worktree " + isolated.Path + " on branch " + isolated.Branch + ", made from HEAD, so uncommitted changes are not there."
	}
	return "Started subagent " + id + ": " + name + ` is working on "` + request.Title + `" in its own Rex pane.` + where + " When it finishes, the chat sends you its reply in a " + UpdateTag + " message. Do not wait for it, sleep or poll list_subagents: carry on with other work, and end your turn when none is left.", nil
}

// ReceiveQuestion takes a question from the subagent in the pane from, for the chat's agent.
func (m *Manager) ReceiveQuestion(from, question string) (string, error) {
	defer m.flush()
	m.mu.Lock()
	defer m.mu.Unlock()
	subagent, found := m.inPaneLocked(from)
	if !found {
		return "", errors.New("The agent that started you no longer lists you as its subagent.")
	}
	m.updateLocked(subagent.ID, func(s Subagent) (Subagent, bool) {
		s.Question = &question
		s.Activity = &question
		if s.Status != Blocked {
			s.Status = Asking
		}
		return s, true
	}, false)
	m.tellAgentLocked(subagent.ID)
	return "Your question went to the agent that started you. Its answer will come as a message wrapped in <parent-message>. Carry on with work that does not depend on the answer, then end your turn; do not sleep or poll.", nil
}

// Message sends text to a subagent: into its turn if its chat is running, or as the first
// message of its reopened chat if it has finished.
func (m *Manager) Message(id, text string) (string, error) {
	subagent, found := m.byID(id)
	if !found {
		return "", fmt.Errorf("This chat started no subagent %s.", id)
	}
	socket := m.options.SocketOf(subagent.pane())
	if subagent.Status == Closed {
		return "", fmt.Errorf(`"%s" is no longer running, so it cannot get messages.`, subagent.Title)
	}
	if socket != "" {
		if _, err := m.options.Send(socket, chatsocket.Message{Type: chatsocket.ParentMessage, Text: text}); err != nil {
			return "", err
		}
	} else {
		prompt := ParentMessage(text)
		if _, err := m.reopen(subagent, &prompt); err != nil {
			return "", err
		}
	}
	m.update(id, func(s Subagent) (Subagent, bool) {
		s.Question = nil
		switch {
		case s.Status == Blocked:
		case socket != "":
			s.Status = Working
		default:
			s.Status = Starting
		}
		s.SeenWork = socket != ""
		s.EndedAt = nil
		return s, true
	}, false)
	return `Sent to "` + subagent.Title + `". When it finishes the turn this starts, its reply comes to you in a ` + UpdateTag + " message; do not wait for it.", nil
}

// Cancel stops a subagent's turn.
func (m *Manager) Cancel(id string) (string, error) {
	defer m.flush()
	m.mu.Lock()
	defer m.mu.Unlock()
	subagent, found := m.byIDLocked(id)
	if !found {
		return "", fmt.Errorf("This chat started no subagent %s.", id)
	}
	if len(m.cancelLocked([]string{id})) == 0 {
		return `Subagent "` + subagent.Title + `" is ` + string(subagent.Status) + ", so there was nothing to stop.", nil
	}
	return `Stopped "` + subagent.Title + `". Its pane closes by itself. message_subagent starts it again where it left off.`, nil
}

// TurnStarted marks the start of a turn of the chat's agent: StopThisTurn stops the subagents
// started since.
func (m *Manager) TurnStarted() {
	m.mu.Lock()
	m.thisTurn = nil
	m.mu.Unlock()
}

// StopThisTurn stops the subagents the agent started in its current turn.
func (m *Manager) StopThisTurn() {
	m.mu.Lock()
	m.cancelLocked(m.thisTurn)
	m.mu.Unlock()
	m.flush()
}

// indent is reply.replace(/^/gm, "    "): four spaces before every line.
func indent(text string) string {
	var b strings.Builder
	b.WriteString("    ")
	for _, r := range text {
		b.WriteRune(r)
		if r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 {
			b.WriteString("    ")
		}
	}
	return b.String()
}

// Describe lists the chat's subagents for its agent.
func (m *Manager) Describe() string {
	m.mu.Lock()
	subagents := m.subagents
	m.mu.Unlock()
	if len(subagents) == 0 {
		return "This chat has started no subagents."
	}
	lines := make([]string, len(subagents))
	for i, s := range subagents {
		head := "- " + s.Title + " (" + s.AgentName + ", " + string(s.Status) + ") " + s.ID
		if s.Question != nil {
			head += "\n  Asks you: " + *s.Question
		}
		reply := ""
		if s.SeenWork && !s.IsLive() {
			reply = lastReply(s.ResultFile)
		}
		if reply != "" {
			head += "\n  Last reply:\n" + indent(reply)
		}
		lines[i] = head
	}
	return strings.Join(lines, "\n")
}

// Retitle renames the subagents session after the chat's new title.
func (m *Manager) Retitle() {
	m.mu.Lock()
	session := m.rexSession
	m.mu.Unlock()
	if session != "" {
		label := m.label()
		go func() { _ = m.options.Rex.RenameSession(m.ctx, session, label) }()
	}
}

// Retheme recolours the panes of the live subagents.
func (m *Manager) Retheme(theme rex.Theme) {
	m.mu.Lock()
	live := m.liveLocked()
	m.mu.Unlock()
	for _, s := range live {
		go m.options.Rex.SetBlockTheme(m.ctx, s.pane(), theme)
	}
}

// Focus brings a subagent's pane to the front, reopening its chat if the pane is gone.
func (m *Manager) Focus(id string) {
	subagent, found := m.byID(id)
	if !found {
		return
	}
	go func() {
		pane := subagent.pane()
		if !m.paneExists(m.ctx, pane) {
			reopened, err := m.reopen(subagent, nil)
			if err != nil {
				return
			}
			pane = reopened
		}
		m.options.Rex.FocusPane(m.ctx, pane)
	}()
}

// Restore replaces the list with the subagents stored with a session the chat resumed, and
// finds the Rex session their panes are in.
func (m *Manager) Restore(stored []Subagent) {
	m.mu.Lock()
	m.rexSession = ""
	m.noticed = nil
	m.thisTurn = nil
	m.changeLocked(slices.Clone(stored))
	m.mu.Unlock()
	m.flush()
	for _, s := range stored {
		if s.IsLive() {
			go m.check(s, false)
		}
	}
	if len(stored) == 0 {
		return
	}
	m.watch(false)
	go func() {
		own := ""
		if block := m.options.Rex.Block; block != "" {
			own = m.sessionOf(block)
		}
		for _, s := range stored {
			if s.Status == Closed || !m.paneExists(m.ctx, s.pane()) {
				continue
			}
			if session := m.sessionOf(s.pane()); session != "" && session != own {
				m.mu.Lock()
				m.rexSession = session
				m.mu.Unlock()
				return
			}
		}
	}()
}

// Dispose stops the manager's timers and its watch on Rex. The subagents keep running.
func (m *Manager) Dispose() {
	m.mu.Lock()
	m.disposed = true
	if m.wakeTimer != nil {
		m.wakeTimer.Stop()
	}
	if m.reconcile != nil {
		close(m.reconcile)
		m.reconcile = nil
	}
	watcher := m.watcher
	m.mu.Unlock()
	if watcher != nil {
		watcher.Close()
	}
}
