// Package launcher ports bin/claudesaurus.mjs and the flag reading of src/main/main.ts: the
// `claudesaurus` command, from its flags to the loop that starts the app again after /restart.
//
// The launcher and the app are one program. The launcher starts the app as a child process, the
// same program with EntryEnv set, so the launcher's process (the "owner") stays the same across
// restarts, as the terminal's resume protocol needs, and so a restart can switch to a newer
// installed version's program. RunEntry is the child's side; Apps is what it runs, which
// internal/app provides.
package launcher

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/install"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
)

// Usage is what --help prints, byte for byte what bin/claudesaurus.mjs prints.
//
//go:embed usage.txt
var Usage string

// Version is the app's version. It is package.json's while the TypeScript app is the reference,
// and a release build sets it with
//
//	-ldflags "-X github.com/backyardbit/claudesaurus/go/internal/launcher.Version=1.2.3"
var Version = "0.16.0"

// Release is "1" in a release build, set the same way as Version. A release build counts as
// packaged: it hands over to a newer installed version and keeps itself up to date. A build made
// with plain `go build` or `go run` counts as running from source, as a TypeScript checkout with
// node_modules does.
var Release = ""

// EntryEnv tells a process the launcher started which app it is: "main" for the chat, "pr" for
// the pull request viewer or "projects" for the Claude Projects viewer. It stands in for the entry file the TypeScript launcher passes to
// PixelGUI. The app takes it out of its environment before it starts anything else.
const EntryEnv = "CLAUDESAURUS_ENTRY"

// Command is a program to run with this process's terminal.
type Command struct {
	Path string
	Args []string
	Env  []string
}

// Options are what Run needs from the process it runs in. Main fills them in; tests replace
// them.
type Options struct {
	// Args is the command line after the program's name.
	Args []string
	// Executable is this program's file, with symlinks resolved.
	Executable string
	// Version is the running version. Empty means Version.
	Version string
	// Release says whether this is a release build. See Release.
	Release bool
	// Pid is this process's id.
	Pid    int
	Stdout io.Writer
	Stderr io.Writer
	// Spawn runs a program to its end and returns its exit status, or 1 when it had none (it
	// was killed, or never started).
	Spawn func(command Command) int
	// ReloadRex tells Rex its config changed. Nil means install.ReloadRex.
	ReloadRex func()
	// Prepare makes ready whatever the app needs before its first run and returns the root to
	// run from. This is the seam for a runtime that has to be downloaded (the TypeScript app's
	// install.PrepareRuntime, or an agent's files); a Go build has nothing to fetch for itself,
	// so nil means the app runs from where it is.
	Prepare func(appRoot, version string) (root string, err error)
	// Ready reports whether a folder in the runtime home can be run. Nil means a Go runtime
	// folder, install.IsGoRuntimeReady.
	Ready func(root string) bool
	// Program is the program to start in a runtime root. Nil means install.GoBinary.
	Program func(root string) string
}

// Run is the `claudesaurus` command. It returns the process's exit status.
func Run(options Options) int {
	args := options.Args
	version := options.Version
	if version == "" {
		version = Version
	}
	ready := options.Ready
	if ready == nil {
		ready = install.IsGoRuntimeReady
	}
	program := options.Program
	if program == nil {
		program = install.GoBinary
	}
	reload := options.ReloadRex
	if reload == nil {
		reload = install.ReloadRex
	}
	stdout, stderr := options.Stdout, options.Stderr

	appRoot := paths.AppRoot(options.Executable)
	ownerPid := os.Getenv("CLAUDESAURUS_OWNER_PID")
	if ownerPid == "" {
		ownerPid = strconv.Itoa(options.Pid)
	}

	home := install.RuntimeHome()
	inRuntimeHome := install.IsInsideDir(appRoot, home)
	fromSource := !inRuntimeHome && !options.Release
	packaged := !fromSource || os.Getenv("CLAUDESAURUS_PACKAGED") == "1"

	if packaged &&
		os.Getenv("CLAUDESAURUS_DELEGATED") == "" &&
		!contains(args, "--setup") &&
		!contains(args, "--remove-rex-actions") {
		if newer := install.LatestInstalledVersion(home, version, ready); newer != nil {
			if newerBin := program(newer.Root); exists(newerBin) {
				return options.Spawn(Command{
					Path: newerBin,
					Args: args,
					Env: install.SetEnv(os.Environ(),
						"CLAUDESAURUS_OWNER_PID", ownerPid,
						"CLAUDESAURUS_PACKAGED", "1",
						"CLAUDESAURUS_DELEGATED", "1",
					),
				})
			}
		}
	}

	if contains(args, "--help") || contains(args, "-h") {
		io.WriteString(stdout, Usage)
		return 0
	}
	if contains(args, "--version") {
		fmt.Fprintln(stdout, version)
		return 0
	}

	if contains(args, "--remove-rex-actions") {
		if err := install.RemoveRexActions(reload); err != nil {
			fmt.Fprintf(stderr, "claudesaurus: could not remove the Rex palette actions: %s\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "Removed the Claudesaurus actions from Rex's command palette.")
		return 0
	}

	command := []string{options.Executable}
	if launcher, err := exec.LookPath(os.Getenv("CLAUDESAURUS_LAUNCHER")); err == nil {
		// New panes may start in a different directory. A stale wrapper
		// must not prevent them from starting this executable directly.
		if absolute, err := filepath.Abs(launcher); err == nil {
			command = []string{absolute}
		}
	}
	updateRexActions := func(sourceRoot string) {
		if err := install.InstallRexActions(install.PluginFor(sourceRoot), command, reload); err != nil {
			fmt.Fprintf(stderr, "claudesaurus: could not add the Rex palette actions: %s\n", err)
		}
	}
	updateRexActions(appRoot)

	initialRoot := appRoot
	if !(fromSource || (inRuntimeHome && ready(appRoot))) && options.Prepare != nil {
		root, err := options.Prepare(appRoot, version)
		if err != nil {
			fmt.Fprintf(stderr, "claudesaurus: %s\n", err)
			return 1
		}
		initialRoot = root
	}

	if contains(args, "--setup") {
		fmt.Fprintf(stdout, "Claudesaurus %s is ready in %s\n", version, initialRoot)
		return 0
	}

	currentRoot := initialRoot
	currentVersion := version
	currentArgs := ResolveResumeFileArgs(args)
	commandJSON := jsonCompact(command)

	for {
		// `claudesaurus pr` and `claudesaurus projects` are viewers, each an app of its own.
		entry, appArgs := "main", currentArgs
		if len(currentArgs) > 0 && (currentArgs[0] == "pr" || currentArgs[0] == "projects") {
			entry, appArgs = currentArgs[0], currentArgs[1:]
		}
		// The root this program is in runs this program; another root runs its own.
		child := options.Executable
		if currentRoot != appRoot {
			child = program(currentRoot)
			if !exists(child) {
				fmt.Fprintf(stderr, "claudesaurus: %s is missing. Install Claudesaurus again.\n", child)
				return 1
			}
		}

		restartFile := filepath.Join(os.TempDir(), "claudesaurus-restart-"+strconv.Itoa(options.Pid)+".json")
		_ = os.Remove(restartFile)

		packagedFlag := "0"
		if packaged {
			packagedFlag = "1"
		}
		status := options.Spawn(Command{
			Path: child,
			Args: appArgs,
			Env: install.SetEnv(os.Environ(),
				EntryEnv, entry,
				"CLAUDESAURUS_OWNER_PID", ownerPid,
				"CLAUDESAURUS_COMMAND", commandJSON,
				"CLAUDESAURUS_VERSION", currentVersion,
				"CLAUDESAURUS_PACKAGED", packagedFlag,
				"CLAUDESAURUS_RESTART_FILE", restartFile,
			),
		})

		if !exists(restartFile) {
			return status
		}
		request, err := readRestartFile(restartFile)
		_ = os.Remove(restartFile)
		if err != nil {
			return status
		}

		if root, next := deref(request.Root), deref(request.Version); root != "" && next != "" && ready(root) {
			currentRoot = root
			currentVersion = next
			updateRexActions(currentRoot)
		} else if packaged {
			if newer := install.LatestInstalledVersion(install.RuntimeHome(), currentVersion, ready); newer != nil {
				currentRoot = newer.Root
				currentVersion = newer.Version
				updateRexActions(currentRoot)
			}
		}
		currentArgs = RestartArgs(currentArgs, request)
	}
}

// readRestartFile reads what the app left for the launcher. Fields that are not text count as
// not given.
func readRestartFile(file string) (RestartRequest, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		return RestartRequest{}, err
	}
	var parsed any
	if err := json.Unmarshal(content, &parsed); err != nil {
		return RestartRequest{}, err
	}
	fields, _ := parsed.(map[string]any)
	text := func(name string) *string {
		if value, ok := fields[name].(string); ok {
			return &value
		}
		return nil
	}
	return RestartRequest{
		SessionID: text("sessionId"),
		AgentID:   text("agentId"),
		Root:      text("root"),
		Version:   text("version"),
	}, nil
}

// ErrNoRestartFile is what /restart reports when the app was not started by the launcher.
var ErrNoRestartFile = errors.New("Restart is only available when started with the claudesaurus command.")

// WriteRestartFile leaves a restart request for the launcher, which reads it once the app has
// quit. restartFile is CLAUDESAURUS_RESTART_FILE.
func WriteRestartFile(restartFile string, request RestartRequest) error {
	if restartFile == "" {
		return ErrNoRestartFile
	}
	return os.WriteFile(restartFile, []byte(jsonCompact(request)), 0o666)
}

// jsonCompact is JSON.stringify for the plain values the launcher writes.
func jsonCompact(value any) string {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "null"
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func contains(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// SpawnInherit runs a command on this process's terminal and waits for it. It is Options.Spawn
// outside tests.
func SpawnInherit(command Command) int {
	child := exec.Command(command.Path, command.Args...)
	child.Env = command.Env
	child.Stdin, child.Stdout, child.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := child.Run()
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code := exit.ExitCode(); code >= 0 {
			return code
		}
		return 1
	}
	fmt.Fprintf(os.Stderr, "claudesaurus: could not start %s: %s\n", command.Path, err)
	return 1
}
