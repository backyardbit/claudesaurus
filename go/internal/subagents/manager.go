package subagents

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
	"github.com/backyardbit/claudesaurus/go/internal/hosts"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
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
	// Host is another of the user's machines to run it on, by its label in `rex hosts`. Nil
	// is this machine.
	Host *string
}

// Hosts makes another machine ready for a subagent: hosts.Preparer. Each returns what to tell
// the agent about an update it made, "" when there was none.
type Hosts interface {
	// Rex makes sure the Rex there is new enough.
	Rex(ctx context.Context, host string) (note string, err error)
	// Claudesaurus makes sure the Claudesaurus there is new enough, with a check that runs in
	// a pane of session.
	Claudesaurus(ctx context.Context, host, session string) (note string, err error)
}

// Link is an open link to a subagent on another machine: LocalChat is the socket here that
// reaches its chat there, and Close ends the forwarding.
type Link struct {
	LocalChat string
	Close     func()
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
	// ChatSocket is where the chat listens, for a subagent on another machine to reach it by.
	ChatSocket func() string
	// Hosts makes another machine ready for a subagent. Without it subagents run only here.
	Hosts Hosts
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
	// OpenLink has Rex forward the chat's socket to another machine and a subagent's back;
	// hosts.OpenLink unless set.
	OpenLink func(options hosts.LinkOptions) (Link, error)
	// Home is the home folder; the user's unless set.
	Home string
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

	mu        sync.Mutex
	subagents []Subagent
	// watchers are the streams of Rex's events, one for each machine with subagents, by its
	// label ("" for this one). A machine in watching has one, or is about to.
	watching map[string]bool
	watchers map[string]io.Closer
	// sessions are the Rex sessions the subagents' panes are in, one on each machine.
	sessions map[string]string
	// links are the open links to subagents on other machines, by their names.
	links      map[string]Link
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
	if options.OpenLink == nil {
		options.OpenLink = func(link hosts.LinkOptions) (Link, error) {
			opened, err := hosts.OpenLink(link)
			if err != nil {
				return Link{}, err
			}
			return Link{LocalChat: opened.LocalChat, Close: opened.Close}, nil
		}
	}
	if options.Home == "" {
		options.Home = paths.Home()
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
		watching:  map[string]bool{},
		watchers:  map[string]io.Closer{},
		sessions:  map[string]string{},
		links:     map[string]Link{},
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

// liveOnLocked reports whether a subagent on a machine is still at work.
func (m *Manager) liveOnLocked(host string) bool {
	for _, s := range m.subagents {
		if s.IsLive() && s.host() == host {
			return true
		}
	}
	return false
}

// on is the rex client for a machine, "" for this one.
func (m *Manager) on(host string) *rex.Client { return m.options.Rex.On(host) }

func (m *Manager) closeLinkLocked(key *string) {
	if key == nil || *key == "" {
		return
	}
	if link, open := m.links[*key]; open {
		delete(m.links, *key)
		go link.Close()
	}
}

func (m *Manager) closeLink(key *string) {
	m.mu.Lock()
	m.closeLinkLocked(key)
	m.mu.Unlock()
}

func (m *Manager) closeAllLinksLocked() {
	for key, link := range m.links {
		delete(m.links, key)
		go link.Close()
	}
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
		m.closeLinkLocked(subagent.Link)
		m.updateLocked(subagent.ID, paneClosed(at), true)
		host := subagent.host()
		time.AfterFunc(m.delays.tidy, func() { m.tidy(host) })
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

// watch follows Rex's events on a machine, and starts over two seconds after the stream ends,
// unless the machine is another one and no subagent is at work there any more.
func (m *Manager) watch(host string, reconnecting bool) {
	m.mu.Lock()
	if m.watching[host] || m.disposed || (host != "" && reconnecting && !m.liveOnLocked(host)) {
		m.mu.Unlock()
		return
	}
	m.watching[host] = true
	var live []Subagent
	if reconnecting {
		for _, s := range m.liveLocked() {
			if s.host() == host {
				live = append(live, s)
			}
		}
	}
	m.mu.Unlock()

	stream, err := m.on(host).Events(m.ctx)
	if err == nil {
		m.mu.Lock()
		m.watchers[host] = stream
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
		delete(m.watchers, host)
		delete(m.watching, host)
		m.mu.Unlock()
		time.AfterFunc(m.delays.restart, func() { m.watch(host, true) })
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
	records, err := m.on(subagent.host()).ProgramStatus(m.ctx, subagent.pane())
	if err != nil {
		m.closeLink(subagent.Link)
		m.update(subagent.ID, paneClosed(at), notify)
		return
	}
	if record := PickStatusRecord(records, subagent.AgentID, m.options.StatusApp); record != nil {
		m.update(subagent.ID, paneStatus(*record, at), notify)
	}
}

// paneExists reports whether a pane on this machine is still there.
func (m *Manager) paneExists(ctx context.Context, id string) bool {
	return m.paneExistsOn(ctx, id, "")
}

func (m *Manager) paneExistsOn(ctx context.Context, id, host string) bool {
	m.mu.Lock()
	gone := m.gone[id]
	m.mu.Unlock()
	if gone {
		return false
	}
	exists := m.on(host).BlockExists(ctx, id)
	if !exists {
		m.mu.Lock()
		m.gone[id] = true
		m.mu.Unlock()
	}
	return exists
}

func (m *Manager) sessionWindows(session, host string) (windows int, ok bool) {
	windows, err := m.on(host).SessionWindows(m.ctx, session)
	return windows, err == nil
}

// openPane opens a pane for a subagent on a machine: a window in the chat's subagents session
// there, or the first window of a new one. An empty cwd leaves the folder to the command.
// prepare, if there is one, is what has to be done in the session before the pane opens; for
// that the session is made first when there is none.
func (m *Manager) openPane(host, title, cwd string, args []string, prepare func(session string) error) (string, error) {
	client := m.on(host)
	if client.Block == "" {
		return "", errors.New("Subagents need Claudesaurus running in Rex.")
	}
	m.mu.Lock()
	m.opening++
	session := m.sessions[host]
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.opening--
		m.mu.Unlock()
	}()
	theme := m.theme()
	envArgs := rex.ThemeEnvArgs(theme)
	if session != "" {
		if _, ok := m.sessionWindows(session, host); !ok {
			session = ""
		}
	}
	if session == "" && prepare != nil {
		created, err := client.NewEmptySession(m.ctx, m.label())
		if err != nil {
			return "", err
		}
		session = created
		m.mu.Lock()
		m.sessions[host] = session
		m.mu.Unlock()
	}
	if session != "" && prepare != nil {
		if err := prepare(session); err != nil {
			return "", err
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
		m.sessions[host] = created
		m.mu.Unlock()
		block = first
	}
	if block == "" {
		return "", errors.New("Rex opened no pane for the subagent.")
	}
	go client.SetBlockTheme(m.ctx, block, theme)
	return block, nil
}

// tidy ends the subagents session on a machine once it is empty and nothing is about to use it.
func (m *Manager) tidy(host string) {
	m.mu.Lock()
	session := m.sessions[host]
	busy := session == "" || m.liveOnLocked(host) || m.opening > 0
	m.mu.Unlock()
	if busy {
		return
	}
	windows, ok := m.sessionWindows(session, host)
	m.mu.Lock()
	if (ok && windows > 0) || session != m.sessions[host] {
		m.mu.Unlock()
		return
	}
	delete(m.sessions, host)
	m.mu.Unlock()
	if ok {
		_ = m.on(host).KillSession(m.ctx, session)
	}
}

func (m *Manager) sessionOf(block, host string) string {
	session, err := m.on(host).SessionOf(m.ctx, block)
	if err != nil {
		return ""
	}
	return session
}

// FolderOnHost is the chat's folder as another machine finds it: its path under the home
// folder, or the path itself when it is not under it.
func FolderOnHost(cwd, home string) string {
	relative, err := filepath.Rel(home, cwd)
	if err != nil || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
		return cwd
	}
	return relative
}

func shownFolder(folder string) string {
	if filepath.IsAbs(folder) {
		return folder
	}
	return "~/" + folder
}

// linkKey is Math.random().toString(36).slice(2, 10): the name of a link.
func linkKey() string { return worktree.Suffix() + worktree.Suffix() }

// subagentCommand is the command line that starts a subagent's chat: this machine's
// Claudesaurus with the file its reply goes to, or on another machine the `claudesaurus`
// there, with the two sockets of its link and the folder to work in.
func (m *Manager) subagentCommand(subagent Subagent) ([]string, error) {
	command := []string{"claudesaurus"}
	if subagent.Host == nil {
		own, err := m.options.Rex.Command()
		if err != nil {
			return nil, err
		}
		command = slices.Clone(own)
	}
	command = append(command, "--agent", subagent.AgentID)
	if subagent.Link != nil {
		sockets := hosts.RemoteSockets(*subagent.Link)
		folder := "."
		if subagent.Cwd != nil {
			folder = *subagent.Cwd
		}
		command = append(command, "--parent-socket", sockets.Parent, "--chat-socket", sockets.Chat, "--folder", folder)
	} else {
		command = append(command, "--result-file", subagent.ResultFile)
	}
	if block := m.options.Rex.Block; block != "" {
		command = append(command, "--parent-block", block)
	}
	if ceiling := m.options.ModeCeiling(); ceiling != nil {
		command = append(command, "--mode-ceiling", strconv.Itoa(*ceiling))
	}
	return command, nil
}

// promptArgs writes a subagent's next prompt to a file and returns the arguments that hand it
// over. For a subagent on another machine the file is copied there first.
func (m *Manager) promptArgs(subagent Subagent, text string) ([]string, error) {
	file, err := writePrompt(filepath.Dir(subagent.ResultFile), text)
	if err != nil {
		return nil, err
	}
	if subagent.Host == nil {
		return []string{"--prompt-file", file}, nil
	}
	local := filepath.Dir(file)
	defer os.RemoveAll(local)
	link := ""
	if subagent.Link != nil {
		link = *subagent.Link
	}
	remote := "/tmp/claudesaurus-" + link + "-" + filepath.Base(local)
	if _, err := m.on(*subagent.Host).Run(m.ctx, "cp", "-r", local, ":"+remote); err != nil {
		return nil, err
	}
	return []string{"--prompt-file", remote + "/prompt.md"}, nil
}

// linkUp is what links the chat to a subagent on another machine, in a session there. It is
// nil for a subagent on this machine.
func (m *Manager) linkUp(subagent Subagent) func(session string) error {
	if subagent.Host == nil || subagent.Link == nil {
		return nil
	}
	host, key := *subagent.Host, *subagent.Link
	return func(session string) error {
		m.closeLink(&key)
		socket := ""
		if m.options.ChatSocket != nil {
			socket = m.options.ChatSocket()
		}
		link, err := m.options.OpenLink(hosts.LinkOptions{
			Host: host, Session: session, Key: key, ParentSocket: socket,
			LocalChat: filepath.Join(filepath.Dir(subagent.ResultFile), "link.sock"),
		})
		if err != nil {
			return err
		}
		m.mu.Lock()
		m.links[key] = link
		m.mu.Unlock()
		return nil
	}
}

// prepareOnHost is what has to happen in a session on another machine before a subagent's
// pane opens there: its Claudesaurus is checked, and updated if need be, and the chat is
// linked to it. What the check has to tell the agent is added to notes.
func (m *Manager) prepareOnHost(subagent Subagent, notes *[]string) func(session string) error {
	link := m.linkUp(subagent)
	if link == nil {
		return nil
	}
	host := *subagent.Host
	return func(session string) error {
		note, err := m.options.Hosts.Claudesaurus(m.ctx, host, session)
		if err != nil {
			return err
		}
		if note != "" && notes != nil {
			*notes = append(*notes, note)
		}
		return link(session)
	}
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

	host := subagent.host()
	if host != "" {
		if m.options.Hosts == nil {
			return "", errors.New("This chat cannot run subagents on other machines.")
		}
		if _, err := m.options.Hosts.Rex(m.ctx, host); err != nil {
			return "", err
		}
	}
	args, err := m.subagentCommand(subagent)
	if err != nil {
		return "", err
	}
	args = append(args, "--resume", string(session))
	if prompt != nil {
		handed, err := m.promptArgs(subagent, *prompt)
		if err != nil {
			return "", err
		}
		args = append(args, handed...)
	}
	m.watch(host, false)
	if subagent.Worktree != nil {
		owner := worktree.Owner{Title: subagent.Title, Pane: subagent.pane(), Worktree: *subagent.Worktree}
		if err := worktree.Reclaim(m.ctx, m.options.Cwd, owner, m.paneExists); err != nil {
			return "", err
		}
	}
	cwd := ""
	if host == "" {
		cwd = m.options.Cwd
		if subagent.Cwd != nil {
			cwd = *subagent.Cwd
		}
	}
	pane, err := m.openPane(host, subagent.Title, cwd, args, m.prepareOnHost(subagent, nil))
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
		pane, client := subagent.pane(), m.on(subagent.host())
		go func() { _ = client.SendEscape(m.ctx, pane) }()
	}
	return stopped
}

// send hands a message to a subagent's chat, and reports false when the chat is not running:
// on this machine by the socket its pane published, on another through its link.
func (m *Manager) send(subagent Subagent, text string) (bool, error) {
	message := chatsocket.Message{Type: chatsocket.ParentMessage, Text: text}
	if subagent.Host == nil {
		socket := m.options.SocketOf(subagent.pane())
		if socket == "" {
			return false, nil
		}
		_, err := m.options.Send(socket, message)
		return err == nil, err
	}
	m.mu.Lock()
	link, linked := Link{}, false
	if subagent.Link != nil {
		link, linked = m.links[*subagent.Link]
	}
	m.mu.Unlock()
	if !linked {
		return false, nil
	}
	_, err := m.options.Send(link.LocalChat, message)
	return err == nil, nil
}

var errNotListed = errors.New("The agent that started you no longer lists you as its subagent.")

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
	host := ""
	if request.Host != nil {
		host = *request.Host
	}
	if host != "" && request.Isolation == "worktree" {
		return "", errors.New("isolation: worktree works only on this machine for now, not on " + host + ". Use shared there, or run the subagent here.")
	}
	if host != "" && m.options.Hosts == nil {
		return "", errors.New("This chat cannot run subagents on other machines.")
	}
	folder, err := os.MkdirTemp("", "claudesaurus-subagent-")
	if err != nil {
		return "", err
	}
	placement := Subagent{AgentID: agentID, ResultFile: filepath.Join(folder, "reply.md")}
	if host != "" {
		key, there := linkKey(), FolderOnHost(m.options.Cwd, m.options.Home)
		placement.Host, placement.Link, placement.Cwd = &host, &key, &there
	}
	var notes []string
	if host != "" {
		note, err := m.options.Hosts.Rex(m.ctx, host)
		if err != nil {
			return "", err
		}
		if note != "" {
			notes = append(notes, note)
		}
	}
	model := request.Model
	if model == nil && !named {
		model = m.options.CurrentModel()
	}
	args, err := m.subagentCommand(placement)
	if err != nil {
		return "", err
	}
	handed, err := m.promptArgs(placement, request.Task)
	if err != nil {
		return "", err
	}
	args = append(args, handed...)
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
	m.watch(host, false)
	paneCwd := cwd
	if host != "" {
		paneCwd = ""
	}
	id, err := m.openPane(host, request.Title, paneCwd, args, m.prepareOnHost(placement, &notes))
	if err != nil {
		return "", err
	}
	if isolated != nil {
		if err := worktree.Occupy(isolated.Path, id); err != nil {
			return "", err
		}
	}
	name := m.options.Registry.AgentName(agentID)
	created := placement
	created.ID, created.AgentName, created.Title, created.Status = id, name, request.Title, Starting
	created.StartedAt, created.Worktree, created.Pane = now(), isolated, &id
	if created.Cwd == nil {
		created.Cwd = &cwd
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
	} else if host != "" {
		where = " It runs on " + host + ", in " + shownFolder(*placement.Cwd) + " there, so it sees that machine's copy of the files, not your uncommitted or unpushed changes."
	}
	updated := ""
	if len(notes) > 0 {
		updated = " " + strings.Join(notes, " ")
	}
	return "Started subagent " + id + ": " + name + ` is working on "` + request.Title + `" in its own Rex pane.` + where + updated + " When it finishes, the chat sends you its reply in a " + UpdateTag + " message. Do not wait for it, sleep or poll list_subagents: carry on with other work, and end your turn when none is left.", nil
}

// ReceiveQuestion takes a question from the subagent in the pane from, for the chat's agent.
func (m *Manager) ReceiveQuestion(from, question string) (string, error) {
	defer m.flush()
	m.mu.Lock()
	defer m.mu.Unlock()
	subagent, found := m.inPaneLocked(from)
	if !found {
		return "", errNotListed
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

// ReceiveReply takes the reply a subagent's turn ended with, from the subagent in the pane
// from, and its session if that can be resumed: what a subagent on this machine leaves in its
// result file, one on another machine sends.
func (m *Manager) ReceiveReply(from, reply string, sessionID *string) error {
	m.mu.Lock()
	subagent, found := m.inPaneLocked(from)
	m.mu.Unlock()
	if !found {
		return errNotListed
	}
	if err := os.WriteFile(subagent.ResultFile, []byte(reply), 0o666); err != nil {
		return err
	}
	if sessionID != nil && *sessionID != "" {
		if err := os.WriteFile(SessionFile(subagent.ResultFile), []byte(*sessionID), 0o666); err != nil {
			return err
		}
	}
	line, _, _ := strings.Cut(jsfmt.Trim(reply), "\n")
	if subagent.Status == Done && line != "" {
		summary := jsfmt.Slice(line, summaryLength)
		m.update(subagent.ID, func(s Subagent) (Subagent, bool) {
			s.Activity = &summary
			return s, true
		}, false)
	}
	return nil
}

// ReceiveFailure takes word from the subagent in the pane from that it could not start, and
// why.
func (m *Manager) ReceiveFailure(from, reason string) error {
	defer m.flush()
	m.mu.Lock()
	defer m.mu.Unlock()
	subagent, found := m.inPaneLocked(from)
	if !found {
		return errNotListed
	}
	at := now()
	m.updateLocked(subagent.ID, func(s Subagent) (Subagent, bool) {
		s = ended(s, Failed, at)
		s.Activity = &reason
		return s, true
	}, true)
	return nil
}

// Message sends text to a subagent: into its turn if its chat is running, or as the first
// message of its reopened chat if it has finished.
func (m *Manager) Message(id, text string) (string, error) {
	subagent, found := m.byID(id)
	if !found {
		return "", fmt.Errorf("This chat started no subagent %s.", id)
	}
	if subagent.Status == Closed {
		return "", fmt.Errorf(`"%s" is no longer running, so it cannot get messages.`, subagent.Title)
	}
	sent, err := m.send(subagent, text)
	if err != nil {
		return "", err
	}
	if !sent {
		prompt := ParentMessage(text)
		if _, err := m.reopen(subagent, &prompt); err != nil {
			return "", err
		}
	}
	m.update(id, func(s Subagent) (Subagent, bool) {
		s.Question = nil
		switch {
		case s.Status == Blocked:
		case sent:
			s.Status = Working
		default:
			s.Status = Starting
		}
		s.SeenWork = sent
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
		where := ""
		if s.Host != nil {
			where = ", on " + *s.Host
		}
		head := "- " + s.Title + " (" + s.AgentName + where + ", " + string(s.Status) + ") " + s.ID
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

// Retitle renames the subagents sessions after the chat's new title.
func (m *Manager) Retitle() {
	m.mu.Lock()
	sessions := maps.Clone(m.sessions)
	m.mu.Unlock()
	if len(sessions) == 0 {
		return
	}
	label := m.label()
	for host, session := range sessions {
		client := m.on(host)
		go func() { _ = client.RenameSession(m.ctx, session, label) }()
	}
}

// Retheme recolours the panes of the live subagents.
func (m *Manager) Retheme(theme rex.Theme) {
	m.mu.Lock()
	live := m.liveLocked()
	m.mu.Unlock()
	for _, s := range live {
		go m.on(s.host()).SetBlockTheme(m.ctx, s.pane(), theme)
	}
}

// Focus brings a subagent's pane to the front, reopening its chat if the pane is gone.
func (m *Manager) Focus(id string) {
	subagent, found := m.byID(id)
	if !found {
		return
	}
	go func() {
		pane, host := subagent.pane(), subagent.host()
		if !m.paneExistsOn(m.ctx, pane, host) {
			reopened, err := m.reopen(subagent, nil)
			if err != nil {
				return
			}
			pane = reopened
		}
		m.on(host).FocusPane(m.ctx, pane)
	}()
}

// Restore replaces the list with the subagents stored with a session the chat resumed, finds
// the Rex sessions their panes are in, and links the chat again to those on other machines.
func (m *Manager) Restore(stored []Subagent) {
	m.mu.Lock()
	clear(m.sessions)
	m.closeAllLinksLocked()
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
	watched := map[string]bool{}
	for _, s := range stored {
		if host := s.host(); !watched[host] {
			watched[host] = true
			m.watch(host, false)
		}
	}
	go func() {
		own := ""
		if block := m.options.Rex.Block; block != "" {
			own = m.sessionOf(block, "")
		}
		for _, s := range stored {
			host := s.host()
			if s.Status == Closed || !m.paneExistsOn(m.ctx, s.pane(), host) {
				continue
			}
			session := m.sessionOf(s.pane(), host)
			if session == "" || session == own {
				continue
			}
			m.mu.Lock()
			if m.sessions[host] == "" {
				m.sessions[host] = session
			}
			m.mu.Unlock()
			if link := m.linkUp(s); link != nil {
				_ = link(session)
			}
		}
	}()
}

// Dispose stops the manager's timers, its watches on Rex and its links. The subagents keep
// running.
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
	watchers := slices.Collect(maps.Values(m.watchers))
	m.closeAllLinksLocked()
	m.mu.Unlock()
	for _, watcher := range watchers {
		watcher.Close()
	}
}
