package launcher

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/backyardbit/claudesaurus/go/internal/updater"
)

// Apps are where the rest of the app plugs into the launcher: internal/app fills them in. A nil
// one means that part is not in this build, and the launcher says so.
type Apps struct {
	// Chat is the chat: src/main/main.ts.
	Chat ChatApp
	// PullRequest is the pull request viewer: src/main/prViewer.ts.
	PullRequest PullRequestApp
	// Projects is the Claude Projects viewer: src/main/projectsViewer.ts.
	Projects ProjectsApp
	// Terminal answers what PixelGUI checks before it opens a page (internal/term). Nil means a
	// plain check that stdin and stdout are terminals, and no graphics probe.
	Terminal Terminal
	// Prepare is Options.Prepare: what --setup and a first run have to fetch.
	Prepare func(appRoot, version string) (root string, err error)
	// Servers are the other programs this one can be, by the value of EntryEnv that asks for
	// each: programs a chat starts for itself that need no terminal, such as its MCP server
	// ("mcp", where the TypeScript app runs dist/mcp.cjs). Each returns its exit status.
	Servers map[string]func() int
}

// ChatApp runs one chat until it quits and returns the process's exit status.
type ChatApp interface {
	RunChat(ctx context.Context, session ChatSession) int
}

// PullRequestApp runs the pull request viewer until it quits and returns the exit status.
type PullRequestApp interface {
	RunPullRequest(ctx context.Context, session PullRequestSession) int
}

// ProjectsApp runs the Claude Projects viewer until it quits and returns the exit status.
type ProjectsApp interface {
	RunProjects(ctx context.Context, session ProjectsSession) int
}

// Terminal is what the launcher needs to know about the terminal it is in.
type Terminal interface {
	// IsTTY reports whether stdin and stdout are both terminals.
	IsTTY() bool
	// SupportsGraphics reports whether the terminal draws Kitty graphics. When it does not,
	// the page is drawn with character cells instead.
	SupportsGraphics() bool
}

// Session is what both apps get from the launcher's environment.
type Session struct {
	// Args is the app's command line: the launcher's, without `pr` for the viewer.
	Args []string
	// Cwd is the folder the app works in.
	Cwd string
	// Version is the running version (CLAUDESAURUS_VERSION, else the build's).
	Version string
	// DebugDir is where to record a debug capture, if set (CLAUDESAURUS_DEBUG_DIR).
	DebugDir string
	// Cells is true when the terminal cannot draw images and the page must be drawn in
	// character cells.
	Cells bool
}

// ChatSession is one run of the chat.
type ChatSession struct {
	Session
	// Flags are the chat's flags, read as src/main/main.ts reads them.
	Flags ChatFlags
	// NodePath is the node program to run Node-based agents with (CLAUDESAURUS_NODE, else
	// "node"). The TypeScript launcher set it to the node it ran on; a Go launcher has none, so
	// it is only what the user's environment says.
	NodePath string
	// Replay is a recorded session to play back instead of starting an agent
	// (CLAUDESAURUS_REPLAY).
	Replay string
	// Render is extra drawing options as JSON (CLAUDESAURUS_RENDER).
	Render string
	// Packaged says whether this is an installed release (CLAUDESAURUS_PACKAGED is 1).
	Packaged bool
	// RestartFile is where /restart leaves its request (CLAUDESAURUS_RESTART_FILE).
	RestartFile string
	// StartUpdater starts the background updater when this run should have one, and returns
	// nil when it should not. onReady is told of each newer version once it is installed; the
	// chat shows it to the page as {type: "updateReady", version} and names it in Restart.
	StartUpdater func(onReady func(update updater.ReadyUpdate)) *updater.Updater
}

// Restart leaves a /restart request for the launcher: the session to reopen (nil when it cannot
// be resumed or has no conversation yet), the agent, and the installed update to switch to, if
// there is one. The chat then quits without clearing its resume state. It returns
// ErrNoRestartFile when the app was not started by the launcher.
func (s ChatSession) Restart(sessionID *string, agentID string, update *updater.ReadyUpdate) error {
	request := RestartRequest{SessionID: sessionID, AgentID: &agentID}
	if update != nil {
		request.Root, request.Version = &update.Root, &update.Version
	}
	return WriteRestartFile(s.RestartFile, request)
}

// PullRequestSession is one run of the pull request viewer.
type PullRequestSession struct {
	Session
	// PullRequestArgs are the viewer's arguments: which pull request, and the chat that
	// opened it.
	PullRequestArgs
}

// ProjectsSession is one run of the Claude Projects viewer. Its Args may name the project to
// open (a chan_… id); the viewer finds it there.
type ProjectsSession struct {
	Session
	// ReadOnly says that nothing may be sent or changed (CLAUDESAURUS_PROJECTS_READ_ONLY is 1).
	ReadOnly bool
}

// RunEntry is the app's side of the launcher: the process the launcher started with EntryEnv
// set to entry. It reads what the launcher left in the environment and hands over to the app.
func RunEntry(ctx context.Context, entry string, args []string, apps Apps, stderr io.Writer) int {
	if server := apps.Servers[entry]; server != nil {
		return server()
	}
	terminal := apps.Terminal
	if terminal == nil {
		terminal = plainTerminal{}
	}
	// PixelGUI's own check, and its wording but for the program's name.
	if !terminal.IsTTY() {
		fmt.Fprintln(stderr, "claudesaurus: tty required")
		return 1
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "claudesaurus: %s\n", err)
		return 1
	}
	version := os.Getenv("CLAUDESAURUS_VERSION")
	if version == "" {
		version = Version
	}
	session := Session{
		Args:     args,
		Cwd:      cwd,
		Version:  version,
		DebugDir: os.Getenv("CLAUDESAURUS_DEBUG_DIR"),
		Cells:    !terminal.SupportsGraphics(),
	}

	switch entry {
	case "pr":
		if apps.PullRequest == nil {
			fmt.Fprintln(stderr, "claudesaurus pr: the pull request viewer's page is not part of this build yet.")
			return 1
		}
		return apps.PullRequest.RunPullRequest(ctx, PullRequestSession{
			Session:         session,
			PullRequestArgs: ParsePullRequestArgs(args),
		})
	case "projects":
		if apps.Projects == nil {
			fmt.Fprintln(stderr, "claudesaurus projects: the Projects viewer is not part of this build yet.")
			return 1
		}
		return apps.Projects.RunProjects(ctx, ProjectsSession{
			Session:  session,
			ReadOnly: os.Getenv("CLAUDESAURUS_PROJECTS_READ_ONLY") == "1",
		})
	case "main":
		if apps.Chat == nil {
			fmt.Fprintln(stderr, "claudesaurus: the chat is not part of this build yet.")
			return 1
		}
		nodePath := os.Getenv("CLAUDESAURUS_NODE")
		if nodePath == "" {
			nodePath = "node"
		}
		return apps.Chat.RunChat(ctx, ChatSession{
			Session:     session,
			Flags:       ParseChatFlags(args),
			NodePath:    nodePath,
			Replay:      os.Getenv("CLAUDESAURUS_REPLAY"),
			Render:      os.Getenv("CLAUDESAURUS_RENDER"),
			Packaged:    os.Getenv("CLAUDESAURUS_PACKAGED") == "1",
			RestartFile: os.Getenv("CLAUDESAURUS_RESTART_FILE"),
			StartUpdater: func(onReady func(update updater.ReadyUpdate)) *updater.Updater {
				options, enabled := updater.FromEnv(os.Getenv)
				if !enabled {
					return nil
				}
				options.CurrentVersion = version
				options.NodePath = nodePath
				options.OnUpdateReady = onReady
				options.Layout = updater.GoLayout()
				return updater.Start(options)
			},
		})
	}
	fmt.Fprintf(stderr, "claudesaurus: there is no %q app.\n", entry)
	return 1
}

// Main is the program: the launcher, or, in a process the launcher started, the app. It returns
// the exit status.
func Main(apps Apps) int {
	args := os.Args[1:]
	if entry := os.Getenv(EntryEnv); entry != "" {
		// Taken out so nothing the app starts (an agent, a new pane) thinks it is the app.
		os.Unsetenv(EntryEnv)
		return RunEntry(context.Background(), entry, args, apps, os.Stderr)
	}
	executable, err := os.Executable()
	if err == nil {
		executable, err = filepath.EvalSymlinks(executable)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "claudesaurus: cannot tell where this program is: %s\n", err)
		return 1
	}
	return Run(Options{
		Args:       args,
		Executable: executable,
		Release:    Release == "1",
		Pid:        os.Getpid(),
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		Spawn:      SpawnInherit,
		Prepare:    apps.Prepare,
	})
}
