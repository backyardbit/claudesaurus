package launcher

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/backyardbit/claudesaurus/go/internal/updater"
)

// Apps are the seams where the rest of the app plugs into the launcher. Each is owned by another
// package; a nil one means that part is not in this build, and the launcher says so.
type Apps struct {
	// Chat is the chat session and its UI (internal/agent and the renderer).
	Chat ChatApp
	// PullRequest is the pull request viewer (internal/pr with the renderer's page).
	PullRequest PullRequestApp
	// Terminal answers what PixelGUI checks before it opens a page (internal/term). Nil means a
	// plain check that stdin and stdout are terminals, and no graphics probe.
	Terminal Terminal
	// Prepare is Options.Prepare: what --setup and a first run have to fetch.
	Prepare func(appRoot, version string) (root string, err error)
}

// ChatApp runs one chat until it quits and returns the process's exit status.
type ChatApp interface {
	RunChat(ctx context.Context, session ChatSession) int
}

// PullRequestApp runs the pull request viewer until it quits and returns the exit status.
type PullRequestApp interface {
	RunPullRequest(ctx context.Context, session PullRequestSession) int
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
	// Command starts Claudesaurus again, for new panes and for the terminal's resume protocol
	// (CLAUDESAURUS_COMMAND). Nil when the app was not started by the launcher.
	Command []string
	// OwnerPid is the launcher's process, which outlives restarts (CLAUDESAURUS_OWNER_PID,
	// else this process).
	OwnerPid int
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

var positiveInt = regexp.MustCompile(`^[1-9][0-9]*$`)

// OwnerPid is the launcher's process id from the environment, or pid when there is none.
func OwnerPid(raw string, pid int) int {
	if positiveInt.MatchString(raw) {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			return parsed
		}
	}
	return pid
}

// ParseCommand reads CLAUDESAURUS_COMMAND, a JSON list of strings, or nil when it is not one.
// The resume protocol is stricter about what it will report as a program; that check is its own.
func ParseCommand(raw string) []string {
	if raw == "" {
		return nil
	}
	var parsed []any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || len(parsed) == 0 {
		return nil
	}
	command := make([]string, len(parsed))
	for i, part := range parsed {
		text, ok := part.(string)
		if !ok {
			return nil
		}
		command[i] = text
	}
	return command
}

// RunEntry is the app's side of the launcher: the process the launcher started with EntryEnv
// set to entry. It reads what the launcher left in the environment and hands over to the app.
func RunEntry(ctx context.Context, entry string, args []string, apps Apps, stderr io.Writer) int {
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
		Command:  ParseCommand(os.Getenv("CLAUDESAURUS_COMMAND")),
		OwnerPid: OwnerPid(os.Getenv("CLAUDESAURUS_OWNER_PID"), os.Getpid()),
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
