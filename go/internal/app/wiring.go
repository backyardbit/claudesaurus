// Package app is the main process of Claudesaurus: what src/main/main.ts and
// src/main/prViewer.ts are in the TypeScript app. It joins the packages that each port a part
// (the agent session, the subagents, the chat socket, the MCP server, the pull request viewer,
// the terminal) into the two apps the launcher starts, the chat and the viewer. The one thing it
// does not have is the page itself: see internal/page.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
	"github.com/backyardbit/claudesaurus/go/internal/hosts"
	"github.com/backyardbit/claudesaurus/go/internal/install"
	"github.com/backyardbit/claudesaurus/go/internal/launcher"
	"github.com/backyardbit/claudesaurus/go/internal/mcp"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/worktree"
)

// mcpEntry is the value of launcher.EntryEnv that makes this program the chat's MCP server,
// where the TypeScript app runs dist/mcp.cjs.
const mcpEntry = "mcp"

// hostCheckEntry is the value of launcher.EntryEnv that makes this program check, and if need
// be update, the Claudesaurus installed on this machine, where the TypeScript app runs
// dist/host-check.cjs.
const hostCheckEntry = "host-check"

// Apps is everything the launcher starts: the chat, the pull request viewer, the check of the
// terminal they are drawn in, and the chat's MCP server.
func Apps() launcher.Apps {
	terminal := &terminal{}
	return launcher.Apps{
		Chat:        chatApp{terminal},
		PullRequest: pullRequestApp{terminal},
		Projects:    projectsApp{terminal},
		Terminal:    terminal,
		Servers: map[string]func() int{
			mcpEntry: func() int {
				mcp.Main()
				return 0
			},
			// What a chat on another machine runs here before it starts a subagent on this
			// one: `claudesaurus --version REQUIRED RESULT` (see hosts.Main for the --version).
			hostCheckEntry: func() int { return hosts.Main(os.Args[1:]) },
		},
	}
}

type chatApp struct{ terminal *terminal }

func (a chatApp) RunChat(ctx context.Context, session launcher.ChatSession) int {
	return RunChat(ctx, session, a.terminal)
}

// terminal is the launcher's check of the terminal, answered by internal/term. To learn
// whether the terminal draws images it has to open and probe it; the terminal it opened is
// then the page's to draw in, so it is probed once.
type terminal struct {
	mu     sync.Mutex
	opened *term.Terminal
	tried  bool
}

// IsTTY reports whether stdin and stdout are terminals. The debug page needs none.
func (t *terminal) IsTTY() bool {
	if !page.DrawsInTerminal() {
		return true
	}
	return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
}

// SupportsGraphics reports whether the terminal answered for the Kitty graphics protocol. It
// leaves the terminal alone when nothing will be drawn in it: for the debug page, and in a
// build that has no renderer and is about to say so.
func (t *terminal) SupportsGraphics() bool {
	if !page.DrawsInTerminal() || page.Renderer == nil {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.tried {
		t.tried = true
		if opened, err := term.Open(term.Options{KeyEventTypes: true}); err == nil {
			t.opened = opened
		}
	}
	return t.opened != nil && t.opened.Caps().Graphics
}

// take hands the terminal that was opened for the check, if one was, to the page.
func (t *terminal) take() *term.Terminal {
	t.mu.Lock()
	defer t.mu.Unlock()
	opened := t.opened
	t.opened = nil
	return opened
}

// terminalWriter writes escape sequences for the pane (its status, the resume report) to the
// terminal. With the debug page on standard output there is no terminal there, and nothing is
// written.
func terminalWriter() func(sequence string) {
	if !term.IsTerminal(os.Stdout.Fd()) {
		return func(string) {}
	}
	return agent.WriteToTerminal
}

// registry is what the subagent manager asks about agents, answered by the agent package.
type registry struct{}

func (registry) ResolveAgentID(name string) string { return agent.ResolveAgentID(name) }
func (registry) IsSupported(id string) bool        { return agent.IsSupported(id) }
func (registry) UnsupportedAgent(id string) string { return agent.UnsupportedAgent(id) }
func (registry) AgentName(id string) string        { return agent.AgentName(id, nil) }

// installer downloads agents published as binaries, with internal/install.
type installer struct{}

func (installer) InstallBinary(home string, entry agent.RegistryAgent, target agent.BinaryTarget, report func(status string)) (string, error) {
	binary := install.BinaryTarget{Archive: target.Archive, Cmd: target.Cmd, Args: target.Args}
	if target.Sha256 != nil {
		binary.SHA256 = *target.Sha256
	}
	return install.InstallBinary(context.Background(), home, install.Agent{ID: entry.ID, Name: entry.Name, Version: entry.Version}, binary, report)
}

func (installer) CommandPath(folder, cmd string) (string, error) {
	return install.CommandPath(folder, cmd)
}

// ClaudeAdapterPackage is the npm package of Claude's ACP adapter and the version this build is
// made for: the one in package.json, which a test keeps in step.
const (
	ClaudeAdapterPackage = "@agentclientprotocol/claude-agent-acp"
	ClaudeAdapterVersion = "0.110.0"
)

// AdapterEnv names the entry file of a copy of Claude's adapter to run instead of fetching one.
const AdapterEnv = "CLAUDESAURUS_CLAUDE_ADAPTER"

// claudeAdapter is the copy of Claude's adapter this build starts by default, and the npm
// package it fetches that version as when it has no copy on this computer ("" when it has).
type claudeAdapter struct {
	install agent.ClaudeInstall
	fetched string
}

// findClaudeAdapter settles how a Go build starts Claude, whose adapter is a Node program that
// the TypeScript app has in its node_modules. In order: the entry file AdapterEnv names; the
// adapter in a node_modules beside this program (a checkout, or a runtime folder that still
// has one); and otherwise none, which makes the bundled release of Claude one that npx fetches,
// the pinned version, as it fetches every other agent that is an npm package.
func findClaudeAdapter(nodePath string) claudeAdapter {
	adapter := claudeAdapter{
		install: agent.ClaudeInstall{NodePath: nodePath, Version: ClaudeAdapterVersion},
		fetched: ClaudeAdapterPackage + "@" + ClaudeAdapterVersion,
	}
	candidates := []string{os.Getenv(AdapterEnv)}
	if program, err := os.Executable(); err == nil {
		if program, err = filepath.EvalSymlinks(program); err == nil {
			root := paths.AppRoot(program)
			candidates = append(candidates, filepath.Join(root, "node_modules", ClaudeAdapterPackage, "dist", "index.js"))
		}
	}
	for _, entry := range candidates {
		if entry == "" {
			continue
		}
		if info, err := os.Stat(entry); err != nil || info.IsDir() {
			continue
		}
		adapter.install.AdapterEntry, adapter.fetched = entry, ""
		manifest, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(entry)), "package.json"))
		if version, ok := protocol.AsString(protocol.Field(manifest, "version")); err == nil && ok {
			adapter.install.Version = version
		}
		break
	}
	return adapter
}

// connectors are the connectors of a chat that starts Claude from this adapter.
func (a claudeAdapter) connectors(options agent.ConnectorOptions) *agent.Connectors {
	options.BundledVersion, options.BundledPackage = a.install.Version, a.fetched
	return agent.NewConnectors(options)
}

func themeOrNil(theme *agent.TerminalTheme) any {
	if theme == nil {
		return nil
	}
	return *theme
}

// panes opens and focuses Rex panes for the pull request viewer, with internal/rex.
type panes struct{ rex *rex.Client }

func (p panes) OpenChatPane(ctx context.Context, cwd string, draft *string, theme any) (string, error) {
	var colours rex.Theme
	switch theme := theme.(type) {
	case agent.TerminalTheme:
		colours = theme
	case *agent.TerminalTheme:
		colours = agent.RexTheme(theme)
	}
	return p.rex.OpenChatPane(ctx, cwd, draft, colours)
}

func (p panes) FocusPane(ctx context.Context, block string) error {
	p.rex.FocusPane(ctx, block)
	return nil
}

// pool is the worktree pool for the pull request viewer's checkouts, with internal/worktree:
// the same pool the subagents take their worktrees from.
type pool struct{ rex *rex.Client }

func (p pool) Claim(ctx context.Context, repoRoot, name string) (string, error) {
	return worktree.Claim(ctx, repoRoot, name, "", p.rex.BlockExists)
}

func (pool) Release(folder string) { worktree.Release(folder) }

func (pool) Occupy(folder, pane string) { worktree.Occupy(folder, pane) }

func (pool) Pool() string {
	folder, _ := worktree.Pool()
	return folder
}

// pullRequestApp is `claudesaurus pr`: src/main/prViewer.ts.
type pullRequestApp struct{ terminal *terminal }

func (a pullRequestApp) RunPullRequest(ctx context.Context, session launcher.PullRequestSession) int {
	client := rex.FromEnv()
	write := terminalWriter()
	reporter := &pullRequestResume{reporter: agent.NewResumeReporter(agent.ResumeOptions{
		Write:   write,
		Token:   agent.TakeResumeToken(nil),
		Pid:     agent.OwnerPid(nil),
		Command: agent.ResumeCommand(nil),
		Cwd:     session.Cwd,
	})}
	stop := reporter.rereportWhenContinued()
	defer stop()

	viewer := &pr.Viewer{
		Cwd:      session.Cwd,
		Stderr:   os.Stderr,
		DebugDir: session.DebugDir,
		OpenPage: func(options pr.PageOptions) (pr.Page, error) {
			opened, err := page.Open(page.Options{
				Name:     options.Name,
				HTML:     options.HTML,
				Terminal: a.terminal.take(),
				Cells:    session.Cells,
				DebugDir: options.DebugDir,
				Rex:      client,
			})
			if err != nil {
				return nil, err
			}
			viewer := &viewerPage{Page: opened, quit: options.OnQuit}
			if options.DebugDir != "" {
				viewer.debug, _ = agent.StartDebugCapture(options.DebugDir)
			}
			return viewer, nil
		},
		Resume: reporter,
		SendToChat: func(_ context.Context, socket, text string) error {
			_, err := chatsocket.Send(socket, chatsocket.Message{Type: chatsocket.Draft, Text: text})
			return err
		},
		Panes:     panes{client},
		Worktrees: pool{client},
	}
	var chat *pr.ChatLink
	if session.Chat != nil {
		chat = &pr.ChatLink{Socket: session.Chat.Socket, Block: session.Chat.Block}
	}
	return viewer.Run(ctx, session.Target, chat)
}

// viewerPage is the viewer's page: a page.Page that serves the viewer's requests.
type viewerPage struct {
	page.Page
	quit  func()
	debug *agent.DebugCapture
}

func (v *viewerPage) Theme() any { return themeOrNil(v.Page.Theme()) }

func (v *viewerPage) Serve(ctx context.Context, ipc *pr.IPC) error {
	return v.Page.Run(ctx, page.Handler{
		Receive: func(channel string, args []json.RawMessage) {
			if channel == page.ChannelPR && len(args) > 0 {
				ipc.Send(true, operation(args), args[1:]...)
			}
		},
		Invoke: func(ctx context.Context, channel string, args []json.RawMessage) (any, error) {
			if channel != page.ChannelPR || len(args) == 0 {
				return nil, errors.New("This window takes no such requests.")
			}
			return ipc.Invoke(ctx, true, operation(args), args[1:]...)
		},
		Quit: v.quit,
		Note: func(label string, value any) {
			if v.debug != nil {
				v.debug.Note(label, value)
			}
		},
	})
}
