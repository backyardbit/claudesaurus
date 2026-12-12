package rex_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/rex/rextest"
)

type theme struct{}

func (theme) JSON() string         { return `{"background":[25,23,36]}` }
func (theme) SetThemeArgs() string { return `{"background":"#191724"}` }

func client(fake *rextest.Fake) *rex.Client {
	return &rex.Client{
		Runner:  fake,
		Block:   "block:me",
		Command: func() ([]string, error) { return []string{"/bin/claudesaurus", "--flag"}, nil },
	}
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// terminalAuth.test.ts: "opens the sign-in in a Rex pane below, and waits for it to finish"
// (the rexPaneArgs half; the sign-in command itself belongs to the core packages).
func TestOpensTheSignInInARexPaneBelowAndWaitsForItToFinish(t *testing.T) {
	login := rex.Launch{
		Command: "/usr/local/bin/node",
		Args: []string{
			"/app/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js",
			"--cli", "auth", "login", "--claudeai",
		},
		Env: []rex.EnvVar{{Name: "NO_COLOR", Value: "1"}},
	}
	want := []string{
		"split", "-b", "block:1", "--split=below", "--ratio=40", "--label=Claude sign-in",
		"--cwd=/work", "--wait", "--", "env", "NO_COLOR=1", "/usr/local/bin/node",
		"/app/node_modules/@agentclientprotocol/claude-agent-acp/dist/index.js",
		"--cli", "auth", "login", "--claudeai",
	}
	if got := rex.PaneArgs("block:1", login, "/work", "Claude sign-in"); !reflect.DeepEqual(got, want) {
		t.Errorf("PaneArgs = %q", got)
	}

	fake := &rextest.Fake{}
	ok, inRex := client(fake).OpenPane(context.Background(), login, "/work", "Claude sign-in")
	if !ok || !inRex {
		t.Errorf("OpenPane = %v, %v", ok, inRex)
	}
	if got := fake.Args(); len(got) != 1 || !reflect.DeepEqual(got[0][:3], []string{"split", "-b", "block:me"}) {
		t.Errorf("calls = %q", got)
	}
	fake.Reply = func([]string) ([]byte, error) { return nil, &rex.ExitError{Code: 1} }
	if ok, inRex := client(fake).OpenPane(context.Background(), login, "/work", "x"); ok || !inRex {
		t.Errorf("a failed sign-in: OpenPane = %v, %v", ok, inRex)
	}
	outside := &rex.Client{Runner: fake}
	if ok, inRex := outside.OpenPane(context.Background(), login, "/work", "x"); ok || inRex {
		t.Errorf("outside Rex: OpenPane = %v, %v", ok, inRex)
	}
}

func TestClaudesaurusCommandIsAJSONArrayOfStrings(t *testing.T) {
	command, err := rex.ClaudesaurusCommand(`["/usr/bin/node","bin/claudesaurus.mjs"]`, true)
	if err != nil || !reflect.DeepEqual(command, []string{"/usr/bin/node", "bin/claudesaurus.mjs"}) {
		t.Errorf("command = %q, %v", command, err)
	}
	for _, raw := range []string{"[]", `["a",1]`, `"a"`, "", "not json"} {
		_, err := rex.ClaudesaurusCommand(raw, true)
		if err == nil || err.Error() != "Claudesaurus does not know how to start itself here." {
			t.Errorf("%q: err = %v", raw, err)
		}
	}
	if _, err := rex.ClaudesaurusCommand("", false); !errors.Is(err, rex.ErrNoCommand) {
		t.Errorf("unset: err = %v", err)
	}
}

func TestOpenChatPaneSplitsWithTheDraftAndTheTheme(t *testing.T) {
	fake := &rextest.Fake{Reply: func(args []string) ([]byte, error) {
		if args[0] == "split" {
			return []byte(`{"block_ids":["block:new","block:other"]}`), nil
		}
		return nil, nil
	}}
	draft := "Look at this"
	block, err := client(fake).OpenChatPane(context.Background(), "/work", &draft, theme{})
	if err != nil || block != "block:new" {
		t.Fatalf("OpenChatPane = %q, %v", block, err)
	}
	split := fake.Args()[0]
	file := split[len(split)-1]
	want := []string{
		"split", "-b", "block:me", "--cwd", "/work", "--label", "Claudesaurus",
		"--env", `CLAUDESAURUS_THEME={"background":[25,23,36]}`, "--json", "--",
		"/bin/claudesaurus", "--flag", "--draft-file", file,
	}
	if !reflect.DeepEqual(split, want) {
		t.Errorf("split = %q", split)
	}
	if filepath.Base(file) != "draft.md" ||
		!strings.HasPrefix(filepath.Base(filepath.Dir(file)), "claudesaurus-draft-") {
		t.Errorf("draft file = %s", file)
	}
	eventually(t, "the new pane's theme", func() bool {
		return len(fake.Called(`block call -s block:new -b block:new set_theme {"background":"#191724"}`)) == 1
	})

	if text := rex.TakeDraftFile(file); text == nil || *text != draft {
		t.Errorf("TakeDraftFile = %v", text)
	}
	if _, err := os.Stat(filepath.Dir(file)); !os.IsNotExist(err) {
		t.Errorf("the draft's folder is still there: %v", err)
	}
	if rex.TakeDraftFile(file) != nil || rex.TakeDraftFile("") != nil {
		t.Error("a missing draft file should read as none")
	}
}

func TestOpenChatPaneWithoutADraftOrOutsideRex(t *testing.T) {
	fake := &rextest.Fake{Reply: func([]string) ([]byte, error) { return []byte(`{"block_ids":[]}`), nil }}
	block, err := client(fake).OpenChatPane(context.Background(), "/work", nil, nil)
	if err != nil || block != "" {
		t.Errorf("OpenChatPane = %q, %v", block, err)
	}
	want := "split -b block:me --cwd /work --label Claudesaurus --json -- /bin/claudesaurus --flag"
	if got := fake.Calls(); !reflect.DeepEqual(got, []string{want}) {
		t.Errorf("calls = %q", got)
	}
	_, err = (&rex.Client{Runner: fake}).OpenChatPane(context.Background(), "/work", nil, nil)
	if err == nil || err.Error() != "Opening a pane needs Rex." {
		t.Errorf("outside Rex: err = %v", err)
	}
}

func TestFocusPaneSelectsThePanesSessionAndWindow(t *testing.T) {
	fake := &rextest.Fake{Reply: func(args []string) ([]byte, error) {
		switch args[0] {
		case "focus":
			return nil, &rex.ExitError{Code: 1, Stderr: "no client"}
		case "block":
			return []byte(`{"session_id":"s1","block":{"window_id":"w2"}}`), nil
		}
		return nil, nil
	}}
	c := client(fake)
	c.FocusPane(context.Background(), "block:9")
	want := []string{
		"focus -s block:9 block:9",
		"block inspect -s block:9 block:9 --json",
		"do session.select session_id=s1 window_id=w2",
	}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls = %q", got)
	}
	if err := c.OpenInClient(context.Background(), "https://example.com/a"); err != nil {
		t.Error(err)
	}
	if got := fake.Calls(); got[len(got)-1] != "open https://example.com/a" {
		t.Errorf("open = %q", got[len(got)-1])
	}
}

func TestSubagentSessionCallsPassTheSameArguments(t *testing.T) {
	fake := &rextest.Fake{Reply: func(args []string) ([]byte, error) {
		switch strings.Join(args[:2], " ") {
		case "run -s":
			return []byte(`{"window_id":"w3","block_ids":["block:3"]}`), nil
		case "session new":
			return []byte(`{"session_id":"s9","initial_windows":[{"block_ids":["block:1"]}]}`), nil
		case "session inspect":
			return []byte(`{"windows":[{},{}]}`), nil
		case "block inspect":
			return []byte(`{"session_id":"s9"}`), nil
		case "block call":
			return []byte(`{"records":[{"state":"working","msg":"Read","app":"claude-code","updated_at":null}]}`), nil
		}
		return nil, nil
	}}
	c := client(fake)
	ctx := context.Background()
	env := rex.ThemeEnvArgs(theme{})
	command := []string{"claudesaurus", "--agent", "codex-acp"}

	opened, err := c.RunInSession(ctx, "s9", "Fix it", "/work", env, command)
	if err != nil || opened.Window != "w3" || !reflect.DeepEqual(opened.Blocks, []string{"block:3"}) {
		t.Errorf("RunInSession = %+v, %v", opened, err)
	}
	session, block, err := c.NewSession(ctx, "Subagents · app", "Fix it", "/work", nil, command)
	if err != nil || session != "s9" || block != "block:1" {
		t.Errorf("NewSession = %q, %q, %v", session, block, err)
	}
	if windows, err := c.SessionWindows(ctx, "s9"); err != nil || windows != 2 {
		t.Errorf("SessionWindows = %d, %v", windows, err)
	}
	if session, err := c.SessionOf(ctx, "block:3"); err != nil || session != "s9" {
		t.Errorf("SessionOf = %q, %v", session, err)
	}
	records, err := c.ProgramStatus(ctx, "block:3")
	if err != nil || len(records) != 1 || records[0].State != "working" || *records[0].Msg != "Read" ||
		*records[0].App != "claude-code" || records[0].UpdatedAt != nil {
		t.Errorf("ProgramStatus = %+v, %v", records, err)
	}
	_ = c.RenameWindow(ctx, "s9", "w3", "Fix it")
	_ = c.RenameSession(ctx, "s9", "Subagents · app")
	_ = c.KillSession(ctx, "s9")
	_ = c.SendEscape(ctx, "block:3")
	stream, err := c.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()

	want := [][]string{
		{
			"run", "-s", "s9", "--focus=false", "--json", "--label", "Fix it", "--cwd", "/work",
			"--env", `CLAUDESAURUS_THEME={"background":[25,23,36]}`, "--",
			"claudesaurus", "--agent", "codex-acp",
		},
		{
			"session", "new", "Subagents · app", "--window", "Fix it", "--cwd", "/work", "--json",
			"--", "claudesaurus", "--agent", "codex-acp",
		},
		{"session", "inspect", "s9", "--json"},
		{"block", "inspect", "-s", "block:3", "block:3", "--json"},
		{"block", "call", "-s", "block:3", "-b", "block:3", "program_status"},
		{"window", "rename", "-s", "s9", "w3", "Fix it"},
		{"session", "rename", "s9", "Subagents · app"},
		{"session", "kill", "s9"},
		{"send-key", "-s", "block:3", "-b", "block:3", "escape"},
		{"events", "--all", "--json"},
	}
	if got := fake.Args(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls =\n%q\nwant\n%q", got, want)
	}
}

func TestRexOutputThatDoesNotFitIsAnError(t *testing.T) {
	replies := map[string]string{
		"run":     `{"window_id":7,"block_ids":["block:3"]}`,
		"session": `{"session_id":"s9","initial_windows":[{"block_ids":[1]}]}`,
		"block":   `{"records":[{"msg":"no state"}]}`,
	}
	fake := &rextest.Fake{Reply: func(args []string) ([]byte, error) { return []byte(replies[args[0]]), nil }}
	c := client(fake)
	ctx := context.Background()
	if _, err := c.RunInSession(ctx, "s", "t", "/w", nil, nil); err == nil {
		t.Error("RunInSession took a numeric window id")
	}
	if _, _, err := c.NewSession(ctx, "l", "t", "/w", nil, nil); err == nil {
		t.Error("NewSession took a numeric block id")
	}
	if _, err := c.ProgramStatus(ctx, "block:1"); err == nil {
		t.Error("ProgramStatus took a record without a state")
	}
	fake.Reply = func([]string) ([]byte, error) { return []byte(`{"windows":null}`), nil }
	if _, err := c.SessionWindows(ctx, "s"); err == nil {
		t.Error("SessionWindows took windows that are not a list")
	}
	fake.Reply = func([]string) ([]byte, error) { return []byte(`{}`), nil }
	if windows, err := c.SessionWindows(ctx, "s"); err != nil || windows != 0 {
		t.Errorf("a session without windows = %d, %v", windows, err)
	}
}

func TestParseEventReadsStatusChangesAndClosedPanes(t *testing.T) {
	status := `{"payload":{"event":{"type":"block_event","payload":{"block_id":"block:1","name":"program_status_changed","payload":{"record":{"state":"working","msg":"Edit","app":"codex","effective_app":null}}}}}}`
	event, ok := rex.ParseEvent([]byte(status))
	if !ok || event.Type != "block_event" || event.Block != "block:1" ||
		event.Name != "program_status_changed" || event.Record == nil ||
		event.Record.State != "working" || *event.Record.Msg != "Edit" || event.Record.EffectiveApp != nil {
		t.Errorf("status event = %+v, %v", event, ok)
	}
	closed, ok := rex.ParseEvent([]byte(`{"payload":{"event":{"type":"block_closed","payload":{"block_id":"block:2"}}}}`))
	if !ok || closed.Type != "block_closed" || closed.Block != "block:2" {
		t.Errorf("closed event = %+v, %v", closed, ok)
	}
	odd, ok := rex.ParseEvent([]byte(`{"payload":{"event":{"type":"block_event","payload":{"block_id":"block:1","name":"resized","payload":{"record":{"msg":"no state"}}}}}}`))
	if !ok || odd.Record != nil {
		t.Errorf("an event whose record does not fit = %+v, %v", odd, ok)
	}
	for _, line := range []string{
		"", "not json", "[]", `{"payload":{}}`,
		`{"payload":{"event":{"type":"window_opened","payload":{"block_id":"block:1"}}}}`,
		`{"payload":{"event":{"type":"block_closed","payload":{}}}}`,
		`{"payload":{"event":{"type":"block_event","payload":{"block_id":"block:1"}}}}`,
	} {
		if event, ok := rex.ParseEvent([]byte(line)); ok {
			t.Errorf("%q parsed as %+v", line, event)
		}
	}
}

// failing is a Rex that fails the way the real one does, through a real process.
type failing struct {
	code    string
	message string
}

func (f failing) Run(ctx context.Context, _ []string) ([]byte, error) {
	script := "echo '" + f.message + "' >&2; exit " + f.code
	return rex.Exec{Program: "sh"}.Run(ctx, []string{"-c", script})
}

func (failing) Stream(context.Context, []string) (io.ReadCloser, error) {
	return nil, errors.New("no stream")
}

// subagents.test.ts: "a pane counts as gone only when Rex says its block is not found" (its
// first half; the worktree half is in internal/worktree).
func TestAPaneCountsAsGoneOnlyWhenRexSaysItsBlockIsNotFound(t *testing.T) {
	ctx := context.Background()
	missing := failing{"3", `Error: block target "block:1" not found`}
	unreachable := failing{"4", "Error: no Rex server is running at /tmp/rex.sock."}
	if rex.BlockExists(ctx, missing, "block:1") {
		t.Error("a block Rex does not find should be gone")
	}
	if !rex.BlockExists(ctx, unreachable, "block:1") {
		t.Error("a block of a Rex that cannot be reached should count as there")
	}
	fake := &rextest.Fake{}
	if !client(fake).BlockExists(ctx, "block:1") {
		t.Error("a block Rex inspects should be there")
	}
	if got := fake.Calls(); !reflect.DeepEqual(got, []string{"block inspect -s block:1 block:1"}) {
		t.Errorf("calls = %q", got)
	}
}

func TestExecStreamsUntilClosed(t *testing.T) {
	stream, err := rex.Exec{Program: "sh"}.Stream(context.Background(), []string{"-c", "echo one; sleep 30"})
	if err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 4)
	if _, err := io.ReadFull(stream, buffer); err != nil || string(buffer) != "one\n" {
		t.Errorf("read %q, %v", buffer, err)
	}
	done := make(chan struct{})
	go func() { stream.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("closing the stream did not stop the program")
	}
}

// A subagent on another of the user's machines: every call is made there, with -S and the
// host in front, and a pane there is given no folder.
func TestCallsOnAnotherMachineNameItFirst(t *testing.T) {
	fake := &rextest.Fake{Reply: func(args []string) ([]byte, error) {
		switch strings.Join(args[2:4], " ") {
		case "run -s":
			return []byte(`{"window_id":"w3","block_ids":["block:3"]}`), nil
		case "session new":
			return []byte(`{"session_id":"s9","initial_windows":[{"block_ids":["block:1"]}]}`), nil
		case "block inspect":
			return []byte(`{"session_id":"s1","block":{"window_id":"w2"}}`), nil
		}
		return nil, nil
	}}
	here := client(fake)
	there := here.On("odyssey")
	if here.On("") != here || there.Block != here.Block {
		t.Error("On changed more than the machine")
	}
	ctx := context.Background()
	command := []string{"claudesaurus", "--agent", "codex-acp"}
	if session, err := there.NewEmptySession(ctx, "Subagents · app"); err != nil || session != "s9" {
		t.Errorf("NewEmptySession = %q, %v", session, err)
	}
	if _, err := there.RunInSession(ctx, "s9", "Fix it", "", nil, command); err != nil {
		t.Error(err)
	}
	if _, _, err := there.NewSession(ctx, "Subagents · app", "Fix it", "", rex.ThemeEnvArgs(theme{}), command); err != nil {
		t.Error(err)
	}
	there.SetBlockTheme(ctx, "block:3", theme{})
	there.FocusPane(ctx, "block:3")
	_ = there.SendEscape(ctx, "block:3")
	_ = there.KillSession(ctx, "s9")
	if _, err := there.Run(ctx, "cp", "-r", "/tmp/local", ":/tmp/remote"); err != nil {
		t.Error(err)
	}
	stream, err := there.Events(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()

	want := []string{
		"-S odyssey session new Subagents · app --json -- true",
		"-S odyssey run -s s9 --focus=false --json --label Fix it -- claudesaurus --agent codex-acp",
		`-S odyssey session new Subagents · app --window Fix it --env CLAUDESAURUS_THEME={"background":[25,23,36]} --json -- claudesaurus --agent codex-acp`,
		`-S odyssey block call -s block:3 -b block:3 set_theme {"background":"#191724"}`,
		"-S odyssey focus -s block:3 block:3",
		"-S odyssey block inspect -s block:3 block:3 --json",
		"-S odyssey do session.select session_id=s1 window_id=w2",
		"-S odyssey send-key -s block:3 -b block:3 escape",
		"-S odyssey session kill s9",
		"-S odyssey cp -r /tmp/local :/tmp/remote",
		"-S odyssey events --all --json",
	}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("calls\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestOpenProjectsPaneSplitsWithTheViewerOnTheProject(t *testing.T) {
	fake := &rextest.Fake{Reply: func([]string) ([]byte, error) { return []byte(`{"block_ids":["block:new"]}`), nil }}
	block, err := client(fake).OpenProjectsPane(context.Background(), "/work", "chan_01abc", nil)
	if err != nil || block != "block:new" {
		t.Fatalf("OpenProjectsPane = %q, %v", block, err)
	}
	want := "split -b block:me --cwd /work --label Claude Projects --json -- /bin/claudesaurus --flag projects chan_01abc"
	if got := fake.Calls(); !reflect.DeepEqual(got, []string{want}) {
		t.Errorf("calls = %q", got)
	}
}
