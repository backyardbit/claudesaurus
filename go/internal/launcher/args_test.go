package launcher

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func ptr[T any](value T) *T { return &value }

// TS (src/main/updater.test.ts): "restartArgs replaces session flags when resuming and keeps
// startup flags when blank"
func TestRestartArgsReplacesSessionFlagsWhenResumingAndKeepsStartupFlagsWhenBlank(t *testing.T) {
	got := RestartArgs(
		[]string{"--model", "haiku", "--effort=low", "--continue"},
		RestartRequest{AgentID: ptr("claude-acp"), SessionID: ptr("sess-1")},
	)
	if want := []string{"--agent", "claude-acp", "--resume", "sess-1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("resuming: %q, want %q", got, want)
	}

	got = RestartArgs(
		[]string{"--model", "haiku", "--resume", "old", "--agent", "codex"},
		RestartRequest{AgentID: ptr("claude-acp"), SessionID: nil},
	)
	if want := []string{"--model", "haiku", "--agent", "claude-acp"}; !reflect.DeepEqual(got, want) {
		t.Errorf("blank: %q, want %q", got, want)
	}
}

// TS (src/main/resume.test.ts): "resolveResumeFileArgs expands chat, empty chat, PR and missing
// resume files"
func TestResolveResumeFileArgsExpandsChatEmptyChatPRAndMissingResumeFiles(t *testing.T) {
	dir := t.TempDir()
	file := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	expect := func(args, want []string) {
		t.Helper()
		if got := ResolveResumeFileArgs(args); !reflect.DeepEqual(got, want) {
			t.Errorf("ResolveResumeFileArgs(%q) = %q, want %q", args, got, want)
		}
	}

	chatFile := file("chat.json", `{"version":1,"kind":"chat","agentId":"codex-acp","sessionId":"ses-123","model":"ignored-when-resuming"}`)
	expect([]string{"--resume-file", chatFile}, []string{"--agent", "codex-acp", "--resume", "ses-123"})

	emptyChatFile := file("empty.json", `{"version":1,"kind":"chat","agentId":"claude-acp","sessionId":null,"model":"opus","effort":"high","mode":"plan"}`)
	expect(
		[]string{"--resume-file=" + emptyChatFile},
		[]string{"--agent", "claude-acp", "--model", "opus", "--effort", "high", "--mode", "plan"},
	)

	prFile := file("pr.json", `{"version":1,"kind":"pr","target":"backyardbit/claudesaurus#42"}`)
	expect([]string{"--resume-file", prFile}, []string{"pr", "backyardbit/claudesaurus#42"})

	expect([]string{"--resume-file", filepath.Join(dir, "missing.json")}, []string{})
	corrupt := file("corrupt.json", "not json")
	expect([]string{"--resume-file", corrupt}, []string{})
}

// Not in the TypeScript tests: the rest of what resolveResumeFileArgs does.
func TestResolveResumeFileArgsKeepsOtherArgumentsAndMarksTheFileUsed(t *testing.T) {
	dir := t.TempDir()
	chatFile := filepath.Join(dir, "chat.json")
	if err := os.WriteFile(chatFile, []byte(`{"version":1,"kind":"chat","agentId":"codex-acp","sessionId":"s"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(chatFile, old, old); err != nil {
		t.Fatal(err)
	}
	got := ResolveResumeFileArgs([]string{"--mode-ceiling", "2", "--resume-file", chatFile, "--draft-file", "d"})
	want := []string{"--agent", "codex-acp", "--resume", "s", "--mode-ceiling", "2", "--draft-file", "d"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if info, _ := os.Stat(chatFile); time.Since(info.ModTime()) > time.Hour {
		t.Error("the resume file's time was not refreshed")
	}

	plain := []string{"--model", "opus"}
	if got := ResolveResumeFileArgs(plain); !reflect.DeepEqual(got, plain) {
		t.Errorf("without a resume file: %q", got)
	}
	// A flag with no file after it is left as it was.
	dangling := []string{"--model", "opus", "--resume-file"}
	if got := ResolveResumeFileArgs(dangling); !reflect.DeepEqual(got, dangling) {
		t.Errorf("with a dangling flag: %q", got)
	}
	for name, content := range map[string]string{
		"version": `{"version":2,"kind":"chat","agentId":"a"}`,
		"kind":    `{"version":1,"kind":"other","agentId":"a"}`,
		"agent":   `{"version":1,"kind":"chat","agentId":""}`,
		"target":  `{"version":1,"kind":"pr","target":15}`,
		"list":    `[1]`,
	} {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ResolveResumeFileArgs([]string{"--resume-file", path, "--model", "opus"}); !reflect.DeepEqual(got, plain) {
			t.Errorf("%s: %q, want only the other arguments", name, got)
		}
	}
}

// readCases reads a testdata file that holds one JSON case to a line.
func readCases[T any](t *testing.T, name string) []T {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var cases []T
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		var one T
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			t.Fatalf("%s: %v in %s", name, err, line)
		}
		cases = append(cases, one)
	}
	return cases
}

// The flags are checked against what Node's parseArgs and main.ts's schema give for the same
// command lines: testdata/parseargs.jsonl was written by running them (see testdata/README.md).
func TestFlagsAreReadAsNodesParseArgsReadsThem(t *testing.T) {
	cases := readCases[struct {
		Args          []string       `json:"args"`
		Values        map[string]any `json:"values"`
		Positionals   []string       `json:"positionals"`
		Flags         map[string]any `json:"flags"`
		PrValues      map[string]any `json:"prValues"`
		PrPositionals []string       `json:"prPositionals"`
	}](t, "parseargs.jsonl")
	if len(cases) < 35 {
		t.Fatalf("only %d cases", len(cases))
	}
	for _, c := range cases {
		values, positionals := ParseArgs(c.Args, chatStringFlags)
		if !reflect.DeepEqual(values, c.Values) {
			t.Errorf("%q: values %v, want %v", c.Args, values, c.Values)
		}
		if !reflect.DeepEqual(append([]string{}, positionals...), c.Positionals) {
			t.Errorf("%q: positionals %q, want %q", c.Args, positionals, c.Positionals)
		}

		flags := ParseChatFlags(c.Args)
		got := map[string]any{}
		for name, value := range map[string]*string{
			"model": flags.Model, "effort": flags.Effort, "mode": flags.Mode, "resume": flags.Resume,
			"agent": flags.Agent, "draft-file": flags.DraftFile, "prompt-file": flags.PromptFile,
			"result-file": flags.ResultFile, "parent-block": flags.ParentBlock,
			"parent-socket": flags.ParentSocket, "chat-socket": flags.ChatSocket, "folder": flags.Folder,
		} {
			if value != nil {
				got[name] = *value
			}
		}
		if flags.Continue {
			got["continue"] = true
		}
		if flags.ModeCeiling != nil {
			got["mode-ceiling"] = float64(*flags.ModeCeiling)
		}
		if !reflect.DeepEqual(got, c.Flags) {
			t.Errorf("%q: flags %v, want %v", c.Args, got, c.Flags)
		}

		pr := ParsePullRequestArgs(c.Args)
		wantTarget := ""
		if len(c.PrPositionals) > 0 {
			wantTarget = c.PrPositionals[0]
		}
		if pr.Target != wantTarget {
			t.Errorf("%q: pull request %q, want %q", c.Args, pr.Target, wantTarget)
		}
		socket, _ := c.PrValues["chat-socket"].(string)
		if (pr.Chat != nil) != (socket != "") {
			t.Errorf("%q: chat %+v, want socket %q", c.Args, pr.Chat, socket)
		} else if pr.Chat != nil {
			block, hasBlock := c.PrValues["chat-block"].(string)
			if pr.Chat.Socket != socket || (pr.Chat.Block != nil) != hasBlock || (hasBlock && *pr.Chat.Block != block) {
				t.Errorf("%q: chat %+v, want %q and %q", c.Args, pr.Chat, socket, block)
			}
		}
	}
}
