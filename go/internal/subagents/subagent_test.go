package subagents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/worktree"
)

// These are the cases of src/main/subagents.test.ts that are about a subagent's state, each
// named after the TypeScript test. Its worktree cases are in internal/worktree.

func text(value string) *string { return &value }

var started = Subagent{
	ID:         "block:1",
	AgentID:    "codex-acp",
	AgentName:  "Codex",
	Title:      "Fix the tests",
	Status:     Starting,
	ResultFile: "/tmp/reply.md",
}

type report struct {
	state   string
	message *string
}

func replay(steps ...report) Subagent {
	subagent := started
	for index, step := range steps {
		subagent, _ = ApplyPaneStatus(subagent, step.state, step.message, int64(index+1))
	}
	return subagent
}

func TestAnIdlePaneBeforeTheFirstTurnIsStillStarting(t *testing.T) {
	if got := replay(report{"idle", nil}).Status; got != Starting {
		t.Errorf("status = %s", got)
	}
}

func TestATurnThatEndsFinishesTheSubagentWhetherThePaneWasFocusedOrNot(t *testing.T) {
	unfocused := replay(report{"working", text("Bash")}, report{"idle", nil})
	if unfocused.Status != Done || unfocused.EndedAt == nil || *unfocused.EndedAt != 2 {
		t.Errorf("after idle: %+v", unfocused)
	}
	if focused := replay(report{"working", text("Bash")}, report{"done", text("Title")}); focused.Status != Done {
		t.Errorf("after done: %+v", focused)
	}
}

func TestAPermissionPromptKeepsItLiveAndShowsWhatItAsks(t *testing.T) {
	blocked := replay(report{"working", text("Read")}, report{"blocked", text("Run pnpm test")})
	if blocked.Status != Blocked || blocked.Activity == nil || *blocked.Activity != "Run pnpm test" {
		t.Errorf("blocked = %+v", blocked)
	}
	if !blocked.IsLive() {
		t.Error("a blocked subagent should be live")
	}
}

func TestAnotherTurnInThePaneMakesItLiveAgain(t *testing.T) {
	again := replay(report{"working", nil}, report{"idle", nil}, report{"working", text("Edit")})
	if again.Status != Working || again.EndedAt != nil {
		t.Errorf("again = %+v", again)
	}
}

func TestAnErrorFailsIt(t *testing.T) {
	if failed := replay(report{"error", text("Codex stopped")}); failed.Status != Failed {
		t.Errorf("failed = %+v", failed)
	}
}

func TestClosingThePaneEndsALiveSubagentButKeepsAFinishedOne(t *testing.T) {
	if closed, _ := ApplyPaneClosed(replay(report{"working", nil}), 9); closed.Status != Closed {
		t.Errorf("closed = %+v", closed)
	}
	done := replay(report{"working", nil}, report{"idle", nil})
	if kept, changed := ApplyPaneClosed(done, 9); changed || !reflect.DeepEqual(kept, done) {
		t.Errorf("a finished subagent changed: %+v", kept)
	}
}

func TestACancelledSubagentStaysStoppedWhenItsPaneGoesIdleAndLivesAgainIfWorkedOn(t *testing.T) {
	cancelled := replay(report{"working", nil})
	at := int64(3)
	cancelled.Status, cancelled.EndedAt = Cancelled, &at
	if same, changed := ApplyPaneStatus(cancelled, "idle", nil, 4); changed || !reflect.DeepEqual(same, cancelled) {
		t.Errorf("a cancelled subagent changed: %+v", same)
	}
	if again, _ := ApplyPaneStatus(cancelled, "working", text("Edit"), 5); again.Status != Working {
		t.Errorf("again = %+v", again)
	}
}

func TestTheUpdateSaysWhoWaitsOnAPromptAndWhereAWorktreeSubagentsChangesAre(t *testing.T) {
	blocked := replay(report{"working", nil}, report{"blocked", text("Run pnpm test")})
	done := replay(report{"working", nil}, report{"idle", nil})
	done.Worktree = &worktree.Worktree{Path: "/w/repo-fix-1a2b", Branch: "claudesaurus/fix-1a2b"}
	message := UpdateMessage([]Update{{Subagent: blocked}, {Subagent: done, Reply: "Fixed."}})
	for _, part := range []string{
		"is waiting on a permission prompt. It asks: Run pnpm test.",
		"on branch claudesaurus/fix-1a2b",
		"Fixed.",
	} {
		if !strings.Contains(message, part) {
			t.Errorf("the update lacks %q:\n%s", part, message)
		}
	}
}

func TestTheSubagentsRexTabIsNamedAfterTheChatThatStartedThem(t *testing.T) {
	cases := []struct {
		title *string
		cwd   string
		want  string
	}{
		{text("Fix the flaky login test"), "/w/app", "Subagents · Fix the flaky login test"},
		{nil, "/w/app", "Subagents · app"},
		{text("  "), "/w/app", "Subagents · app"},
		{
			text("Move every subagent of a session into a tab named after it"), "/w",
			"Subagents · Move every subagent of a session into a…",
		},
	}
	for _, c := range cases {
		if got := SessionName(c.title, c.cwd); got != c.want {
			t.Errorf("SessionName = %q, want %q", got, c.want)
		}
	}
}

func TestASavedListDropsTheCommandsThatWatchCommandUsedToRun(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	folder := filepath.Join(state, "claudesaurus", "subagents")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	// What JSON.stringify([started, command]) writes in the TypeScript test.
	entry := `{"id":"block:1","agentId":"codex-acp","agentName":"Codex","title":"Fix the tests","status":"starting","activity":null,"startedAt":0,"endedAt":null,"resultFile":"/tmp/reply.md","seenWork":false,"worktree":null,"question":null,"pane":null,"cwd":null}`
	command := strings.Replace(strings.Replace(entry, `"block:1"`, `"block:2"`, 1), `"codex-acp"`, `"shell"`, 1)
	command = strings.TrimSuffix(command, "}") + `,"kind":"command"}`
	if err := os.WriteFile(filepath.Join(folder, "s1.json"), []byte("["+entry+","+command+"]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Load("s1"); !reflect.DeepEqual(got, []Subagent{started}) {
		t.Errorf("Load = %+v", got)
	}
}

func TestASubagentThatAskedAndThenWentIdleIsAskingNotDoneUntilItGetsAnAnswer(t *testing.T) {
	working := replay(report{"working", nil})
	asked := working
	asked.Question, asked.Status = text("Which file?"), Asking
	idle, _ := ApplyPaneStatus(asked, "idle", nil, 9)
	if idle.Status != Asking || idle.EndedAt != nil {
		t.Errorf("idle = %+v", idle)
	}
	if !idle.IsLive() {
		t.Error("a subagent that asks should be live")
	}
	answered := asked
	answered.Question, answered.Status = nil, Working
	if done, _ := ApplyPaneStatus(answered, "idle", nil, 10); done.Status != Done {
		t.Errorf("done = %+v", done)
	}
	message := UpdateMessage([]Update{{Subagent: asked}})
	if want := "Subagent \"Fix the tests\" (Codex, block:1) asks:\n\nWhich file?"; !strings.Contains(message, want) {
		t.Errorf("the update lacks %q:\n%s", want, message)
	}
}

func TestDoneFinishesAStartingSubagentEvenIfTheWorkingEventWasMissed(t *testing.T) {
	done := replay(report{"done", text("Finished")})
	if done.Status != Done || !done.SeenWork || done.EndedAt == nil || *done.EndedAt != 1 {
		t.Errorf("done = %+v", done)
	}
}

func statusApp(agentID string) string {
	return map[string]string{"claude-acp": "claude-code", "codex-acp": "codex"}[agentID]
}

func TestPickStatusRecordPrefersTheMatchingAgentAppRecordOrTheLatestUpdatedAt(t *testing.T) {
	matching := PickStatusRecord([]rex.StatusRecord{
		{App: text("shell"), State: "idle", UpdatedAt: text("2026-12-09T10:00:10Z")},
		{App: text("claude-code"), State: "working", Msg: text("Read"), UpdatedAt: text("2026-12-09T10:00:05Z")},
	}, "claude-acp", statusApp)
	if matching == nil || *matching.App != "claude-code" || matching.State != "working" || *matching.Msg != "Read" {
		t.Errorf("matching = %+v", matching)
	}
	latest := PickStatusRecord([]rex.StatusRecord{
		{App: text("other"), State: "idle", UpdatedAt: text("2026-12-09T10:00:10Z")},
		{App: text("newer"), State: "done", UpdatedAt: text("2026-12-09T10:00:25Z")},
	}, "codex-acp", statusApp)
	if latest == nil || *latest.App != "newer" || latest.State != "done" {
		t.Errorf("latest = %+v", latest)
	}
}

// The cases below have no TypeScript test; they pin down what the port must keep.

func TestPickStatusRecordSkipsDatesItCannotReadAndTakesTheLaterOfATie(t *testing.T) {
	if PickStatusRecord(nil, "codex-acp", statusApp) != nil {
		t.Error("no records should pick none")
	}
	picked := PickStatusRecord([]rex.StatusRecord{
		{State: "a", EffectiveApp: text("codex"), App: text("shell"), UpdatedAt: text("2026-12-09T10:00:10.500Z")},
		{State: "b", App: text("codex"), UpdatedAt: text("yesterday")},
		{State: "c", App: text("codex")},
		{State: "d", App: text("codex"), UpdatedAt: text("2026-12-09T11:00:10.500+01:00")},
		{State: "e", App: text("shell"), UpdatedAt: text("2027-01-01T00:00:00Z")},
	}, "codex-acp", statusApp)
	if picked == nil || picked.State != "d" {
		t.Errorf("picked = %+v", picked)
	}
	undated := PickStatusRecord([]rex.StatusRecord{{State: "a"}, {State: "b"}}, "codex-acp", statusApp)
	if undated == nil || undated.State != "a" {
		t.Errorf("undated = %+v", undated)
	}
}

func TestTheUpdateTextsAreTheTypeScriptOnes(t *testing.T) {
	done := replay(report{"working", nil}, report{"idle", nil})
	failed := replay(report{"error", text("Codex stopped")})
	closed, _ := ApplyPaneClosed(replay(report{"working", nil}), 9)
	blocked := replay(report{"blocked", nil})
	want := "<subagent-update>\n" +
		"Subagent \"Fix the tests\" (Codex, block:1) finished. Its last reply:\n\nAll green." +
		"\n\n---\n\n" +
		"Subagent \"Fix the tests\" (Codex, block:1) failed (Codex stopped). It sent no reply." +
		"\n\n---\n\n" +
		"Subagent \"Fix the tests\" (Codex, block:1) was closed before it finished. It sent no reply." +
		"\n\n---\n\n" +
		"Subagent \"Fix the tests\" (Codex, block:1) is waiting on a permission prompt. Only the user can answer it, in the subagent's pane, so tell them that \"Fix the tests\" needs them; the chat shows them where, so do not give its id." +
		"\n</subagent-update>"
	got := UpdateMessage([]Update{{Subagent: done, Reply: "All green."}, {Subagent: failed}, {Subagent: closed}, {Subagent: blocked}})
	if got != want {
		t.Errorf("UpdateMessage =\n%s\nwant\n%s", got, want)
	}
	if got := ParentMessage("Use the second."); got != "<parent-message>\nUse the second.\n</parent-message>" {
		t.Errorf("ParentMessage = %q", got)
	}
}

func TestAStoredListIsWrittenAsTheTypeScriptWritesItAndReadStrictly(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	file := filepath.Join(state, "claudesaurus", "subagents", "session_1-a.json")

	Save("session/1-a", nil)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("an empty list was saved for a session that had none: %v", err)
	}

	ended := int64(20)
	worked := started
	worked.Status, worked.Activity, worked.StartedAt, worked.EndedAt = Done, text("a <b> & c"), 10, &ended
	worked.SeenWork, worked.Pane, worked.Cwd = true, text("block:7"), text("workspace/app")
	worked.Host, worked.Link = text("odyssey"), text("ab12cd34")
	worked.Worktree = &worktree.Worktree{Path: "/pool/app-fix-1a2b", Branch: "claudesaurus/fix-1a2b"}
	Save("session/1-a", []Subagent{started, worked})
	saved, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	first := `{"id":"block:1","agentId":"codex-acp","agentName":"Codex","title":"Fix the tests","status":"starting","activity":null,"startedAt":0,"endedAt":null,"resultFile":"/tmp/reply.md","seenWork":false,"worktree":null,"question":null,"pane":null,"cwd":null,"host":null,"link":null}`
	want := "[" + first + "," +
		`{"id":"block:1","agentId":"codex-acp","agentName":"Codex","title":"Fix the tests","status":"done","activity":"a <b> & c","startedAt":10,"endedAt":20,"resultFile":"/tmp/reply.md","seenWork":true,"worktree":{"path":"/pool/app-fix-1a2b","branch":"claudesaurus/fix-1a2b"},"question":null,"pane":"block:7","cwd":"workspace/app","host":"odyssey","link":"ab12cd34"}]`
	if string(saved) != want {
		t.Errorf("saved\n%s\nwant\n%s", saved, want)
	}
	if got := Load("session/1-a"); !reflect.DeepEqual(got, []Subagent{started, worked}) {
		t.Errorf("Load = %+v", got)
	}

	Save("session/1-a", nil)
	if saved, _ := os.ReadFile(file); string(saved) != "[]" {
		t.Errorf("an emptied list was saved as %q", saved)
	}

	// An entry from before worktree, question, pane, cwd, host and link were stored still
	// loads; one that does not fit empties the list.
	old := map[string]any{}
	if err := json.Unmarshal([]byte(first), &old); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"worktree", "question", "pane", "cwd", "host", "link"} {
		delete(old, key)
	}
	write := func(entries ...map[string]any) {
		encoded, _ := json.Marshal(entries)
		if err := os.WriteFile(file, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(old)
	if got := Load("session/1-a"); !reflect.DeepEqual(got, []Subagent{started}) {
		t.Errorf("an old entry loads as %+v", got)
	}
	for key, bad := range map[string]any{"status": "paused", "activity": 3, "seenWork": nil, "worktree": map[string]any{"path": "/p"}} {
		broken := map[string]any{}
		for k, v := range old {
			broken[k] = v
		}
		broken[key] = bad
		write(old, broken)
		if got := Load("session/1-a"); len(got) != 0 {
			t.Errorf("an entry with %s = %v loads as %+v", key, bad, got)
		}
	}
	missing := map[string]any{}
	for k, v := range old {
		missing[k] = v
	}
	delete(missing, "endedAt")
	write(missing)
	if got := Load("session/1-a"); len(got) != 0 {
		t.Errorf("an entry without endedAt loads as %+v", got)
	}
	if got := Load("no-such-session"); got == nil || len(got) != 0 {
		t.Errorf("a session without a list loads as %#v", got)
	}
}

func TestInfoIsWhatThePageShows(t *testing.T) {
	worked := started
	worked.Worktree = &worktree.Worktree{Path: "/pool/app-fix-1a2b", Branch: "claudesaurus/fix-1a2b"}
	worked.Host = text("odyssey")
	encoded, err := json.Marshal([]protocol.SubagentInfo{InfoOf(started), InfoOf(worked)})
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":"block:1","agentId":"codex-acp","agentName":"Codex","title":"Fix the tests","status":"starting","activity":null,"startedAt":0,"endedAt":null,"branch":null,"host":null},` +
		`{"id":"block:1","agentId":"codex-acp","agentName":"Codex","title":"Fix the tests","status":"starting","activity":null,"startedAt":0,"endedAt":null,"branch":"claudesaurus/fix-1a2b","host":"odyssey"}]`
	if string(encoded) != want {
		t.Errorf("info = %s", encoded)
	}
}

func TestTheFirstFourStatusesAreLive(t *testing.T) {
	live := map[Status]bool{
		Starting: true, Working: true, Blocked: true, Asking: true,
		Done: false, Failed: false, Cancelled: false, Closed: false,
	}
	for status, want := range live {
		if status.Live() != want {
			t.Errorf("%s.Live() = %v", status, !want)
		}
	}
}

// src/main/subagents.test.ts: "another machine finds the chat's folder by its path under the
// home folder".
func TestAnotherMachineFindsTheChatsFolderByItsPathUnderTheHomeFolder(t *testing.T) {
	for cwd, want := range map[string]string{
		"/Users/me/workspace/app": "workspace/app",
		"/Users/me":               ".",
		"/opt/app":                "/opt/app",
		"/Users/meadow/app":       "/Users/meadow/app",
	} {
		if got := FolderOnHost(cwd, "/Users/me"); got != want {
			t.Errorf("FolderOnHost(%q) = %q, want %q", cwd, got, want)
		}
	}
	if shownFolder("workspace/app") != "~/workspace/app" || shownFolder("/opt/app") != "/opt/app" || shownFolder(".") != "~/." {
		t.Error("a folder on another machine is shown wrongly")
	}
}
