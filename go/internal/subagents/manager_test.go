package subagents

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
	"github.com/backyardbit/claudesaurus/go/internal/chatsocket/sockettest"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/rex/rextest"
	"github.com/backyardbit/claudesaurus/go/internal/worktree"
)

// The TypeScript has no tests of createSubagents, which needs Rex. These run the manager
// against a fake Rex and check the rex command lines, the texts and the state it keeps.

type registry struct{}

func (registry) ResolveAgentID(name string) string {
	if name == "codex" {
		return "codex-acp"
	}
	return name
}
func (registry) IsSupported(id string) bool { return id != "nope" }
func (registry) UnsupportedAgent(id string) string {
	return "Claudesaurus cannot run " + id + "."
}
func (registry) AgentName(id string) string {
	return map[string]string{"claude-acp": "Claude", "codex-acp": "Codex"}[id]
}

type theme struct{}

func (theme) JSON() string         { return `{"background":[25,23,36]}` }
func (theme) SetThemeArgs() string { return `{"background":"#191724"}` }

// bench is a manager with a fake Rex around it.
type bench struct {
	t       *testing.T
	fake    *rextest.Fake
	manager *Manager

	mu       sync.Mutex
	lists    [][]Subagent
	finished []string
	sent     []string
	sockets  map[string]string
	blocks   int
	windows  int
	status   map[string]string
	missing  map[string]bool
	title    *string
	model    *string
	ceiling  *int
	theme    rex.Theme
}

func newBench(t *testing.T) *bench {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	// The folders the manager makes for its subagents go where the test cleans up, and so does
	// the folder of a chat socket, which must stay short (see sockettest).
	t.Setenv("TMPDIR", sockettest.ShortTempDir(t))
	b := &bench{t: t, sockets: map[string]string{}, status: map[string]string{}, missing: map[string]bool{}}
	b.fake = &rextest.Fake{Reply: b.reply}
	client := &rex.Client{
		Runner:  b.fake,
		Block:   "block:me",
		Command: func() ([]string, error) { return []string{"/bin/claudesaurus", "--flag"}, nil },
	}
	b.manager = New(Options{
		Cwd:          "/w/app",
		Rex:          client,
		Registry:     registry{},
		StatusApp:    statusApp,
		DefaultAgent: func() string { return "claude-acp" },
		CurrentModel: func() *string { b.mu.Lock(); defer b.mu.Unlock(); return b.model },
		ModeCeiling:  func() *int { b.mu.Lock(); defer b.mu.Unlock(); return b.ceiling },
		ChatTitle:    func() *string { b.mu.Lock(); defer b.mu.Unlock(); return b.title },
		Theme:        func() rex.Theme { b.mu.Lock(); defer b.mu.Unlock(); return b.theme },
		OnChange: func(list []Subagent) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.lists = append(b.lists, list)
		},
		OnFinished: func(message string) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.finished = append(b.finished, message)
		},
		SocketOf: func(block string) string { b.mu.Lock(); defer b.mu.Unlock(); return b.sockets[block] },
		Send: func(socket string, message chatsocket.Message) (*string, error) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.sent = append(b.sent, socket+" "+message.Encode())
			return text("Delivered."), nil
		},
	})
	b.manager.delays = delays{
		wake: 60 * time.Millisecond, reconcile: time.Hour, restart: 10 * time.Millisecond, tidy: 10 * time.Millisecond,
	}
	t.Cleanup(b.manager.Dispose)
	return b
}

// reply is the fake Rex: sessions named s1, panes named block:1, block:2, …
func (b *bench) reply(args []string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch args[0] + " " + args[1] {
	case "session new":
		b.blocks++
		return fmt.Appendf(nil, `{"session_id":"s1","initial_windows":[{"block_ids":["block:%d"]}]}`, b.blocks), nil
	case "run -s":
		b.blocks++
		return fmt.Appendf(nil, `{"window_id":"w%d","block_ids":["block:%d"]}`, b.blocks, b.blocks), nil
	case "session inspect":
		return []byte(`{"windows":[` + strings.TrimSuffix(strings.Repeat("{},", b.windows), ",") + `]}`), nil
	case "block inspect":
		if b.missing[args[3]] {
			return nil, &rex.ExitError{Code: 3, Stderr: `Error: block target "` + args[3] + `" not found`}
		}
		if args[3] == "block:me" {
			return []byte(`{"session_id":"mine","block":{"window_id":"w0"}}`), nil
		}
		return []byte(`{"session_id":"s1","block":{"window_id":"w1"}}`), nil
	case "block call":
		if args[len(args)-1] != "program_status" {
			return nil, nil
		}
		if b.missing[args[3]] {
			return nil, &rex.ExitError{Code: 3, Stderr: "not found"}
		}
		if state := b.status[args[3]]; state != "" {
			return []byte(`{"records":[{"state":"` + state + `","app":"codex"}]}`), nil
		}
		return []byte(`{"records":[]}`), nil
	}
	return nil, nil
}

func (b *bench) set(change func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change()
}

func (b *bench) eventually(what string, check func() bool) {
	b.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			b.t.Fatalf("timed out waiting for %s; rex calls:\n%s", what, strings.Join(b.fake.Calls(), "\n"))
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (b *bench) list() []Subagent {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.lists) == 0 {
		return nil
	}
	return b.lists[len(b.lists)-1]
}

func (b *bench) subagent(id string) Subagent {
	for _, s := range b.list() {
		if s.ID == id {
			return s
		}
	}
	return Subagent{}
}

func (b *bench) messages() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.finished)
}

func (b *bench) spawn(request Request) string {
	b.t.Helper()
	answer, err := b.manager.Spawn(request)
	if err != nil {
		b.t.Fatal(err)
	}
	return answer
}

func (b *bench) emitStatus(block, state, message string) {
	b.fake.Emit(`{"payload":{"event":{"type":"block_event","payload":{"block_id":"` + block +
		`","name":"program_status_changed","payload":{"record":{"state":"` + state + `","msg":"` + message + `"}}}}}}`)
}

func (b *bench) emitClosed(block string) {
	b.fake.Emit(`{"payload":{"event":{"type":"block_closed","payload":{"block_id":"` + block + `"}}}}`)
}

func argAfter(args []string, flag string) string {
	if index := slices.Index(args, flag); index >= 0 && index+1 < len(args) {
		return args[index+1]
	}
	return ""
}

func find(calls [][]string, prefix ...string) []string {
	for _, call := range calls {
		if len(call) >= len(prefix) && slices.Equal(call[:len(prefix)], prefix) {
			return call
		}
	}
	return nil
}

func findLast(calls [][]string, prefix ...string) []string {
	slices.Reverse(calls)
	return find(calls, prefix...)
}

func TestSpawnOpensThePaneInANewSessionThenInWindowsOfIt(t *testing.T) {
	b := newBench(t)
	ceiling := 2
	b.set(func() {
		b.title, b.model, b.ceiling, b.theme = text("Fix the  flaky\nlogin test"), text("opus"), &ceiling, theme{}
	})

	answer := b.spawn(Request{Title: "Read the logs", Task: "Find the failure.", Isolation: "shared"})
	want := `Started subagent block:1: Claude is working on "Read the logs" in its own Rex pane. When it finishes, the chat sends you its reply in a <subagent-update> message. Do not wait for it, sleep or poll list_subagents: carry on with other work, and end your turn when none is left.`
	if answer != want {
		t.Errorf("answer = %s", answer)
	}
	created := find(b.fake.Args(), "session", "new")
	resultFile, promptFile := argAfter(created, "--result-file"), argAfter(created, "--prompt-file")
	wantArgs := []string{
		"session", "new", "Subagents · Fix the flaky login test", "--window", "Read the logs",
		"--cwd", "/w/app", "--env", `CLAUDESAURUS_THEME={"background":[25,23,36]}`, "--json", "--",
		"/bin/claudesaurus", "--flag", "--agent", "claude-acp", "--result-file", resultFile,
		"--parent-block", "block:me", "--mode-ceiling", "2", "--prompt-file", promptFile,
		"--model", "opus",
	}
	if !reflect.DeepEqual(created, wantArgs) {
		t.Errorf("session new = %q\nwant %q", created, wantArgs)
	}
	folder := filepath.Dir(resultFile)
	if filepath.Base(resultFile) != "reply.md" || !strings.HasPrefix(filepath.Base(folder), "claudesaurus-subagent-") ||
		filepath.Base(promptFile) != "prompt.md" || filepath.Dir(filepath.Dir(promptFile)) != folder ||
		!strings.HasPrefix(filepath.Base(filepath.Dir(promptFile)), "prompt-") {
		t.Errorf("result file %s, prompt file %s", resultFile, promptFile)
	}
	if prompt, _ := os.ReadFile(promptFile); string(prompt) != "Find the failure." {
		t.Errorf("prompt = %q", prompt)
	}
	first := b.subagent("block:1")
	if first.AgentID != "claude-acp" || first.AgentName != "Claude" || first.Status != Starting ||
		first.Pane == nil || *first.Pane != "block:1" || first.Cwd == nil || *first.Cwd != "/w/app" ||
		first.ResultFile != resultFile || first.Worktree != nil || first.StartedAt == 0 {
		t.Errorf("first = %+v", first)
	}
	b.eventually("the watch on Rex and the first pane's theme and status", func() bool {
		return len(b.fake.Called("events --all --json")) == 1 &&
			len(b.fake.Called(`block call -s block:1 -b block:1 set_theme {"background":"#191724"}`)) == 1 &&
			len(b.fake.Called("block call -s block:1 -b block:1 program_status")) == 1
	})

	// A named agent gets no model of the parent's; the session is reused while Rex knows it.
	b.set(func() { b.windows, b.theme, b.ceiling = 1, nil, nil })
	second := b.spawn(Request{Agent: text("codex"), Title: "Write the docs", Task: "Document it.", Isolation: "shared"})
	if !strings.HasPrefix(second, `Started subagent block:2: Codex is working on "Write the docs"`) {
		t.Errorf("answer = %s", second)
	}
	run := find(b.fake.Args(), "run")
	wantRun := []string{
		"run", "-s", "s1", "--focus=false", "--json", "--label", "Write the docs", "--cwd", "/w/app",
		"--", "/bin/claudesaurus", "--flag", "--agent", "codex-acp", "--result-file",
		argAfter(run, "--result-file"), "--parent-block", "block:me", "--prompt-file", argAfter(run, "--prompt-file"),
	}
	if !reflect.DeepEqual(run, wantRun) {
		t.Errorf("run = %q\nwant %q", run, wantRun)
	}
	if got := b.fake.Called("window rename"); !reflect.DeepEqual(got, []string{"window rename -s s1 w2 Write the docs"}) {
		t.Errorf("window rename = %q", got)
	}
	if got := b.fake.Called("session inspect"); !reflect.DeepEqual(got, []string{"session inspect s1 --json"}) {
		t.Errorf("session inspect = %q", got)
	}

	// A model named for the subagent wins, also over a named agent.
	b.spawn(Request{Agent: text("codex"), Title: "Third", Task: "x", Model: text("gpt-6"), Isolation: "shared"})
	third := findLast(b.fake.Args(), "run")
	if argAfter(third, "--model") != "gpt-6" || argAfter(third, "--agent") != "codex-acp" {
		t.Errorf("third run = %q", third)
	}

	b.manager.Retitle()
	b.eventually("the session's new name", func() bool {
		return len(b.fake.Called("session rename s1 Subagents · Fix the flaky login test")) == 1
	})
	if got := len(b.list()); got != 3 {
		t.Errorf("%d subagents, want 3", got)
	}
}

func TestSpawnRefusesAnAgentItCannotRunAndAChatOutsideRex(t *testing.T) {
	b := newBench(t)
	if _, err := b.manager.Spawn(Request{Agent: text("nope"), Title: "t", Task: "x"}); err == nil ||
		err.Error() != "Claudesaurus cannot run nope." {
		t.Errorf("err = %v", err)
	}
	b.manager.options.Rex.Block = ""
	_, err := b.manager.Spawn(Request{Title: "t", Task: "x"})
	if err == nil || err.Error() != "Subagents need Claudesaurus running in Rex." {
		t.Errorf("err = %v", err)
	}
	b.manager.options.Rex.Block = "block:me"
	b.manager.options.Rex.Command = func() ([]string, error) { return nil, rex.ErrNoCommand }
	if _, err := b.manager.Spawn(Request{Title: "t", Task: "x"}); !errors.Is(err, rex.ErrNoCommand) {
		t.Errorf("err = %v", err)
	}
	b.manager.options.Rex.Command = func() ([]string, error) { return []string{"claudesaurus"}, nil }
	b.fake.Reply = func([]string) ([]byte, error) {
		return []byte(`{"session_id":"s1","initial_windows":[]}`), nil
	}
	if _, err := b.manager.Spawn(Request{Title: "t", Task: "x"}); err == nil ||
		err.Error() != "Rex opened no pane for the subagent." {
		t.Errorf("err = %v", err)
	}
	if b.list() != nil {
		t.Errorf("a spawn that failed left %+v", b.list())
	}
}

func TestTheAgentIsToldWhenASubagentFinishesBlocksOrCloses(t *testing.T) {
	b := newBench(t)
	b.spawn(Request{Title: "One", Task: "x", Isolation: "shared"})
	b.spawn(Request{Agent: text("codex"), Title: "Two", Task: "x", Isolation: "shared"})
	b.spawn(Request{Agent: text("codex"), Title: "Three", Task: "x", Isolation: "shared"})
	one := b.subagent("block:1")
	b.eventually("the watch on Rex", func() bool { return len(b.fake.Called("events")) == 1 })

	b.emitStatus("block:1", "idle", "")
	b.emitStatus("block:1", "working", "Bash")
	b.eventually("the first to work", func() bool { return b.subagent("block:1").Status == Working })
	if got := b.subagent("block:1"); got.Activity == nil || *got.Activity != "Bash" || !got.SeenWork {
		t.Errorf("working = %+v", got)
	}
	long := strings.Repeat("é", 130)
	if err := os.WriteFile(one.ResultFile, []byte("\n"+long+"\nSecond line.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.emitStatus("block:1", "idle", "")
	b.emitStatus("block:2", "blocked", "Run pnpm test")
	b.emitClosed("block:3")
	b.eventually("a message to the agent", func() bool { return len(b.messages()) == 1 })

	done := b.subagent("block:1")
	if done.Status != Done || done.EndedAt == nil || done.Activity == nil || *done.Activity != strings.Repeat("é", 120) {
		t.Errorf("done = %+v", done)
	}
	want := "<subagent-update>\n" +
		"Subagent \"One\" (Claude, block:1) finished. Its last reply:\n\n" + long + "\nSecond line." +
		"\n\n---\n\n" +
		"Subagent \"Two\" (Codex, block:2) is waiting on a permission prompt. It asks: Run pnpm test. Only the user can answer it, in the subagent's pane, so tell them that \"Two\" needs them; the chat shows them where, so do not give its id." +
		"\n\n---\n\n" +
		"Subagent \"Three\" (Codex, block:3) was closed before it finished. It sent no reply." +
		"\n</subagent-update>"
	if got := b.messages()[0]; got != want {
		t.Errorf("message =\n%s\nwant\n%s", got, want)
	}

	// The session stays while a subagent is live, and goes once the last pane closes.
	time.Sleep(30 * time.Millisecond)
	if got := b.fake.Called("session kill"); got != nil {
		t.Errorf("the session was killed while a subagent was live: %q", got)
	}
	b.emitClosed("block:2")
	b.eventually("the empty session to go", func() bool { return len(b.fake.Called("session kill s1")) == 1 })
	b.eventually("a second message", func() bool { return len(b.messages()) == 2 })
	if got := b.messages()[1]; !strings.Contains(got, `Subagent "Two" (Codex, block:2) was closed before it finished.`) {
		t.Errorf("message = %s", got)
	}

	describe := b.manager.Describe()
	wantDescribe := "- One (Claude, done) block:1\n  Last reply:\n    " + long + "\n    Second line.\n" +
		"- Two (Codex, closed) block:2\n" +
		"- Three (Codex, closed) block:3"
	if describe != wantDescribe {
		t.Errorf("Describe =\n%s\nwant\n%s", describe, wantDescribe)
	}
}

func TestAStartingSubagentWhosePaneAlreadyWorksIsSeenByTheFirstCheck(t *testing.T) {
	b := newBench(t)
	if got := b.manager.Describe(); got != "This chat has started no subagents." {
		t.Errorf("Describe = %q", got)
	}
	b.set(func() { b.status["block:1"] = "working" })
	b.spawn(Request{Agent: text("codex"), Title: "One", Task: "x", Isolation: "shared"})
	b.eventually("the first check", func() bool { return b.subagent("block:1").Status == Working })

	// A pane that stops answering counts as closed, and the agent hears of it.
	b.set(func() { b.missing["block:1"] = true })
	b.manager.checkLive()
	b.eventually("the closed pane", func() bool { return b.subagent("block:1").Status == Closed })
	b.eventually("a message", func() bool { return len(b.messages()) == 1 })
}

func TestCancelStopsTheTurnAndIgnoresThePaneUntilItsTurnIsOver(t *testing.T) {
	b := newBench(t)
	b.spawn(Request{Title: "One", Task: "x", Isolation: "shared"})
	b.eventually("the watch on Rex", func() bool { return len(b.fake.Called("events")) == 1 })
	b.emitStatus("block:1", "working", "Bash")
	b.eventually("work", func() bool { return b.subagent("block:1").Status == Working })

	if _, err := b.manager.Cancel("block:9"); err == nil || err.Error() != "This chat started no subagent block:9." {
		t.Errorf("err = %v", err)
	}
	answer, err := b.manager.Cancel("block:1")
	if err != nil || answer != `Stopped "One". Its pane closes by itself. message_subagent starts it again where it left off.` {
		t.Errorf("Cancel = %q, %v", answer, err)
	}
	if got := b.subagent("block:1"); got.Status != Cancelled || got.EndedAt == nil {
		t.Errorf("cancelled = %+v", got)
	}
	b.eventually("Escape in the pane", func() bool {
		return len(b.fake.Called("send-key -s block:1 -b block:1 escape")) == 1
	})
	again, _ := b.manager.Cancel("block:1")
	if again != `Subagent "One" is cancelled, so there was nothing to stop.` {
		t.Errorf("Cancel again = %q", again)
	}

	// What the pane reports while it stops is not a new turn; what it reports after is.
	b.emitStatus("block:1", "working", "Stopping")
	b.emitStatus("block:1", "idle", "")
	b.emitStatus("block:1", "working", "Edit")
	b.eventually("a new turn", func() bool { return b.subagent("block:1").Status == Working })
	if got := b.subagent("block:1"); got.Activity == nil || *got.Activity != "Edit" {
		t.Errorf("after the stop: %+v", got)
	}
	time.Sleep(120 * time.Millisecond)
	if got := b.messages(); got != nil {
		t.Errorf("the agent was told of a subagent it cancelled: %q", got)
	}
}

func TestStopThisTurnStopsOnlyTheSubagentsStartedSinceTheTurnBegan(t *testing.T) {
	b := newBench(t)
	b.spawn(Request{Title: "Earlier", Task: "x", Isolation: "shared"})
	b.manager.TurnStarted()
	b.set(func() { b.windows = 1 })
	b.spawn(Request{Title: "This turn", Task: "x", Isolation: "shared"})
	b.manager.StopThisTurn()
	if earlier, now := b.subagent("block:1"), b.subagent("block:2"); earlier.Status != Starting || now.Status != Cancelled {
		t.Errorf("earlier %s, this turn %s", earlier.Status, now.Status)
	}
	b.eventually("Escape in the pane", func() bool { return len(b.fake.Called("send-key -s block:2")) == 1 })
	if got := b.fake.Called("send-key -s block:1"); got != nil {
		t.Errorf("the earlier subagent was stopped: %q", got)
	}
}

func TestASubagentsQuestionReachesTheAgentAndItsAnswerTheSubagent(t *testing.T) {
	b := newBench(t)
	b.spawn(Request{Agent: text("codex"), Title: "One", Task: "x", Isolation: "shared"})
	b.eventually("the watch on Rex", func() bool { return len(b.fake.Called("events")) == 1 })
	b.emitStatus("block:1", "working", "Read")
	b.eventually("work", func() bool { return b.subagent("block:1").Status == Working })

	if _, err := b.manager.ReceiveQuestion("block:9", "Which?"); err == nil ||
		err.Error() != "The agent that started you no longer lists you as its subagent." {
		t.Errorf("err = %v", err)
	}
	answer, err := b.manager.ReceiveQuestion("block:1", "Which file?")
	if err != nil || answer != "Your question went to the agent that started you. Its answer will come as a message wrapped in <parent-message>. Carry on with work that does not depend on the answer, then end your turn; do not sleep or poll." {
		t.Errorf("ReceiveQuestion = %q, %v", answer, err)
	}
	asking := b.subagent("block:1")
	if asking.Status != Asking || asking.Question == nil || *asking.Question != "Which file?" || *asking.Activity != "Which file?" {
		t.Errorf("asking = %+v", asking)
	}
	b.emitStatus("block:1", "idle", "")
	b.eventually("the question", func() bool { return len(b.messages()) == 1 })
	wantMessage := "<subagent-update>\nSubagent \"One\" (Codex, block:1) asks:\n\nWhich file?\n\nAnswer it with message_subagent and its id when the answer follows from the task, this conversation or what you know; otherwise ask the user and pass their answer on.\n</subagent-update>"
	if got := b.messages()[0]; got != wantMessage {
		t.Errorf("message = %s", got)
	}
	if got := b.subagent("block:1").Status; got != Asking {
		t.Errorf("after idle: %s", got)
	}
	if got := b.manager.Describe(); got != "- One (Codex, asking) block:1\n  Asks you: Which file?" {
		t.Errorf("Describe = %q", got)
	}

	if _, err := b.manager.Message("block:9", "x"); err == nil || err.Error() != "This chat started no subagent block:9." {
		t.Errorf("err = %v", err)
	}
	b.set(func() { b.sockets["block:1"] = "/tmp/one.sock" })
	sent, err := b.manager.Message("block:1", "The second.")
	if err != nil || sent != `Sent to "One". When it finishes the turn this starts, its reply comes to you in a <subagent-update> message; do not wait for it.` {
		t.Errorf("Message = %q, %v", sent, err)
	}
	b.mu.Lock()
	wire := slices.Clone(b.sent)
	b.mu.Unlock()
	if !reflect.DeepEqual(wire, []string{`/tmp/one.sock {"type":"parentMessage","text":"The second."}`}) {
		t.Errorf("sent %q", wire)
	}
	if got := b.subagent("block:1"); got.Status != Working || got.Question != nil || !got.SeenWork || got.EndedAt != nil {
		t.Errorf("answered = %+v", got)
	}
}

func TestAMessageReopensAFinishedSubagentWhereItLeftOff(t *testing.T) {
	b := newBench(t)
	b.spawn(Request{Agent: text("codex"), Title: "One", Task: "x", Isolation: "shared"})
	one := b.subagent("block:1")
	b.eventually("the watch on Rex", func() bool { return len(b.fake.Called("events")) == 1 })
	b.emitStatus("block:1", "working", "Read")
	b.emitStatus("block:1", "done", "")
	b.eventually("the end of the turn", func() bool { return b.subagent("block:1").Status == Done })

	if _, err := b.manager.Message("block:1", "More."); err == nil ||
		err.Error() != `"One" is no longer running and cannot be reopened.` {
		t.Errorf("without a session to resume: err = %v", err)
	}
	if err := os.WriteFile(SessionFile(one.ResultFile), []byte("session-7"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.set(func() { b.windows = 1 })
	if _, err := b.manager.Message("block:1", "More."); err != nil {
		t.Fatal(err)
	}
	run := find(b.fake.Args(), "run")
	promptFile := argAfter(run, "--prompt-file")
	want := []string{
		"run", "-s", "s1", "--focus=false", "--json", "--label", "One", "--cwd", "/w/app", "--",
		"/bin/claudesaurus", "--flag", "--agent", "codex-acp", "--result-file", one.ResultFile,
		"--parent-block", "block:me", "--resume", "session-7", "--prompt-file", promptFile,
	}
	if !reflect.DeepEqual(run, want) {
		t.Errorf("run = %q\nwant %q", run, want)
	}
	if prompt, _ := os.ReadFile(promptFile); string(prompt) != "<parent-message>\nMore.\n</parent-message>" {
		t.Errorf("prompt = %q", prompt)
	}
	reopened := b.subagent("block:1")
	if reopened.Status != Starting || reopened.SeenWork || reopened.EndedAt != nil || *reopened.Pane != "block:2" {
		t.Errorf("reopened = %+v", reopened)
	}

	// The subagent now lives in its new pane: its events, and a closed chat, are found there.
	b.emitStatus("block:2", "working", "Edit")
	b.eventually("work in the new pane", func() bool { return b.subagent("block:1").Status == Working })
	b.emitClosed("block:2")
	b.eventually("the closed pane", func() bool { return b.subagent("block:1").Status == Closed })
	if _, err := b.manager.Message("block:1", "More."); err == nil ||
		err.Error() != `"One" is no longer running, so it cannot get messages.` {
		t.Errorf("a closed subagent: err = %v", err)
	}
}

func TestFocusBringsThePaneToTheFrontAndRethemeRecoloursTheLiveOnes(t *testing.T) {
	b := newBench(t)
	b.spawn(Request{Title: "One", Task: "x", Isolation: "shared"})
	b.manager.Focus("block:9")
	b.manager.Focus("block:1")
	b.eventually("the pane in front", func() bool {
		return len(b.fake.Called("do session.select session_id=s1 window_id=w1")) == 1
	})
	for _, call := range []string{"block inspect -s block:1 block:1", "focus -s block:1 block:1"} {
		if !slices.Contains(b.fake.Calls(), call) {
			t.Errorf("no call %q", call)
		}
	}
	b.manager.Retheme(theme{})
	b.eventually("the new colours", func() bool {
		return len(b.fake.Called(`block call -s block:1 -b block:1 set_theme {"background":"#191724"}`)) == 1
	})
}

func TestRestoreTakesAStoredListAndFindsItsSession(t *testing.T) {
	b := newBench(t)
	live := started
	live.Status, live.SeenWork = Working, true
	gone := started
	gone.ID, gone.Status = "block:2", Working
	closed := started
	closed.ID, closed.Status = "block:3", Closed
	b.set(func() {
		b.status["block:1"] = "working"
		b.missing["block:2"] = true
		b.windows = 1
	})
	b.manager.Restore([]Subagent{closed, gone, live})
	b.eventually("the pane that is gone", func() bool { return b.subagent("block:2").Status == Closed })
	b.eventually("the stored subagents' session", func() bool {
		b.manager.mu.Lock()
		defer b.manager.mu.Unlock()
		return b.manager.sessions[""] == "s1"
	})
	if got := b.fake.Called("block inspect -s block:3"); got != nil {
		t.Errorf("a closed subagent's pane was looked for: %q", got)
	}
	time.Sleep(120 * time.Millisecond)
	if got := b.messages(); got != nil {
		t.Errorf("the agent was told of what it restored: %q", got)
	}
	// The next subagent joins that session.
	b.set(func() { b.blocks = 10 })
	b.spawn(Request{Title: "Next", Task: "x", Isolation: "shared"})
	if find(b.fake.Args(), "run", "-s", "s1") == nil || find(b.fake.Args(), "session", "new") != nil {
		t.Errorf("the next subagent did not join the session:\n%s", strings.Join(b.fake.Calls(), "\n"))
	}
}

func TestTheWatchOnRexStartsOverWhenItEndsAndStopsWhenDisposed(t *testing.T) {
	b := newBench(t)
	b.set(func() { b.status["block:1"] = "working" })
	b.spawn(Request{Agent: text("codex"), Title: "One", Task: "x", Isolation: "shared"})
	b.eventually("the watch on Rex", func() bool { return len(b.fake.Called("events")) == 1 })
	b.manager.mu.Lock()
	watcher := b.manager.watchers[""]
	b.manager.mu.Unlock()
	watcher.Close()
	b.eventually("a new watch, and a check of the live panes", func() bool {
		return len(b.fake.Called("events")) == 2 && len(b.fake.Called("block call -s block:1 -b block:1 program_status")) >= 2
	})
	b.manager.Dispose()
	time.Sleep(40 * time.Millisecond)
	if got := len(b.fake.Called("events")); got != 2 {
		t.Errorf("%d watches after dispose, want 2", got)
	}
}

func TestAWorktreeSubagentWorksInAWorktreeOfThePoolAndIsListedAsItsPane(t *testing.T) {
	b := newBench(t)
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "first"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	b.manager.options.Cwd = repo
	answer := b.spawn(Request{Title: "Fix the tests", Task: "x", Isolation: "worktree"})
	one := b.subagent("block:1")
	if one.Worktree == nil || !strings.HasPrefix(one.Worktree.Branch, "claudesaurus/fix-the-tests-") ||
		*one.Cwd != one.Worktree.Path {
		t.Fatalf("subagent = %+v", one)
	}
	where := " It works in the git worktree " + one.Worktree.Path + " on branch " + one.Worktree.Branch + ", made from HEAD, so uncommitted changes are not there."
	if !strings.Contains(answer, `in its own Rex pane.`+where+" When it finishes") {
		t.Errorf("answer = %s", answer)
	}
	if argAfter(find(b.fake.Args(), "session", "new"), "--cwd") != one.Worktree.Path {
		t.Errorf("the pane was not opened in the worktree:\n%s", strings.Join(b.fake.Calls(), "\n"))
	}
	if panes, _ := os.ReadFile(worktree.PaneFile(one.Worktree.Path)); string(panes) != "block:1\n" {
		t.Errorf("pane file = %q", panes)
	}
	if got := InfoOf(one).Branch; got == nil || *got != one.Worktree.Branch {
		t.Errorf("info branch = %v", got)
	}

	b.manager.options.Cwd = t.TempDir()
	_, err = b.manager.Spawn(Request{Title: "Fix the tests", Task: "x", Isolation: "worktree"})
	if err == nil || err.Error() != "isolation: worktree needs the chat's folder to be in a git repository." {
		t.Errorf("outside a repository: err = %v", err)
	}
}

func TestOnChangeMayCallBackIntoTheManager(t *testing.T) {
	b := newBench(t)
	var described []string
	inner := b.manager.options.OnChange
	b.manager.options.OnChange = func(list []Subagent) {
		inner(list)
		described = append(described, b.manager.Describe())
	}
	b.spawn(Request{Title: "One", Task: "x", Isolation: "shared"})
	if !reflect.DeepEqual(described, []string{"- One (Claude, starting) block:1"}) {
		t.Errorf("described = %q", described)
	}
}

func TestTheChatSocketsMessagesGoToTheManagerOrTheChat(t *testing.T) {
	b := newBench(t)
	var celebrated []*int64
	var got []string
	asked := 0
	chat := Chat{
		Celebrate: func(pr *int64) { celebrated = append(celebrated, pr) },
		WaitForBackground: func(ids []string, waiting bool) (string, error) {
			return fmt.Sprintf("Waiting on %s (%v).", strings.Join(ids, ", "), waiting), nil
		},
		Asked:         func() { asked++ },
		ParentMessage: func(wrapped string) { got = append(got, wrapped) },
		Draft:         func(text string) { got = append(got, "draft: "+text) },
	}
	socket := chatsocket.New(b.manager.Handler(chat))
	t.Cleanup(socket.Close)
	path, err := socket.Path()
	if err != nil {
		t.Fatal(err)
	}
	send := func(message chatsocket.Message) string {
		t.Helper()
		answer, err := chatsocket.Send(path, message)
		switch {
		case err != nil:
			return "refused: " + err.Error()
		case answer == nil:
			return "ok"
		}
		return *answer
	}
	pr := int64(64)
	cases := []struct {
		message chatsocket.Message
		want    string
	}{
		{chatsocket.Message{Type: chatsocket.Celebrate, PR: &pr}, "ok"},
		{chatsocket.Message{Type: chatsocket.Draft, Text: "Look at this"}, "ok"},
		{chatsocket.Message{Type: chatsocket.ParentMessage, Text: "The second."}, "Delivered."},
		{chatsocket.Message{Type: chatsocket.ListSubagents}, "This chat has started no subagents."},
		{chatsocket.Message{Type: chatsocket.WaitForBackground, IDs: []string{"a", "b"}, Waiting: true}, "Waiting on a, b (true)."},
		{chatsocket.Message{Type: chatsocket.CancelSubagent, ID: "block:9"}, "refused: This chat started no subagent block:9."},
		{chatsocket.Message{Type: chatsocket.MessageSubagent, ID: "block:9", Text: "x"}, "refused: This chat started no subagent block:9."},
		{
			chatsocket.Message{Type: chatsocket.SubagentQuestion, From: "block:9", Question: "Which?"},
			"refused: The agent that started you no longer lists you as its subagent.",
		},
		{chatsocket.Message{Type: chatsocket.AskParent, Question: "Which?"}, "refused: You were not started as a subagent."},
		{
			chatsocket.Message{Type: chatsocket.SpawnSubagent, Agent: text("codex"), Title: "One", Task: "x", Isolation: "shared"},
			`Started subagent block:1: Codex is working on "One" in its own Rex pane. When it finishes, the chat sends you its reply in a <subagent-update> message. Do not wait for it, sleep or poll list_subagents: carry on with other work, and end your turn when none is left.`,
		},
		{chatsocket.Message{Type: chatsocket.ListSubagents}, "- One (Codex, starting) block:1"},
	}
	for _, c := range cases {
		if got := send(c.message); got != c.want {
			t.Errorf("%s answered %q, want %q", c.message.Encode(), got, c.want)
		}
	}
	if len(celebrated) != 1 || *celebrated[0] != 64 {
		t.Errorf("celebrated %v", celebrated)
	}
	if !reflect.DeepEqual(got, []string{"draft: Look at this", "<parent-message>\nThe second.\n</parent-message>"}) {
		t.Errorf("the chat got %q", got)
	}

	// A subagent's question goes to the chat that started it, here this same chat.
	chat.ParentBlock = "block:me"
	b.manager.options.Rex.Block = "block:1"
	chatsocket.Publish("block:me", path)
	child := chatsocket.New(b.manager.Handler(chat))
	t.Cleanup(child.Close)
	childPath, err := child.Path()
	if err != nil {
		t.Fatal(err)
	}
	answer, err := chatsocket.Send(childPath, chatsocket.Message{Type: chatsocket.AskParent, Question: "Which file?"})
	if err != nil || answer == nil || !strings.HasPrefix(*answer, "Your question went to the agent that started you.") {
		t.Errorf("ask_parent answered %v, %v", answer, err)
	}
	if asked != 1 {
		t.Errorf("asked = %d", asked)
	}
	if got := b.subagent("block:1"); got.Status != Asking || got.Question == nil || *got.Question != "Which file?" {
		t.Errorf("the subagent that asked = %+v", got)
	}
}
