package launcher

// bin/claudesaurus.mjs has no TypeScript tests. These run the launcher with a fake child, in a
// temp home, so nothing here touches the real Rex config, the real runtime home or the network.

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/install"
	"github.com/backyardbit/claudesaurus/go/internal/updater"
)

type world struct {
	t       *testing.T
	home    string
	appRoot string
	stdout  bytes.Buffer
	stderr  bytes.Buffer
	spawned []Command
	reloads int
	// child plays the app: it is called for each spawn with the command and its environment.
	child func(command Command, env map[string]string) int
}

// newWorld makes a temp home with every folder the launcher reads pointed into it.
func newWorld(t *testing.T) *world {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("TMPDIR", filepath.Join(home, "tmp"))
	if err := os.MkdirAll(filepath.Join(home, "tmp"), 0o777); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"REX_CONFIG", "CLAUDESAURUS_OWNER_PID", "CLAUDESAURUS_DELEGATED", "CLAUDESAURUS_PACKAGED",
		"CLAUDESAURUS_LAUNCHER", "CLAUDESAURUS_NODE", EntryEnv,
	} {
		t.Setenv(name, "")
	}
	appRoot := filepath.Join(home, "app")
	writeFile(t, filepath.Join(appRoot, "bin", "claudesaurus"), "#!/bin/sh\n", 0o755)
	return &world{t: t, home: home, appRoot: appRoot}
}

func writeFile(t *testing.T, file, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func envMap(env []string) map[string]string {
	result := map[string]string{}
	for _, entry := range env {
		name, value, _ := strings.Cut(entry, "=")
		result[name] = value
	}
	return result
}

func (w *world) run(release bool, args ...string) int {
	return Run(w.options(release, args...))
}

func (w *world) options(release bool, args ...string) Options {
	return Options{
		Args:       args,
		Executable: filepath.Join(w.appRoot, "bin", "claudesaurus"),
		Version:    "1.0.0",
		Release:    release,
		Pid:        4242,
		Stdout:     &w.stdout,
		Stderr:     &w.stderr,
		ReloadRex:  func() { w.reloads++ },
		Spawn: func(command Command) int {
			w.spawned = append(w.spawned, command)
			if w.child == nil {
				return 0
			}
			return w.child(command, envMap(command.Env))
		},
	}
}

func (w *world) rexConfig() string {
	return filepath.Join(w.home, ".config", "rex", "init.lua")
}

func (w *world) installVersion(version string) string {
	root := filepath.Join(install.RuntimeHome(), version)
	writeFile(w.t, filepath.Join(root, "bin", "claudesaurus"), "#!/bin/sh\n", 0o755)
	return root
}

func TestTheUsageAndVersionAreTheTypeScriptLaunchers(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "bin", "claudesaurus.mjs"))
	if err != nil {
		t.Skipf("no TypeScript launcher to compare with: %v", err)
	}
	_, after, found := strings.Cut(string(source), "const USAGE = `")
	literal, _, ended := strings.Cut(after, "`;\n")
	if !found || !ended {
		t.Fatal("bin/claudesaurus.mjs has no USAGE to compare with")
	}
	if want := strings.ReplaceAll(literal, "\\`", "`"); Usage != want {
		t.Errorf("usage.txt differs from bin/claudesaurus.mjs's USAGE:\n%s", Usage)
	}

	content, err := os.ReadFile(filepath.Join("..", "..", "..", "package.json"))
	if err != nil {
		t.Skipf("no package.json to compare with: %v", err)
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(content, &pkg); err != nil || pkg.Version != Version {
		t.Errorf("Version is %q, package.json says %q (%v)", Version, pkg.Version, err)
	}
}

func TestHelpAndVersionPrintAndDoNothingElse(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--help"}, Usage},
		{[]string{"--model", "opus", "-h"}, Usage},
		{[]string{"--version"}, "1.0.0\n"},
		{[]string{"pr", "--version", "--setup"}, "1.0.0\n"},
		{[]string{"--version", "--help"}, Usage},
	} {
		w := newWorld(t)
		if err := os.MkdirAll(filepath.Dir(w.rexConfig()), 0o777); err != nil {
			t.Fatal(err)
		}
		if status := w.run(false, c.args...); status != 0 || w.stdout.String() != c.want || w.stderr.Len() != 0 {
			t.Errorf("%q: status %d, stdout %q, stderr %q", c.args, status, w.stdout.String(), w.stderr.String())
		}
		if len(w.spawned) != 0 || exists(w.rexConfig()) {
			t.Errorf("%q: started something or touched Rex's config", c.args)
		}
	}
}

func TestSetupAddsTheRexActionsAndSaysWhereTheAppIs(t *testing.T) {
	w := newWorld(t)
	if err := os.MkdirAll(filepath.Dir(w.rexConfig()), 0o777); err != nil {
		t.Fatal(err)
	}
	if status := w.run(false, "--setup"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, w.stderr.String())
	}
	if want := "Claudesaurus 1.0.0 is ready in " + w.appRoot + "\n"; w.stdout.String() != want {
		t.Errorf("stdout = %q, want %q", w.stdout.String(), want)
	}
	config, err := os.ReadFile(w.rexConfig())
	if err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(w.appRoot, "bin", "claudesaurus")
	if !strings.Contains(string(config), `.setup({ command = { "`+program+`" } })`) {
		t.Errorf("init.lua does not start this program:\n%s", config)
	}
	if w.reloads != 1 || len(w.spawned) != 0 {
		t.Errorf("reloads = %d, spawned = %d", w.reloads, len(w.spawned))
	}

	// CLAUDESAURUS_LAUNCHER, which a Homebrew wrapper sets, is what the actions start instead.
	wrapper := filepath.Join(w.home, "wrapper")
	writeFile(t, wrapper, "#!/bin/sh\n", 0o755)
	t.Setenv("CLAUDESAURUS_LAUNCHER", wrapper)
	w.run(false, "--setup")
	config, _ = os.ReadFile(w.rexConfig())
	if !strings.Contains(string(config), `.setup({ command = { "`+wrapper+`" } })`) {
		t.Errorf("init.lua does not start the launcher:\n%s", config)
	}
}

func TestSetupRunsThePrepareSeamOnlyForAPackagedAppOutsideTheRuntimeHome(t *testing.T) {
	w := newWorld(t)
	prepared := 0
	options := w.options(true, "--setup")
	options.Prepare = func(appRoot, version string) (string, error) {
		prepared++
		if appRoot != w.appRoot || version != "1.0.0" {
			t.Errorf("Prepare(%q, %q)", appRoot, version)
		}
		return "/prepared/root", nil
	}
	if status := Run(options); status != 0 || w.stdout.String() != "Claudesaurus 1.0.0 is ready in /prepared/root\n" {
		t.Errorf("status %d, stdout %q", status, w.stdout.String())
	}
	options.Release = false
	Run(options)
	if prepared != 1 {
		t.Errorf("prepared %d times, want once: a build from source runs where it is", prepared)
	}

	options.Release = true
	options.Prepare = func(string, string) (string, error) {
		return "", &install.SetupError{Message: "setup failed (pnpm exited with status 1). Check the network and run it again."}
	}
	w.stderr.Reset()
	if status := Run(options); status != 1 || w.stderr.String() != "claudesaurus: setup failed (pnpm exited with status 1). Check the network and run it again.\n" {
		t.Errorf("status %d, stderr %q", status, w.stderr.String())
	}
}

func TestRemoveRexActionsEmptiesTheBlockAndSaysSo(t *testing.T) {
	w := newWorld(t)
	writeFile(t, w.rexConfig(), "before()\n", 0o666)
	w.run(false, "--setup")
	w.stdout.Reset()
	if status := w.run(false, "--remove-rex-actions"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, w.stderr.String())
	}
	if w.stdout.String() != "Removed the Claudesaurus actions from Rex's command palette.\n" {
		t.Errorf("stdout = %q", w.stdout.String())
	}
	config, _ := os.ReadFile(w.rexConfig())
	if strings.Contains(string(config), "dofile(") || !strings.Contains(string(config), "-- Removed by `claudesaurus --remove-rex-actions`.") {
		t.Errorf("init.lua =\n%s", config)
	}
	// A later run leaves them out.
	w.run(false, "--setup")
	if after, _ := os.ReadFile(w.rexConfig()); string(after) != string(config) {
		t.Errorf("a later run changed init.lua:\n%s", after)
	}
}

func TestTheAppIsStartedAsAChildWithTheLaunchersEnvironment(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CLAUDESAURUS_NODE", "/usr/bin/node")
	w.child = func(Command, map[string]string) int { return 7 }
	if status := w.run(false, "--model", "opus"); status != 7 {
		t.Errorf("status = %d, want the child's 7", status)
	}
	if len(w.spawned) != 1 {
		t.Fatalf("spawned %d times", len(w.spawned))
	}
	command := w.spawned[0]
	program := filepath.Join(w.appRoot, "bin", "claudesaurus")
	if command.Path != program || !reflect.DeepEqual(command.Args, []string{"--model", "opus"}) {
		t.Errorf("spawned %q %q", command.Path, command.Args)
	}
	env := envMap(command.Env)
	for name, want := range map[string]string{
		EntryEnv:                    "main",
		"CLAUDESAURUS_OWNER_PID":    "4242",
		"CLAUDESAURUS_COMMAND":      `["` + program + `"]`,
		"CLAUDESAURUS_VERSION":      "1.0.0",
		"CLAUDESAURUS_PACKAGED":     "0",
		"CLAUDESAURUS_RESTART_FILE": filepath.Join(w.home, "tmp", "claudesaurus-restart-4242.json"),
		"CLAUDESAURUS_NODE":         "/usr/bin/node",
		"HOME":                      w.home,
	} {
		if env[name] != want {
			t.Errorf("%s = %q, want %q", name, env[name], want)
		}
	}

	// An owner and a launcher from the environment are passed on, and a release is packaged.
	t.Setenv("CLAUDESAURUS_OWNER_PID", "99")
	wrapper := filepath.Join(w.home, "wrapper")
	writeFile(t, wrapper, "#!/bin/sh\n", 0o755)
	t.Setenv("CLAUDESAURUS_LAUNCHER", wrapper)
	w.spawned = nil
	w.run(true)
	env = envMap(w.spawned[0].Env)
	if env["CLAUDESAURUS_OWNER_PID"] != "99" || env["CLAUDESAURUS_COMMAND"] != `["`+wrapper+`"]` || env["CLAUDESAURUS_PACKAGED"] != "1" {
		t.Errorf("env = %v", env)
	}

	// CLAUDESAURUS_PACKAGED=1 makes a build from source count as packaged.
	t.Setenv("CLAUDESAURUS_PACKAGED", "1")
	w.spawned = nil
	w.run(false)
	if env := envMap(w.spawned[0].Env); env["CLAUDESAURUS_PACKAGED"] != "1" {
		t.Errorf("CLAUDESAURUS_PACKAGED = %q", env["CLAUDESAURUS_PACKAGED"])
	}
}

func TestPrPicksTheViewerAndAResumeFileIsResolvedFirst(t *testing.T) {
	w := newWorld(t)
	w.run(false, "pr", "15", "--chat-socket", "/tmp/s")
	command := w.spawned[0]
	if env := envMap(command.Env); env[EntryEnv] != "pr" || !reflect.DeepEqual(command.Args, []string{"15", "--chat-socket", "/tmp/s"}) {
		t.Errorf("spawned %q with entry %q", command.Args, env[EntryEnv])
	}

	// So does projects, whose argument is the project to open.
	w.spawned = nil
	w.run(false, "projects", "chan_abc")
	command = w.spawned[0]
	if env := envMap(command.Env); env[EntryEnv] != "projects" || !reflect.DeepEqual(command.Args, []string{"chan_abc"}) {
		t.Errorf("spawned %q with entry %q", command.Args, env[EntryEnv])
	}
	w.spawned = nil

	resume := filepath.Join(w.home, "resume.json")
	writeFile(t, resume, `{"version":1,"kind":"pr","target":"owner/repo#42"}`, 0o600)
	w.spawned = nil
	w.run(false, "--resume-file", resume)
	command = w.spawned[0]
	if env := envMap(command.Env); env[EntryEnv] != "pr" || !reflect.DeepEqual(command.Args, []string{"owner/repo#42"}) {
		t.Errorf("spawned %q with entry %q", command.Args, env[EntryEnv])
	}
}

func TestRestartStartsTheAppAgainWithTheSessionItLeft(t *testing.T) {
	w := newWorld(t)
	w.child = func(command Command, env map[string]string) int {
		switch len(w.spawned) {
		case 1:
			session := ChatSession{RestartFile: env["CLAUDESAURUS_RESTART_FILE"]}
			if err := session.Restart(ptr("sess-1"), "codex-acp", nil); err != nil {
				t.Error(err)
			}
			return 0
		case 2:
			writeFile(t, env["CLAUDESAURUS_RESTART_FILE"], "not json", 0o666)
			return 3
		}
		t.Error("started a third time")
		return 0
	}
	if status := w.run(false, "--model", "opus", "--continue", "--draft-file", "d"); status != 3 {
		t.Errorf("status = %d, want 3 from the run whose restart file could not be read", status)
	}
	if len(w.spawned) != 2 {
		t.Fatalf("spawned %d times, want 2", len(w.spawned))
	}
	if want := []string{"--draft-file", "d", "--agent", "codex-acp", "--resume", "sess-1"}; !reflect.DeepEqual(w.spawned[1].Args, want) {
		t.Errorf("restarted with %q, want %q", w.spawned[1].Args, want)
	}
	if exists(filepath.Join(w.home, "tmp", "claudesaurus-restart-4242.json")) {
		t.Error("the restart file was left behind")
	}
}

func TestRestartSwitchesToAnInstalledUpdate(t *testing.T) {
	w := newWorld(t)
	if err := os.MkdirAll(filepath.Dir(w.rexConfig()), 0o777); err != nil {
		t.Fatal(err)
	}
	newer := w.installVersion("1.1.0")
	writeFile(t, filepath.Join(newer, "rex", "claudesaurus.lua"), "-- the newer plugin\n", 0o666)
	w.child = func(command Command, env map[string]string) int {
		if len(w.spawned) == 1 {
			session := ChatSession{RestartFile: env["CLAUDESAURUS_RESTART_FILE"]}
			if err := session.Restart(nil, "claude-acp", &updater.ReadyUpdate{Version: "1.1.0", Root: newer}); err != nil {
				t.Error(err)
			}
		}
		return 0
	}
	// From source, so the launcher does not hand over to 1.1.0 before it starts.
	if status := w.run(false, "--model", "opus"); status != 0 {
		t.Fatalf("status %d, stderr %q", status, w.stderr.String())
	}
	if len(w.spawned) != 2 {
		t.Fatalf("spawned %d times, want 2", len(w.spawned))
	}
	second := w.spawned[1]
	env := envMap(second.Env)
	if second.Path != filepath.Join(newer, "bin", "claudesaurus") || env["CLAUDESAURUS_VERSION"] != "1.1.0" {
		t.Errorf("restarted %q as version %q", second.Path, env["CLAUDESAURUS_VERSION"])
	}
	if want := []string{"--model", "opus", "--agent", "claude-acp"}; !reflect.DeepEqual(second.Args, want) {
		t.Errorf("restarted with %q, want %q", second.Args, want)
	}
	// The command a pane is reopened with stays the launcher's own.
	if env["CLAUDESAURUS_COMMAND"] != `["`+filepath.Join(w.appRoot, "bin", "claudesaurus")+`"]` {
		t.Errorf("CLAUDESAURUS_COMMAND = %q", env["CLAUDESAURUS_COMMAND"])
	}
	plugin, _ := os.ReadFile(filepath.Join(filepath.Dir(w.rexConfig()), "plugins", "claudesaurus", "init.lua"))
	if string(plugin) != "-- the newer plugin\n" {
		t.Errorf("Rex has the plugin %q, want the newer version's", plugin)
	}
}

func TestAPackagedRestartWithoutANamedUpdatePicksTheNewestInstalled(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CLAUDESAURUS_DELEGATED", "1")
	w.child = func(command Command, env map[string]string) int {
		if len(w.spawned) == 1 {
			w.installVersion("1.2.0")
			writeFile(t, env["CLAUDESAURUS_RESTART_FILE"], `{"sessionId":null,"agentId":"claude-acp","root":null,"version":null}`, 0o666)
		}
		return 0
	}
	w.run(true)
	if len(w.spawned) != 2 || w.spawned[1].Path != filepath.Join(install.RuntimeHome(), "1.2.0", "bin", "claudesaurus") {
		t.Fatalf("spawned %+v", w.spawned)
	}
}

func TestAPackagedLauncherHandsOverToANewerInstalledVersion(t *testing.T) {
	w := newWorld(t)
	w.installVersion("0.9.0")
	newer := w.installVersion("1.3.0")
	writeFile(t, filepath.Join(install.RuntimeHome(), "2.0.0", "package.json"), "{}", 0o666)
	w.child = func(Command, map[string]string) int { return 5 }

	if status := w.run(true, "--model", "opus"); status != 5 {
		t.Errorf("status = %d, want the newer version's 5", status)
	}
	if len(w.spawned) != 1 {
		t.Fatalf("spawned %d times", len(w.spawned))
	}
	command := w.spawned[0]
	env := envMap(command.Env)
	if command.Path != filepath.Join(newer, "bin", "claudesaurus") || !reflect.DeepEqual(command.Args, []string{"--model", "opus"}) {
		t.Errorf("handed over to %q %q", command.Path, command.Args)
	}
	if env["CLAUDESAURUS_OWNER_PID"] != "4242" || env["CLAUDESAURUS_PACKAGED"] != "1" || env["CLAUDESAURUS_DELEGATED"] != "1" || env[EntryEnv] != "" {
		t.Errorf("env = %v", env)
	}

	// Not from source, not once delegated, and not for --setup or --remove-rex-actions.
	for name, run := range map[string]func(){
		"from source": func() { w.run(false, "--version") },
		"delegated": func() {
			t.Setenv("CLAUDESAURUS_DELEGATED", "1")
			w.run(true, "--version")
			t.Setenv("CLAUDESAURUS_DELEGATED", "")
		},
		"--setup":              func() { w.run(true, "--setup") },
		"--remove-rex-actions": func() { w.run(true, "--remove-rex-actions") },
	} {
		w.spawned = nil
		run()
		if len(w.spawned) != 0 {
			t.Errorf("%s: handed over to %q", name, w.spawned[0].Path)
		}
	}

	// A launcher in the runtime home is packaged whatever kind of build it is.
	w.appRoot = filepath.Join(install.RuntimeHome(), "0.9.0")
	w.spawned = nil
	w.run(false, "--version")
	if len(w.spawned) != 1 || w.spawned[0].Path != filepath.Join(newer, "bin", "claudesaurus") {
		t.Errorf("a launcher in the runtime home did not hand over: %+v", w.spawned)
	}
}

type recordingApps struct {
	chat     *ChatSession
	pr       *PullRequestSession
	projects *ProjectsSession
}

func (r *recordingApps) RunProjects(_ context.Context, session ProjectsSession) int {
	r.projects = &session
	return 13
}

func (r *recordingApps) RunChat(_ context.Context, session ChatSession) int {
	r.chat = &session
	return 11
}

func (r *recordingApps) RunPullRequest(_ context.Context, session PullRequestSession) int {
	r.pr = &session
	return 12
}

type fakeTerminal struct{ tty, graphics bool }

func (f fakeTerminal) IsTTY() bool            { return f.tty }
func (f fakeTerminal) SupportsGraphics() bool { return f.graphics }

func TestTheAppsSideReadsWhatTheLauncherLeftInTheEnvironment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDESAURUS_VERSION", "1.4.0")
	t.Setenv("CLAUDESAURUS_COMMAND", `["/opt/bin/claudesaurus"]`)
	t.Setenv("CLAUDESAURUS_OWNER_PID", "77")
	t.Setenv("CLAUDESAURUS_DEBUG_DIR", "/tmp/debug")
	t.Setenv("CLAUDESAURUS_NODE", "")
	t.Setenv("CLAUDESAURUS_REPLAY", "")
	t.Setenv("CLAUDESAURUS_RENDER", `{"tiles":"off"}`)
	t.Setenv("CLAUDESAURUS_PACKAGED", "0")
	t.Setenv("CLAUDESAURUS_UPDATE_URL", "")
	t.Setenv("CLAUDESAURUS_NO_AUTO_UPDATE", "")
	restartFile := filepath.Join(home, "restart.json")
	t.Setenv("CLAUDESAURUS_RESTART_FILE", restartFile)

	apps := &recordingApps{}
	var stderr bytes.Buffer
	wiring := Apps{Chat: apps, PullRequest: apps, Projects: apps, Terminal: fakeTerminal{tty: true, graphics: false}}
	status := RunEntry(context.Background(), "main", []string{"--agent", "codex", "--mode-ceiling", "2", "--continue"}, wiring, &stderr)
	if status != 11 || apps.chat == nil {
		t.Fatalf("status %d, stderr %q", status, stderr.String())
	}
	chat := apps.chat
	cwd, _ := os.Getwd()
	if chat.Version != "1.4.0" || chat.DebugDir != "/tmp/debug" || chat.Cwd != cwd || !chat.Cells {
		t.Errorf("session = %+v", chat.Session)
	}
	if chat.NodePath != "node" || chat.Render != `{"tiles":"off"}` || chat.Packaged || chat.RestartFile != restartFile {
		t.Errorf("chat = %+v", chat)
	}
	if chat.Flags.Agent == nil || *chat.Flags.Agent != "codex" || chat.Flags.ModeCeiling == nil || *chat.Flags.ModeCeiling != 2 || !chat.Flags.Continue {
		t.Errorf("flags = %+v", chat.Flags)
	}
	if chat.StartUpdater(func(updater.ReadyUpdate) {}) != nil {
		t.Error("the updater started for a build from source")
	}

	// /restart leaves what the launcher reads.
	if err := chat.Restart(nil, "codex-acp", nil); err != nil {
		t.Fatal(err)
	}
	written, _ := os.ReadFile(restartFile)
	if string(written) != `{"sessionId":null,"agentId":"codex-acp","root":null,"version":null}` {
		t.Errorf("restart file = %s", written)
	}
	if err := (ChatSession{}).Restart(nil, "codex-acp", nil); err != ErrNoRestartFile {
		t.Errorf("without a restart file: %v", err)
	}

	status = RunEntry(context.Background(), "pr", []string{"owner/repo#3", "--chat-socket", "/tmp/s", "--chat-block", "b"}, wiring, &stderr)
	if status != 12 || apps.pr == nil || apps.pr.Target != "owner/repo#3" || apps.pr.Chat == nil || apps.pr.Chat.Socket != "/tmp/s" || *apps.pr.Chat.Block != "b" {
		t.Errorf("status %d, pr = %+v", status, apps.pr)
	}

	t.Setenv("CLAUDESAURUS_PROJECTS_READ_ONLY", "1")
	status = RunEntry(context.Background(), "projects", []string{"chan_abc"}, wiring, &stderr)
	if status != 13 || apps.projects == nil || !apps.projects.ReadOnly || !reflect.DeepEqual(apps.projects.Args, []string{"chan_abc"}) {
		t.Errorf("status %d, projects = %+v", status, apps.projects)
	}
}

func TestTheAppsSideRefusesWithoutATerminalOrAnApp(t *testing.T) {
	for _, c := range []struct {
		entry    string
		terminal Terminal
		want     string
	}{
		{"main", fakeTerminal{tty: false}, "claudesaurus: tty required\n"},
		{"main", fakeTerminal{tty: true, graphics: true}, "claudesaurus: the chat is not part of this build yet.\n"},
		{"pr", fakeTerminal{tty: true, graphics: true}, "claudesaurus pr: the pull request viewer's page is not part of this build yet.\n"},
		{"projects", fakeTerminal{tty: true, graphics: true}, "claudesaurus projects: the Projects viewer is not part of this build yet.\n"},
		{"other", fakeTerminal{tty: true, graphics: true}, "claudesaurus: there is no \"other\" app.\n"},
	} {
		var stderr bytes.Buffer
		if status := RunEntry(context.Background(), c.entry, nil, Apps{Terminal: c.terminal}, &stderr); status != 1 || stderr.String() != c.want {
			t.Errorf("%s: status %d, stderr %q", c.entry, status, stderr.String())
		}
	}
}

// A chat starts this program again for what it needs beside itself, such as its MCP server,
// which an agent runs with no terminal at all.
func TestAServerEntryRunsWithoutATerminal(t *testing.T) {
	ran := 0
	apps := Apps{
		Terminal: fakeTerminal{tty: false},
		Servers: map[string]func() int{"mcp": func() int {
			ran++
			return 3
		}},
	}
	var stderr bytes.Buffer
	if status := RunEntry(context.Background(), "mcp", nil, apps, &stderr); status != 3 || ran != 1 || stderr.Len() != 0 {
		t.Errorf("status %d, ran %d, stderr %q", status, ran, stderr.String())
	}
	if status := RunEntry(context.Background(), "main", nil, apps, &stderr); status != 1 || ran != 1 || stderr.String() != "claudesaurus: tty required\n" {
		t.Errorf("the chat: status %d, ran %d, stderr %q", status, ran, stderr.String())
	}
}

func TestMissingWrapperUsesRunningProgram(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CLAUDESAURUS_LAUNCHER", filepath.Join(w.home, "gone"))
	w.run(false)
	if got := envMap(w.spawned[0].Env)["CLAUDESAURUS_COMMAND"]; got != jsonCompact([]string{w.spawned[0].Path}) {
		t.Fatalf("reopen command = %s", got)
	}
}
