package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The cases of src/main/resume.test.ts, but for "resolveResumeFileArgs expands chat, empty chat,
// PR and missing resume files", which tests bin/runtime.mjs: the launcher's.

const specToken = "dummy-token-replace-me"

func encodeResume(report ResumeReport) string {
	sequence, ok := EncodeResume(report)
	if !ok {
		return "<null>"
	}
	return sequence
}

func TestMatchesTheOfficialOSC7577SpecTestVectors(t *testing.T) {
	equal(t,
		encodeResume(ResumeReport{Pid: 74877, Time: 1795543200, Argv: []string{"nvim", "-S", "/home/user/.local/state/nvim/sessions/8f2c1d.vim"}, Token: specToken}),
		"\x1b]7577;pid=74877:time=1795543200:argv=bnZpbQ==,LVM=,L2hvbWUvdXNlci8ubG9jYWwvc3RhdGUvbnZpbS9zZXNzaW9ucy84ZjJjMWQudmlt:mac=9dbb99bfb856749a87563839d7ce9062818d78cf25909db93f309e0cd3b1909b\x1b\\",
	)
	cleared, ok := EncodeClearResume(74877, 1795543200, specToken)
	equal(t, ok, true)
	equal(t, cleared, "\x1b]7577;pid=74877:time=1795543200:clear=1:mac=c30603369f98fef581a4098be889175b0c74f0641e49f8b25f4326cb38f97c93\x1b\\")
	equal(t,
		encodeResume(ResumeReport{Pid: 74877, Time: 1795543200, Argv: []string{"lazygit"}, Cwd: ptr("/home/user/src/project"), Token: specToken}),
		"\x1b]7577;pid=74877:time=1795543200:argv=bGF6eWdpdA==:cwd=L2hvbWUvdXNlci9zcmMvcHJvamVjdA==:mac=35cb909805c380336efd3689a125acc774a9dec8422a1d21492ebec06ca758e1\x1b\\",
	)
	equal(t,
		encodeResume(ResumeReport{Pid: 90412, Time: 1795543200, Argv: []string{"resume-wrap", "ssh", "devbox"}, Token: specToken}),
		"\x1b]7577;pid=90412:time=1795543200:argv=cmVzdW1lLXdyYXA=,c3No,ZGV2Ym94:mac=e76149d0ba54a83570ffab0583867dacdfa23928ba9d18604f0badea88b62b65\x1b\\",
	)
}

func TestRejectsInvalidArgv0RelativeCwdControlCharactersAndOversizedReports(t *testing.T) {
	longArgv := []string{"claudesaurus"}
	for range 64 {
		longArgv = append(longArgv, "x")
	}
	for _, report := range []ResumeReport{
		{Pid: 1, Time: 1, Argv: []string{"./run.sh"}, Token: specToken},
		{Pid: 1, Time: 1, Argv: []string{"-flag"}, Token: specToken},
		{Pid: 1, Time: 1, Argv: []string{"claudesaurus"}, Cwd: ptr("project"), Token: specToken},
		{Pid: 1, Time: 1, Argv: []string{"claudesaurus", "a\nb"}, Token: specToken},
		{Pid: 1, Time: 1, Argv: []string{"claudesaurus"}, Cwd: ptr("/tmp/a\x7fb"), Token: specToken},
		{Pid: 1, Time: 1, Argv: longArgv, Token: specToken},
		{Pid: 1, Time: 1, Argv: []string{"claudesaurus", strings.Repeat("a", 2000)}, Token: specToken},
	} {
		if sequence, ok := EncodeResume(report); ok {
			t.Errorf("encoded %q", sequence)
		}
	}
}

func TestTakeResumeTokenReadsAndStripsOSC7577TOKENFromTheEnvironment(t *testing.T) {
	env := map[string]string{Osc7577TokenEnv: specToken, "OTHER": "1"}
	equal(t, TakeResumeToken(env), specToken)
	if _, ok := env[Osc7577TokenEnv]; ok {
		t.Error("the token is still in the environment")
	}
	equal(t, env["OTHER"], "1")
	equal(t, TakeResumeToken(env), "")

	t.Setenv(Osc7577TokenEnv, specToken)
	equal(t, TakeResumeToken(nil), specToken)
	if _, ok := os.LookupEnv(Osc7577TokenEnv); ok {
		t.Error("the token is still in the process's environment")
	}
}

func TestOwnerPidAndResumeCommandParseValidLauncherEnvironmentValues(t *testing.T) {
	equal(t, OwnerPid(map[string]string{"CLAUDESAURUS_OWNER_PID": "4242"}), int64(4242))
	equal(t, OwnerPid(map[string]string{"CLAUDESAURUS_OWNER_PID": "not-a-pid"}), int64(os.Getpid()))
	equal(t, ResumeCommand(map[string]string{"CLAUDESAURUS_COMMAND": `["/usr/local/bin/claudesaurus"]`}), []string{"/usr/local/bin/claudesaurus"})
	equal(t, ResumeCommand(map[string]string{"CLAUDESAURUS_COMMAND": `["./bin/claudesaurus.mjs"]`}), []string(nil))
}

func TestReporterIsANoOpWithoutATokenAndCreatesNoFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resume")
	written := []string{}
	reporter := NewResumeReporter(ResumeOptions{
		Write:   func(sequence string) { written = append(written, sequence) },
		Pid:     123,
		Command: []string{"/opt/homebrew/opt/claudesaurus/bin/claudesaurus"},
		Cwd:     "/tmp",
		Dir:     dir,
		ID:      "instance-1",
	})
	reporter.Update(ResumeState{Kind: "chat", AgentID: "claude-acp", SessionID: ptr("abc")})
	reporter.Rereport()
	reporter.Clear()
	equal(t, written, []string{})
	if _, err := os.Stat(dir); err == nil {
		t.Error("the directory was created")
	}
}

func readState(t *testing.T, file string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestReporterWrites07000600StateFileUpdatesOnChangeRereportsOnSIGCONTAndClearsOnQuit(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "resume")
	written := []string{}
	timeMs := int64(1_795_543_200_000)
	reporter := NewResumeReporter(ResumeOptions{
		Write:   func(sequence string) { written = append(written, sequence) },
		Token:   specToken,
		Pid:     74877,
		Command: []string{"/opt/homebrew/opt/claudesaurus/bin/claudesaurus"},
		Cwd:     "/Users/test/project",
		Dir:     dir,
		ID:      "inst-1",
		Now:     func() int64 { return timeMs },
	})

	file := filepath.Join(dir, "inst-1.json")
	reporter.Update(ResumeState{Kind: "chat", AgentID: "claude-acp", Model: "opus"})
	equal(t, len(written), 1)
	equal(t, readState(t, file), map[string]any{"version": 1.0, "kind": "chat", "agentId": "claude-acp", "sessionId": nil, "model": "opus"})
	dirInfo, _ := os.Stat(dir)
	fileInfo, _ := os.Stat(file)
	equal(t, dirInfo.Mode().Perm(), os.FileMode(0o700))
	equal(t, fileInfo.Mode().Perm(), os.FileMode(0o600))
	text, _ := os.ReadFile(file)
	equal(t, string(text), `{"version":1,"kind":"chat","agentId":"claude-acp","sessionId":null,"model":"opus"}`+"\n")

	reporter.Update(ResumeState{Kind: "chat", AgentID: "claude-acp", Model: "opus"})
	equal(t, len(written), 1)

	timeMs += 5000
	reporter.Update(ResumeState{Kind: "chat", AgentID: "claude-acp", SessionID: ptr("015d3962-6f9e-45c3-92bc-c7cef5068215")})
	equal(t, len(written), 2)
	if !strings.Contains(written[1], "time=1795543205:") {
		t.Errorf("got %q", written[1])
	}
	equal(t, readState(t, file), map[string]any{"version": 1.0, "kind": "chat", "agentId": "claude-acp", "sessionId": "015d3962-6f9e-45c3-92bc-c7cef5068215"})

	timeMs += 10_000
	reporter.Rereport()
	equal(t, len(written), 3)
	if !strings.Contains(written[2], "time=1795543215:") {
		t.Errorf("got %q", written[2])
	}

	timeMs += 1000
	reporter.Clear()
	if _, err := os.Stat(file); err == nil {
		t.Error("the state file is still there")
	}
	equal(t, len(written), 4)
	cleared, _ := EncodeClearResume(74877, 1795543216, specToken)
	equal(t, written[3], cleared)
	reporter.Rereport()
	equal(t, len(written), 4)
}

func TestPrunesResumeStateFilesOlderThan30DaysAndKeepsNewerOnes(t *testing.T) {
	dir := t.TempDir()
	nowMs := int64(1_795_543_200_000)
	oldFile := filepath.Join(dir, "old.json")
	freshFile := filepath.Join(dir, "fresh.json")
	unrelated := filepath.Join(dir, "notes.txt")
	os.WriteFile(oldFile, []byte("{}"), 0o644)
	os.WriteFile(freshFile, []byte("{}"), 0o644)
	os.WriteFile(unrelated, []byte("keep"), 0o644)
	stale := time.UnixMilli(nowMs - ResumeFileMaxAgeMs - 60_000)
	fresh := time.UnixMilli(nowMs - 60_000)
	os.Chtimes(oldFile, stale, stale)
	os.Chtimes(freshFile, fresh, fresh)
	os.Chtimes(unrelated, stale, stale)

	PruneResumeFiles(dir, nowMs, ResumeFileMaxAgeMs)
	exists := func(file string) bool {
		_, err := os.Stat(file)
		return err == nil
	}
	equal(t, []bool{exists(oldFile), exists(freshFile), exists(unrelated)}, []bool{false, true, true})
}

// Beyond the TypeScript cases: the state file of a pull request.

func TestAPullRequestsStateIsItsTarget(t *testing.T) {
	sameJSON(t, ResumeState{Kind: "pr", Target: "o/r#1"}, `{"version":1,"kind":"pr","target":"o/r#1"}`)
	encoded, _ := json.Marshal(ResumeState{Kind: "chat", AgentID: "a", Model: "m", Effort: "e", Mode: "plan"})
	equal(t, string(encoded), `{"version":1,"kind":"chat","agentId":"a","sessionId":null,"model":"m","effort":"e","mode":"plan"}`)
}
