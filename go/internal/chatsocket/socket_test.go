package chatsocket

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/chatsocket/sockettest"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
)

func text(value string) *string { return &value }

func listen(t *testing.T, handler Handler) string {
	t.Helper()
	socket := New(handler)
	t.Cleanup(socket.Close)
	path, err := socket.Path()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// chatSocket.test.ts: "answers a request, and carries a refusal's reason back"
func TestAnswersARequestAndCarriesARefusalsReasonBack(t *testing.T) {
	path := listen(t, func(message Message) (*string, error) {
		switch message.Type {
		case ListSubagents:
			return text("none yet"), nil
		case SpawnSubagent:
			return nil, errors.New("Subagents need Rex.")
		}
		return nil, nil
	})
	if answer, err := Send(path, Message{Type: ListSubagents}); err != nil || answer == nil || *answer != "none yet" {
		t.Errorf("listSubagents = %v, %v", answer, err)
	}
	if answer, err := Send(path, Message{Type: Draft, Text: "hi"}); err != nil || answer != nil {
		t.Errorf("draft = %v, %v", answer, err)
	}
	_, err := Send(path, Message{
		Type: SpawnSubagent, Agent: text("codex"), Title: "t", Task: "do it", Isolation: "shared",
	})
	if err == nil || err.Error() != "Subagents need Rex." {
		t.Errorf("spawnSubagent err = %v", err)
	}
}

// chatSocket.test.ts: "finds a pane's chat by its block, and forgets it only when the record is
// still its own"
func TestFindsAPanesChatByItsBlockAndForgetsItOnlyWhenTheRecordIsStillItsOwn(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	Publish("block:01a-b", "/tmp/first.sock")
	if got := SocketOf("block:01a-b"); got != "/tmp/first.sock" {
		t.Errorf("SocketOf = %q", got)
	}
	Publish("block:01a-b", "/tmp/second.sock")
	Unpublish("block:01a-b", "/tmp/first.sock")
	if got := SocketOf("block:01a-b"); got != "/tmp/second.sock" {
		t.Errorf("SocketOf = %q", got)
	}
	Unpublish("block:01a-b", "/tmp/second.sock")
	if got := SocketOf("block:01a-b"); got != "" {
		t.Errorf("SocketOf = %q", got)
	}
}

func TestTheRecordIsAFileNamedAfterTheBlockInTheStateFolder(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	Publish("block:01a-b", "/tmp/first.sock\n")
	record, err := os.ReadFile(filepath.Join(state, "claudesaurus", "sockets", "block_01a-b"))
	if err != nil || string(record) != "/tmp/first.sock\n" {
		t.Errorf("record = %q, %v", record, err)
	}
	if got := SocketOf("block:01a-b"); got != "/tmp/first.sock" {
		t.Errorf("SocketOf = %q", got)
	}
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", state)
	if got := paths.State(nil, "sockets"); got != filepath.Join(state, ".local", "state", "claudesaurus", "sockets") {
		t.Errorf("statePath = %q", got)
	}
}

func TestTheSocketIsChatSockInItsOwnTemporaryFolder(t *testing.T) {
	socket := New(func(Message) (*string, error) { return nil, nil })
	path, err := socket.Path()
	if err != nil {
		t.Fatal(err)
	}
	again, _ := socket.Path()
	folder := filepath.Dir(path)
	if again != path || filepath.Base(path) != "chat.sock" || filepath.Dir(folder) != filepath.Clean(os.TempDir()) ||
		!strings.HasPrefix(filepath.Base(folder), "claudesaurus-chat-") || len(filepath.Base(folder)) != len("claudesaurus-chat-")+6 {
		t.Errorf("path = %q, then %q", path, again)
	}
	socket.Close()
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("the socket's folder is still there: %v", err)
	}
	_, err = Send(path, Message{Type: ListSubagents})
	if err == nil || err.Error() != "connect ENOENT "+path {
		t.Errorf("a closed chat: err = %v", err)
	}
}

func TestAChatThatStoppedListeningRefusesTheConnectionAsNodeSaysIt(t *testing.T) {
	path := filepath.Join(sockettest.ShortTempDir(t), "chat.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	listener.(*net.UnixListener).SetUnlinkOnClose(false)
	listener.Close()
	_, err = Send(path, Message{Type: ListSubagents})
	if err == nil || err.Error() != "connect ECONNREFUSED "+path {
		t.Errorf("err = %v", err)
	}
}

// raw sends bytes as they are and returns what the chat writes back.
func raw(t *testing.T, path, request string) string {
	t.Helper()
	connection, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if _, err := io.WriteString(connection, request); err != nil {
		t.Fatal(err)
	}
	reply, err := io.ReadAll(connection)
	if err != nil {
		t.Fatal(err)
	}
	return string(reply)
}

func TestTheWireFormatIsTheTypeScriptOne(t *testing.T) {
	var got []Message
	path := listen(t, func(message Message) (*string, error) {
		got = append(got, message)
		switch message.Type {
		case ListSubagents:
			return text("a \"quoted\" <tag>\nline"), nil
		case CancelSubagent:
			return nil, errors.New("This chat started no subagent block:9.")
		}
		return nil, nil
	})
	cases := []struct{ request, reply string }{
		{`{"type":"listSubagents"}` + "\n", `ok "a \"quoted\" <tag>\nline"` + "\n"},
		{`{"type":"celebrate","pr":12}` + "\n", "ok\n"},
		{`{"type":"celebrate","pr":null,"extra":true}` + "\nignored", "ok\n"},
		{`{"type":"cancelSubagent","id":"block:9"}` + "\n", `refused "This chat started no subagent block:9."` + "\n"},
		{`{"type":"celebrate"}` + "\n", "refused\n"},
		{`{"type":"celebrate","pr":1.5}` + "\n", "refused\n"},
		{`{"type":"spawnSubagent","agent":null,"title":"t","task":"x","model":null,"isolation":"alone","host":null}` + "\n", "refused\n"},
		{`{"type":"spawnSubagent","agent":null,"title":"t","task":"x","model":null,"isolation":"shared"}` + "\n", "refused\n"},
		{`{"type":"subagentReply","from":"block:2","reply":"Done."}` + "\n", "refused\n"},
		{`{"type":"subagentFailed","from":"block:2"}` + "\n", "refused\n"},
		{`{"type":"spawnSubagent","title":"t","task":"x","model":null,"isolation":"shared","host":null}` + "\n", "refused\n"},
		{`{"type":"waitForBackground","ids":["a",1],"waiting":true}` + "\n", "refused\n"},
		{`{"type":"draft","text":null}` + "\n", "refused\n"},
		{`{"type":"unknown"}` + "\n", "refused\n"},
		{"not json\n", "refused\n"},
		{"[]\n", "refused\n"},
	}
	for _, c := range cases {
		if reply := raw(t, path, c.request); reply != c.reply {
			t.Errorf("%q answered %q, want %q", c.request, reply, c.reply)
		}
	}
	if len(got) != 4 || got[1].PR == nil || *got[1].PR != 12 || got[2].PR != nil || got[3].ID != "block:9" {
		t.Errorf("handled %+v", got)
	}
}

func TestEveryMessageIsWrittenWithTheKeysTheSchemaRequires(t *testing.T) {
	pr := int64(7)
	cases := []struct {
		message Message
		line    string
	}{
		{Message{Type: Draft, Text: "a <b>"}, `{"type":"draft","text":"a <b>"}`},
		{Message{Type: Celebrate, PR: &pr}, `{"type":"celebrate","pr":7}`},
		{Message{Type: Celebrate}, `{"type":"celebrate","pr":null}`},
		{
			Message{Type: SpawnSubagent, Title: "t", Task: "line\nbreak", Isolation: "shared"},
			`{"type":"spawnSubagent","agent":null,"title":"t","task":"line\nbreak","model":null,"isolation":"shared","host":null}`,
		},
		{
			Message{Type: SpawnSubagent, Agent: text("codex"), Title: "t", Task: "x", Model: text(""), Isolation: "worktree"},
			`{"type":"spawnSubagent","agent":"codex","title":"t","task":"x","model":"","isolation":"worktree","host":null}`,
		},
		{
			Message{Type: SpawnSubagent, Title: "t", Task: "x", Isolation: "shared", Host: text("odyssey")},
			`{"type":"spawnSubagent","agent":null,"title":"t","task":"x","model":null,"isolation":"shared","host":"odyssey"}`,
		},
		{Message{Type: ListSubagents}, `{"type":"listSubagents"}`},
		{Message{Type: WaitForBackground, IDs: []string{"a", "b"}, Waiting: true}, `{"type":"waitForBackground","ids":["a","b"],"waiting":true}`},
		{Message{Type: WaitForBackground}, `{"type":"waitForBackground","ids":[],"waiting":false}`},
		{Message{Type: CancelSubagent, ID: "block:1"}, `{"type":"cancelSubagent","id":"block:1"}`},
		{Message{Type: AskParent, Question: "Which?"}, `{"type":"askParent","question":"Which?"}`},
		{Message{Type: SubagentQuestion, From: "block:2", Question: "Which?"}, `{"type":"subagentQuestion","from":"block:2","question":"Which?"}`},
		{
			Message{Type: SubagentReply, From: "block:2", Reply: "Done.\nAll of it.", SessionID: text("s1")},
			`{"type":"subagentReply","from":"block:2","reply":"Done.\nAll of it.","sessionId":"s1"}`,
		},
		{Message{Type: SubagentReply, From: "block:2"}, `{"type":"subagentReply","from":"block:2","reply":"","sessionId":null}`},
		{
			Message{Type: SubagentFailed, From: "block:2", Reason: "/work/app does not exist on odyssey"},
			`{"type":"subagentFailed","from":"block:2","reason":"/work/app does not exist on odyssey"}`,
		},
		{Message{Type: MessageSubagent, ID: "block:1", Text: "This one."}, `{"type":"messageSubagent","id":"block:1","text":"This one."}`},
		{Message{Type: ParentMessage, Text: "This one."}, `{"type":"parentMessage","text":"This one."}`},
	}
	for _, c := range cases {
		line := c.message.Encode()
		if line != c.line {
			t.Errorf("Encode = %s, want %s", line, c.line)
		}
		back, ok := Parse([]byte(line))
		if !ok || back.Encode() != line {
			t.Errorf("%s does not parse back: %+v, %v", line, back, ok)
		}
	}
}

func TestAnAnswerThatIsNotOneIsARefusal(t *testing.T) {
	path := filepath.Join(sockettest.ShortTempDir(t), "chat.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	replies := make(chan string, 3)
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(connection).ReadString('\n')
			if line != `{"type":"listSubagents"}`+"\n" {
				_, _ = io.WriteString(connection, "unexpected request")
			} else {
				_, _ = io.WriteString(connection, <-replies)
			}
			connection.Close()
		}
	}()
	replies <- "busy\n"
	if _, err := Send(path, Message{Type: ListSubagents}); err == nil || err.Error() != "The chat refused the message." {
		t.Errorf("err = %v", err)
	}
	replies <- ""
	if _, err := Send(path, Message{Type: ListSubagents}); err == nil || err.Error() != "The chat refused the message." {
		t.Errorf("err = %v", err)
	}
	replies <- "  ok \"fine\"\r\n"
	if answer, err := Send(path, Message{Type: ListSubagents}); err != nil || answer == nil || *answer != "fine" {
		t.Errorf("answer = %v, %v", answer, err)
	}
}

func TestASubagentsQuestionGoesToTheChatThatStartedIt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if _, err := QuestionParent("", "", "block:2", "Which?"); err == nil || err.Error() != "You were not started as a subagent." {
		t.Errorf("err = %v", err)
	}
	if _, err := QuestionParent("block:1", "", "", "Which?"); err == nil || err.Error() != "You were not started as a subagent." {
		t.Errorf("err = %v", err)
	}
	if _, err := QuestionParent("block:1", "", "block:2", "Which?"); err == nil ||
		err.Error() != "The agent that started you is not running any more." {
		t.Errorf("err = %v", err)
	}
	var asked Message
	answer := text("Your question went to the agent that started you. Carry on.")
	Publish("block:1", listen(t, func(message Message) (*string, error) {
		asked = message
		return answer, nil
	}))
	got, err := QuestionParent("block:1", "", "block:2", "Which?")
	if err != nil || got != *answer {
		t.Errorf("answer = %q, %v", got, err)
	}
	if asked.Type != SubagentQuestion || asked.From != "block:2" || asked.Question != "Which?" {
		t.Errorf("asked %+v", asked)
	}
	answer = nil
	if got, _ := QuestionParent("block:1", "", "block:2", "Which?"); got != "Your question went to the agent that started you." {
		t.Errorf("answer = %q", got)
	}

	// A subagent on another machine has no record of its parent's pane to go by: it asks on
	// the socket it was given.
	Unpublish("block:1", SocketOf("block:1"))
	answer = text("Over the link.")
	forwarded := listen(t, func(message Message) (*string, error) {
		asked = message
		return answer, nil
	})
	if got, err := QuestionParent("block:1", forwarded, "block:7", "Where?"); err != nil || got != "Over the link." || asked.From != "block:7" {
		t.Errorf("over the link: %q, %v, asked %+v", got, err, asked)
	}
}

func TestAChatCanListenWhereItsParentSaysOverAStaleSocketAndLeavesTheFolderWhenItCloses(t *testing.T) {
	folder := sockettest.ShortTempDir(t)
	file := filepath.Join(folder, "links", "ab12", "chat.sock")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	socket := NewAt(func(Message) (*string, error) { return text("here"), nil }, file)
	path, err := socket.Path()
	if err != nil || path != file {
		t.Fatalf("Path = %q, %v", path, err)
	}
	if answer, err := Send(file, Message{Type: ListSubagents}); err != nil || answer == nil || *answer != "here" {
		t.Errorf("answer = %v, %v", answer, err)
	}
	socket.Close()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the socket is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(file)); err != nil {
		t.Errorf("the folder it was told to listen in is gone: %v", err)
	}
}

func TestExpandHomeReadsALeadingTildeAsTheHomeFolderAndLeavesOtherPathsAlone(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	for file, want := range map[string]string{
		"~/.local/x.sock": "/home/someone/.local/x.sock",
		"~":               "/home/someone",
		"/tmp/x.sock":     "/tmp/x.sock",
		"~other/x":        "~other/x",
	} {
		if got := ExpandHome(file); got != want {
			t.Errorf("ExpandHome(%q) = %q, want %q", file, got, want)
		}
	}
}
