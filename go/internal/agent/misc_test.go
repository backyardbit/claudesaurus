package agent

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// replay.ts, launch.ts, debug.ts and util.ts have no tests of their own in TypeScript. These
// check that the Go ports do what those files do.

func encoded(t *testing.T, messages []protocol.MainMessage) []string {
	t.Helper()
	lines := make([]string, len(messages))
	for i, message := range messages {
		line, err := protocol.EncodeMainMessage(message)
		if err != nil {
			t.Fatal(err)
		}
		lines[i] = string(line)
	}
	return lines
}

func TestADebugCaptureRecordsWhatAReplayPlaysBack(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "debug")
	capture, err := StartDebugCapture(dir)
	if err != nil {
		t.Fatal(err)
	}
	recorded := []protocol.MainMessage{
		protocol.MainConnecting{Agent: protocol.AgentIdentity{ID: "claude-acp", Name: "Claude"}},
		sessionOf("s", "1"),
		protocol.MainUpdate{Update: protocol.MustSessionUpdate(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"a <b>"}}`)},
		protocol.MainTurnEnded{SessionID: "s", StopReason: "end_turn"},
	}
	for _, message := range recorded {
		if err := capture.Record(message); err != nil {
			t.Fatal(err)
		}
	}
	capture.Note("stats", protocol.Object{{Key: "at", Value: 5}, {Key: "frames", Value: 2}})
	capture.Note("profile", "p")
	notes, _ := os.ReadFile(filepath.Join(dir, "notes.jsonl"))
	equal(t, string(notes), "{\"stats\":{\"at\":5,\"frames\":2}}\n{\"profile\":\"p\"}\n")
	log, _ := os.ReadFile(filepath.Join(dir, "messages.jsonl"))
	equal(t, strings.Split(strings.TrimSuffix(string(log), "\n"), "\n"), encoded(t, recorded))

	played := []protocol.MainMessage{}
	NewReplayAgent(filepath.Join(dir, "messages.jsonl"), func(message protocol.MainMessage) { played = append(played, message) }).Start()
	equal(t, encoded(t, played), encoded(t, recorded))

	// Starting a capture again empties the messages.
	if _, err := StartDebugCapture(dir); err != nil {
		t.Fatal(err)
	}
	log, _ = os.ReadFile(filepath.Join(dir, "messages.jsonl"))
	equal(t, string(log), "")
}

func TestAReplayFillsInWhatOlderRecordingsLackAndStreamsAnAnswer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "messages.jsonl")
	os.WriteFile(file, []byte(strings.Join([]string{
		`{"type":"session","session":{"sessionId":"old","cwd":"/w","agentVersion":"1","configOptions":[],"loadingHistory":false}}`,
		``,
		`{"type":"turnEnded","stopReason":"end_turn"}`,
	}, "\n")), 0o644)
	var mu sync.Mutex
	played := []protocol.MainMessage{}
	ended := make(chan struct{}, 4)
	replay := NewReplayAgent(file, func(message protocol.MainMessage) {
		mu.Lock()
		defer mu.Unlock()
		played = append(played, message)
		if _, ok := message.(protocol.MainTurnEnded); ok {
			ended <- struct{}{}
		}
	})
	replay.interval = time.Millisecond / 4
	replay.Start()
	<-ended
	equal(t, encoded(t, played), []string{
		`{"type":"session","session":{"sessionId":"old","cwd":"/w","agent":{"id":"claude-acp","name":"Claude"},"agentVersion":"1","features":{"resume":true,"steer":true,"systemPrompt":true,"embeddedContext":true},"configOptions":[],"loadingHistory":false}}`,
		`{"type":"turnEnded","sessionId":"old","stopReason":"end_turn"}`,
	})

	replay.Prompt("anything", nil)
	<-ended
	mu.Lock()
	turn := encoded(t, played[2:])
	played = nil
	mu.Unlock()
	equal(t, len(turn), 242)
	equal(t, turn[0], `{"type":"turnStarted","sessionId":"old"}`)
	equal(t, turn[241], `{"type":"turnEnded","sessionId":"old","stopReason":"end_turn"}`)
	text := ""
	for _, line := range turn[1:241] {
		message, _ := protocol.DecodeMainMessage([]byte(line))
		chunk, _ := message.(protocol.MainUpdate).Update.ChunkText()
		text += chunk
	}
	if !strings.HasPrefix(text, replayParagraph+replayParagraph) || strings.Count(text, "\n\n") != 3 {
		t.Errorf("streamed %q", text)
	}
	if !strings.HasPrefix(turn[1], `{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"This "},"messageId":"replay-`) {
		t.Errorf("got %s", turn[1])
	}

	// "wait" starts a turn that only a stop ends.
	replay.Prompt("wait", nil)
	replay.Cancel()
	<-ended
	replay.ListSessions()
	replay.Dispose()
	mu.Lock()
	defer mu.Unlock()
	equal(t, encoded(t, played), []string{
		`{"type":"turnStarted","sessionId":"old"}`,
		`{"type":"turnEnded","sessionId":"old","stopReason":"cancelled"}`,
		`{"type":"sessions","sessions":[]}`,
	})

	missing := []protocol.MainMessage{}
	NewReplayAgent(filepath.Join(t.TempDir(), "none.jsonl"), func(message protocol.MainMessage) { missing = append(missing, message) }).Start()
	if failure, ok := missing[0].(protocol.MainError); len(missing) != 1 || !ok || !failure.Fatal {
		t.Errorf("got %v", missing)
	}
}

type fakeInstaller struct {
	installed []string
	fail      error
}

func (f *fakeInstaller) InstallBinary(home string, agent RegistryAgent, target BinaryTarget, report func(string)) (string, error) {
	report("Downloading " + agent.Name + "…")
	f.installed = append(f.installed, home+" "+agent.ID+" "+agent.Name+" "+target.Archive)
	return filepath.Join(home, "agents", agent.ID, agent.Version), f.fail
}

func (f *fakeInstaller) CommandPath(folder, cmd string) (string, error) {
	if strings.HasPrefix(cmd, "..") {
		return "", errors.New("The agent's command " + cmd + " is outside its folder.")
	}
	return filepath.Join(folder, cmd), nil
}

func TestWorksOutHowToStartEachKindOfAgent(t *testing.T) {
	index := `{"agents":[
		{"id":"kiro","name":"Kiro CLI","version":"3.0.0","description":"Agentic IDE","distribution":{"binary":{"` + CurrentTarget() + `":{"archive":"https://example.com/kiro.zip","cmd":"./kiro","args":["acp"],"env":{"KIRO_MODE":"acp"}}}}},
		{"id":"grok-build","name":"Grok Build","version":"1.0.93","distribution":{"npx":{"package":"@xai-official/grok@1.0.93","args":["agent","stdio"]}}},
		{"id":"pi-acp","name":"Pi","version":"0.1.0","distribution":{"uvx":{"package":"pi-acp"}}},
		{"id":"opencode","name":"OpenCode","version":"1.0.0","distribution":{"binary":{"plan9-mips":{"archive":"u","cmd":"c"}}}},
		{"id":"claude-acp","name":"Claude Agent","version":"0.110.0","distribution":{"npx":{"package":"claude"}}},
		{"id":"goose","name":"Goose","version":"1.0.0","distribution":{"npx":{"package":"goose"}}}
	]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(index)) }))
	defer server.Close()
	original := registryURL
	registryURL = server.URL
	defer func() { registryURL = original }()
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	home := filepath.Join(cache, "claudesaurus")

	nodeDir := t.TempDir()
	nodePath := filepath.Join(nodeDir, "node")
	claude := ClaudeLaunch{NodePath: nodePath, AdapterEntry: "/app/adapter/index.js"}
	installer := &fakeInstaller{}
	reports := []string{}
	prepare := func(agentID string) (Prepared, error) {
		reports = nil
		return PrepareLaunch(agentID, claude, installer, func(detail string) { reports = append(reports, detail) })
	}

	prepared, err := prepare("claude-acp")
	equal(t, err, error(nil))
	equal(t, prepared, Prepared{Name: "Claude", Launch: LaunchCommand{Command: nodePath, Args: []string{"/app/adapter/index.js"}}})
	equal(t, reports, []string(nil))

	prepared, err = prepare("kiro")
	equal(t, err, error(nil))
	equal(t, prepared, Prepared{Name: "Kiro", Launch: LaunchCommand{
		Command: filepath.Join(home, "agents", "kiro", "3.0.0", "kiro"),
		Args:    []string{"acp"},
		Env:     []acp.EnvVariable{{Name: "KIRO_MODE", Value: "acp"}},
	}})
	equal(t, reports, []string{"Reading the ACP registry…", "Downloading Kiro…"})
	equal(t, installer.installed, []string{home + " kiro Kiro https://example.com/kiro.zip"})

	// npx is the one beside Node when there is one, and otherwise the one on the PATH.
	prepared, err = prepare("grok-build")
	equal(t, err, error(nil))
	equal(t, prepared, Prepared{Name: "Grok", Launch: LaunchCommand{Command: "npx", Args: []string{"--yes", "@xai-official/grok@1.0.93", "agent", "stdio"}}})
	equal(t, reports, []string{"Reading the ACP registry…", "Starting Grok, which npx may first download…"})
	os.WriteFile(filepath.Join(nodeDir, "npx"), nil, 0o755)
	prepared, _ = prepare("grok-build")
	equal(t, prepared.Launch.Command, filepath.Join(nodeDir, "npx"))

	prepared, err = prepare("pi-acp")
	equal(t, err, error(nil))
	equal(t, prepared, Prepared{Name: "Pi", Launch: LaunchCommand{Command: "uvx", Args: []string{"pi-acp"}}})

	for agentID, want := range map[string]string{
		"goose":     "Claudesaurus does not run goose. Use one of claude, codex, grok, cursor, antigravity, opencode, kiro, muse, pi.",
		"codex-acp": "The ACP registry no longer lists Codex.",
		"opencode":  "OpenCode publishes no build for this computer.",
	} {
		_, err := prepare(agentID)
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", agentID, err, want)
		}
	}
	installer.fail = errors.New("The download's SHA-256 is a, but the registry says b.")
	if _, err := prepare("kiro"); err != installer.fail {
		t.Errorf("got %v", err)
	}

	// The picker offers Claude, then the other agents the app runs that can run here.
	choices := AgentChoices("0.110.0")
	sameJSON(t, choices, `[
		{"id":"claude-acp","name":"Claude","version":"0.110.0","description":"Anthropic's Claude Code, built in"},
		{"id":"grok-build","name":"Grok","version":"1.0.93","description":null},
		{"id":"kiro","name":"Kiro","version":"3.0.0","description":"Agentic IDE"},
		{"id":"pi-acp","name":"Pi","version":"0.1.0","description":null}
	]`)
	registryURL = "http://127.0.0.1:1/none"
	os.Remove(filepath.Join(home, "registry.json"))
	equal(t, len(AgentChoices("0.110.0")), 1)
}

func TestThereIsNoPaneToOpenOutsideRex(t *testing.T) {
	t.Setenv("REX_BLOCK", "")
	if _, ok := OpenRexPane(LaunchCommand{Command: "true"}, "/w", "Sign-in"); ok {
		t.Error("opened a pane without Rex")
	}
	bin := t.TempDir()
	record := filepath.Join(bin, "args")
	os.WriteFile(filepath.Join(bin, "rex"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \""+record+"\"\n[ \"$3\" = \"block:1\" ]\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("REX_BLOCK", "block:1")
	finished, ok := OpenRexPane(LaunchCommand{Command: "agent", Args: []string{"login"}, Env: []acp.EnvVariable{{Name: "A", Value: "1"}}}, "/w", "Sign-in")
	equal(t, ok, true)
	equal(t, <-finished, true)
	args, _ := os.ReadFile(record)
	equal(t, string(args), "split\n-b\nblock:1\n--split=below\n--ratio=40\n--label=Sign-in\n--cwd=/w\n--wait\n--\nenv\nA=1\nagent\nlogin\n")
	t.Setenv("REX_BLOCK", "block:2")
	finished, _ = OpenRexPane(LaunchCommand{Command: "agent"}, "/w", "Sign-in")
	equal(t, <-finished, false)
}

func TestPathsAndFilesAreWhereTheTypeScriptPutsThem(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "/cache")
	equal(t, StatePath(nil, "resume", "a.json"), "/home/someone/.local/state/claudesaurus/resume/a.json")
	equal(t, StatePath(map[string]string{"XDG_STATE_HOME": "/state"}, "theme.json"), "/state/claudesaurus/theme.json")
	equal(t, SessionsFile(), "/home/someone/.local/state/claudesaurus/sessions.json")
	equal(t, ThemeCacheFile(map[string]string{}), "/home/someone/.local/state/claudesaurus/theme.json")
	equal(t, CacheHome(), "/cache/claudesaurus")
	os.Unsetenv("XDG_CACHE_HOME")
	equal(t, CacheHome(), "/home/someone/.cache/claudesaurus")

	dir := filepath.Join(t.TempDir(), "private")
	file := filepath.Join(dir, "state.json")
	mode := os.FileMode(0o600)
	if err := WriteAtomic(file, "one", &mode); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(file, "two", &mode); err != nil {
		t.Fatal(err)
	}
	written, _ := os.ReadFile(file)
	dirInfo, _ := os.Stat(dir)
	fileInfo, _ := os.Stat(file)
	equal(t, []any{string(written), dirInfo.Mode().Perm(), fileInfo.Mode().Perm()}, []any{"two", os.FileMode(0o700), os.FileMode(0o600)})
	entries, _ := os.ReadDir(dir)
	equal(t, len(entries), 1)

	equal(t, Clip("short", 80), "short")
	equal(t, Clip("abcdef", 4), "abc…")
	equal(t, utf16Tail("a😀b", 2), "�b")
	equal(t, BesideNode("node", "npx"), "npx")
	id := randomUUID()
	if len(id) != 36 || id[14] != '4' || strings.Count(id, "-") != 4 || id == randomUUID() {
		t.Errorf("got %q", id)
	}
	equal(t, ErrorMessage(&acp.RPCError{Code: -32000, Message: "Authentication required"}), "Authentication required")
}
