package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/invariants.test.ts, on the same random traces: seeded reproduces the
// TypeScript's generator. The two Version cases test the updater, which is the launcher's.

var (
	invariantAgent   = protocol.AgentIdentity{ID: "claude-acp", Name: "Claude"}
	invariantSession = sessionOf("s", "1")
	statePattern     = regexp.MustCompile(`state=([a-z]+)`)
)

func statusState(written []string) string {
	if len(written) == 0 {
		return ""
	}
	if match := statePattern.FindStringSubmatch(written[len(written)-1]); match != nil {
		return match[1]
	}
	return ""
}

func TestStatusBlockedIffWaitingAndFocusedNeverDoneHoldOnRandomTraces(t *testing.T) {
	for seed := 1; seed <= 300; seed++ {
		pick := seeded(seed)
		written := []string{}
		clock := int64(0)
		reporter := NewStatusReporter(func(sequence string) {
			if strings.HasPrefix(sequence, "\x1b]7501;") {
				written = append(written, sequence)
			}
		}, func() int64 { return clock })
		waiting := []string{}
		var focused *bool
		for step := 0; step < 40; step++ {
			clock += int64(pick(4000))
			switch op := pick(9); op {
			case 0:
				reporter.Observe(protocol.MainConnecting{Agent: invariantAgent})
				waiting = nil
			case 1:
				reporter.Observe(invariantSession)
				waiting = nil
			case 2:
				reporter.Observe(protocol.MainTurnStarted{SessionID: "s"})
			case 3:
				reporter.Observe(protocol.MainUpdate{Update: protocol.SessionUpdate{SessionUpdate: "tool_call", ToolCallID: "t", Title: ptr("Read")}})
			case 4:
				requestID := fmt.Sprintf("r%d", pick(3))
				if !slices.Contains(waiting, requestID) {
					waiting = append(waiting, requestID)
				}
				reporter.Observe(protocol.MainPermissionRequest{RequestID: requestID, ToolCall: protocol.ToolCallUpdate{ToolCallID: "t", Title: ptr("Run")}})
			case 5:
				requestID := fmt.Sprintf("r%d", pick(3))
				waiting = slices.DeleteFunc(waiting, func(id string) bool { return id == requestID })
				reporter.Observe(protocol.MainPermissionClosed{RequestID: requestID})
			case 6:
				reasons := []protocol.StopReason{"end_turn", "cancelled", "error"}
				reporter.Observe(protocol.MainTurnEnded{SessionID: "s", StopReason: reasons[pick(3)]})
				waiting = nil
			case 7:
				fatal := pick(2) == 0
				reporter.Observe(protocol.MainError{Fatal: fatal, Message: "x"})
				if fatal {
					waiting = nil
				}
			default:
				focused = ptr(pick(2) == 0)
				reporter.Focus(*focused)
			}
			state := statusState(written)
			if (state == "blocked") != (len(waiting) > 0) {
				t.Fatalf("seed %d step %d: state %q with %d waiting", seed, step, state, len(waiting))
			}
			if focused != nil && *focused && state == "done" {
				t.Fatalf("seed %d step %d: done while in view", seed, step)
			}
		}
	}
}

func TestStatusBlockedIffWaitingAPromptThatClosesOutsideATurnLeavesThePaneIdle(t *testing.T) {
	written := []string{}
	reporter := NewStatusReporter(func(sequence string) { written = append(written, sequence) }, nil)
	reporter.Focus(true)
	reporter.Observe(invariantSession)
	reporter.Observe(protocol.MainPermissionRequest{RequestID: "r", ToolCall: protocol.ToolCallUpdate{ToolCallID: "t", Title: ptr("Run")}})
	reporter.Observe(protocol.MainPermissionClosed{RequestID: "r"})
	if statusState(written) == "blocked" {
		t.Error("the pane is still blocked")
	}
}

var shellChars = []rune("aZ9_@%+=:,./- '\"\\$`!*?~;|&(){}[]<>#\n\té😀")

func randomWord(pick func(int) int) string {
	word := make([]rune, pick(6))
	for i := range word {
		word[i] = shellChars[pick(len(shellChars))]
	}
	return string(word)
}

func runShell(t *testing.T, script string) (string, error) {
	t.Helper()
	output, err := exec.Command("/bin/sh", "-c", script).Output()
	return string(output), err
}

func TestShellShellWordsReadBackTheShellReadsQuotedWordsBackUnchanged(t *testing.T) {
	for seed := 1; seed <= 60; seed++ {
		pick := seeded(seed)
		words := make([]string, 1+pick(5))
		for i := range words {
			words[i] = randomWord(pick)
		}
		script := ShellCommand(LaunchCommand{Command: "printf", Args: append([]string{`%s\0`}, words...)})
		output, err := runShell(t, script)
		if err != nil {
			t.Fatalf("seed %d: %s: %v", seed, script, err)
		}
		read := strings.Split(output, "\x00")
		equal(t, read[:len(read)-1], words)
	}
}

func TestShellAVariableWhoseNameIsAnIdentifierReachesTheProgramUnchanged(t *testing.T) {
	for seed := 1; seed <= 30; seed++ {
		value := randomWord(seeded(seed))
		script := ShellCommand(LaunchCommand{
			Command: "/bin/sh",
			Args:    []string{"-c", `printf "%s" "$SIGN_IN_TOKEN"`},
			Env:     []acp.EnvVariable{{Name: "SIGN_IN_TOKEN", Value: value}},
		})
		output, err := runShell(t, script)
		if err != nil {
			t.Fatalf("seed %d: %s: %v", seed, script, err)
		}
		equal(t, output, value)
	}
}

func TestShellShellCommandReadsBackAnyVariableNameReachesTheProgramAndCannotChangeIt(t *testing.T) {
	for seed := 1; seed <= 30; seed++ {
		pick := seeded(seed)
		name := "N" + strings.ReplaceAll(randomWord(pick), "=", "")
		value := randomWord(pick)
		script := ShellCommand(LaunchCommand{
			Command: "printenv",
			Args:    []string{name},
			Env:     []acp.EnvVariable{{Name: name, Value: value}, {Name: "PLAIN", Value: "1"}},
		})
		output, err := runShell(t, script)
		if err != nil {
			t.Fatalf("seed %d: %s: %v", seed, script, err)
		}
		equal(t, output, value+"\n")
	}
}

func TestShellAProgramWhoseNameLooksLikeAnAssignmentIsStillTheProgram(t *testing.T) {
	script := ShellCommand(LaunchCommand{Command: "A=1"})
	if _, err := runShell(t, script+" 2>&1 | grep -q 'A=1'"); err != nil {
		t.Errorf("%s: %v", script, err)
	}
}

var (
	idChars    = []rune("aB9-_. +:;/é\t")
	registryID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
)

func randomID(pick func(int) int, length int) string {
	id := make([]rune, length)
	for i := range id {
		id[i] = idChars[pick(len(idChars))]
	}
	return string(id)
}

func TestRegistryResolveIdempotentResolvingAnAgentNameTwiceIsResolvingItOnce(t *testing.T) {
	names := []string{"claude", " Codex ", "GROK", "antigravity", "claude-acp", "Foo"}
	for seed := 1; seed <= 500; seed++ {
		pick := seeded(seed)
		var name string
		if pick(2) == 0 {
			name = names[pick(len(names))]
		} else {
			name = randomID(pick, pick(8))
		}
		equal(t, ResolveAgentID(ResolveAgentID(name)), ResolveAgentID(name))
	}
}

func TestRegistryRegistryIdResolvesToItselfAnIdTheRegistryAcceptsStartsThatAgent(t *testing.T) {
	for seed := 1; seed <= 500; seed++ {
		pick := seeded(seed)
		id := randomID(pick, 1+pick(10))
		if !registryID.MatchString(id) {
			continue
		}
		equal(t, ResolveAgentID(id), id)
	}
	equal(t, ResolveAgentID("Foo-ACP"), "Foo-ACP")
	equal(t, ResolveAgentID(" CODEX-ACP "), "codex-acp")
}

func TestRegistryStatusAppOkTheProgramNameAlwaysMatchesAPPPATTERN(t *testing.T) {
	pattern := regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}$`)
	for seed := 1; seed <= 500; seed++ {
		pick := seeded(seed)
		id := randomID(pick, pick(40))
		if app := StatusApp(id); !pattern.MatchString(app) {
			t.Fatalf("seed %d: StatusApp(%q) = %q", seed, id, app)
		}
	}
}

var (
	resumeStates = []ResumeState{
		{Kind: "chat", AgentID: "claude-acp"},
		{Kind: "chat", AgentID: "claude-acp", SessionID: ptr("a")},
		{Kind: "pr", Target: "o/r#1"},
	}
	timePattern = regexp.MustCompile(`time=(\d+)`)
)

func TestResumeInvPreservedAStandingRecordHasItsFileClearsFollowRecordsAndTimeNeverGoesBack(t *testing.T) {
	for seed := 1; seed <= 100; seed++ {
		pick := seeded(seed)
		dir := t.TempDir()
		written := []string{}
		clock := int64(1_800_000_000_000)
		reporter := NewResumeReporter(ResumeOptions{
			Write:   func(sequence string) { written = append(written, sequence) },
			Token:   "token",
			Pid:     4242,
			Command: []string{"/usr/local/bin/claudesaurus"},
			Cwd:     "/w",
			Dir:     dir,
			ID:      "pane",
			Now:     func() int64 { return clock },
		})
		file := filepath.Join(dir, "pane.json")
		var last *ResumeState
		for step := 0; step < 30; step++ {
			clock += int64(pick(3)-1) * 4000
			switch op := pick(3); op {
			case 0:
				last = &resumeStates[pick(len(resumeStates))]
				reporter.Update(*last)
			case 1:
				reporter.Rereport()
			default:
				reporter.Clear()
			}
			times := []int{}
			for _, sequence := range written {
				when, _ := strconv.Atoi(timePattern.FindStringSubmatch(sequence)[1])
				times = append(times, when)
			}
			if !slices.IsSorted(times) {
				t.Fatalf("seed %d step %d: time went back: %v", seed, step, times)
			}
			for i, sequence := range written {
				if strings.Contains(sequence, "clear=1") && (i == 0 || strings.Contains(written[i-1], "clear=1")) {
					t.Fatalf("seed %d step %d: a clear follows no record", seed, step)
				}
			}
			if standing := len(written) > 0 && !strings.Contains(written[len(written)-1], "clear=1"); standing {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatalf("seed %d step %d: the standing record has no file: %v", seed, step, err)
				}
				var got, want any
				expected, _ := protocol.Marshal(*last)
				json.Unmarshal(data, &got)
				json.Unmarshal(expected, &want)
				equal(t, got, want)
			}
		}
	}
}
