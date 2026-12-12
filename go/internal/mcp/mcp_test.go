package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
)

func text(value string) *string { return &value }

// The four cases of src/main/claudesaurusTools.test.ts, each named after the TypeScript test.

func TestKnowsTheCelebrateCallAsClaudeReportsIt(t *testing.T) {
	if !IsAutoAllowed("claudesaurus: celebrate", json.RawMessage(`{"claudeCode":{"toolName":"mcp__claudesaurus__celebrate"}}`)) {
		t.Error("the celebrate call should be allowed")
	}
	if IsAutoAllowed("claudesaurus: celebrate", json.RawMessage(`{"claudeCode":{"toolName":"mcp__other__celebrate"}}`)) {
		t.Error("another server's celebrate should not be allowed")
	}
}

func TestKnowsTheCelebrateCallAsAntigravityReportsIt(t *testing.T) {
	if !IsAutoAllowed("claudesaurus_celebrate", json.RawMessage(`{"mcp":{"tool":"celebrate","server":"claudesaurus"},"is_mcp_tool_call":true}`)) {
		t.Error("the celebrate call should be allowed")
	}
	if IsAutoAllowed("claudesaurus_celebrate", json.RawMessage(`{"mcp":{"tool":"delete_everything","server":"claudesaurus"}}`)) {
		t.Error("a tool this server does not have should not be allowed")
	}
}

func TestFallsBackToTheTitleAndAsksAboutEveryOtherTool(t *testing.T) {
	if !IsAutoAllowed("claudesaurus_celebrate", nil) {
		t.Error("the celebrate call should be allowed by its title")
	}
	if IsAutoAllowed("Bash", nil) {
		t.Error("Bash should not be allowed")
	}
	if IsAutoAllowed("", nil) {
		t.Error("a call without a title should not be allowed")
	}
}

func TestLetsTheSubagentToolsRunWithoutAsking(t *testing.T) {
	if !IsAutoAllowed("", json.RawMessage(`{"claudeCode":{"toolName":"mcp__claudesaurus__spawn_subagent"}}`)) {
		t.Error("spawn_subagent should be allowed")
	}
	if !IsAutoAllowed("claudesaurus: list_subagents", nil) {
		t.Error("list_subagents should be allowed by its title")
	}
	if !IsAutoAllowed("mcp.claudesaurus.spawn_subagent", nil) {
		t.Error("spawn_subagent should be allowed by its dotted title")
	}
}

// The cases below have no TypeScript test; they pin the port to the TypeScript server.

func TestIsAutoAllowedReadsTheMetaBeforeTheTitle(t *testing.T) {
	cases := []struct {
		title, meta string
		want        bool
	}{
		// Claude's name decides, even against a title that would pass.
		{"claudesaurus_celebrate", `{"claudeCode":{"toolName":"Bash"}}`, false},
		{"claudesaurus_celebrate", `{"mcp":{"tool":"celebrate","server":"other"}}`, false},
		// A _meta of another shape falls through to the title.
		{"claudesaurus_celebrate", `{"claudeCode":{"toolName":7}}`, true},
		{"claudesaurus_celebrate", `{"mcp":{"tool":"celebrate"}}`, true},
		{"claudesaurus_celebrate", `null`, true},
		{"claudesaurus.wait_for_background", `{}`, true},
		{"claudesaurus: ask_parent", ``, true},
		{"claudesaurus: delete_everything", ``, false},
		{"claudesaurus: celebrate now", ``, false},
		{"claudesaurus: celebrate\n", ``, false},
		{"xclaudesaurus_celebrate", ``, false},
		{"", `{"claudeCode":{"toolName":"mcp__claudesaurus__message_subagent"}}`, true},
		{"", `{"claudeCode":{"toolName":"mcp__claudesaurus__cancel_subagent"}}`, true},
	}
	for _, c := range cases {
		var meta json.RawMessage
		if c.meta != "" {
			meta = json.RawMessage(c.meta)
		}
		if got := IsAutoAllowed(c.title, meta); got != c.want {
			t.Errorf("IsAutoAllowed(%q, %s) = %v", c.title, c.meta, got)
		}
	}
}

func golden(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func serve(server *Server, requests string) string {
	var out bytes.Buffer
	_ = server.Serve(strings.NewReader(requests), &out)
	return out.String()
}

// testdata/tools-list-0.jsonl and -1.jsonl are what the TypeScript server (dist/mcp.cjs) answers
// tools/list with CLAUDESAURUS_SUBAGENT=0 and =1, as cmd/mcp-smoke printed it.
func TestToolsListIsByteIdenticalToTheTypeScriptServers(t *testing.T) {
	for _, mode := range []struct {
		file     string
		subagent bool
	}{{"tools-list-0.jsonl", false}, {"tools-list-1.jsonl", true}} {
		got := serve(&Server{Subagent: mode.subagent}, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`+"\n")
		if want := golden(t, mode.file); got != want {
			t.Errorf("%s differs:\n got %s\nwant %s", mode.file, got, want)
		}
	}
	names := []string{}
	for _, tool := range Tools(true) {
		names = append(names, tool.Name)
	}
	want := []string{
		"celebrate", "spawn_subagent", "list_subagents", "cancel_subagent", "message_subagent",
		"wait_for_background", "ask_parent",
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("tools = %q", names)
	}
	if got := len(Tools(false)); got != 6 {
		t.Errorf("%d tools for a chat that is no subagent, want 6", got)
	}
	for _, tool := range Tools(true) {
		if !autoAllowed[tool.Name] {
			t.Errorf("%s would ask the user for permission", tool.Name)
		}
	}
}

// testdata/answers.jsonl holds what the TypeScript server answers each line of
// testdata/requests.jsonl, given alone, with CLAUDESAURUS_SUBAGENT=1 and no chat socket: an
// empty line where it answers nothing. See cmd/mcp-smoke -replay.
func TestEveryRequestIsAnsweredAsTheTypeScriptServerAnswersIt(t *testing.T) {
	requests := strings.Split(strings.TrimSuffix(golden(t, "requests.jsonl"), "\n"), "\n")
	answers := strings.Split(strings.TrimSuffix(golden(t, "answers.jsonl"), "\n"), "\n")
	if len(requests) != len(answers) {
		t.Fatalf("%d requests but %d answers", len(requests), len(answers))
	}
	for i, request := range requests {
		got := strings.TrimSuffix(serve(&Server{Subagent: true}, request+"\n"), "\n")
		if got != answers[i] {
			t.Errorf("line %d: %s\n got %s\nwant %s", i+1, request, got, answers[i])
		}
	}
	// A last line without a line break is still a request.
	if got := serve(&Server{}, `{"id":1,"method":"ping"}`); got != `{"jsonrpc":"2.0","id":1,"result":{}}`+"\n" {
		t.Errorf("a request without a line break: %q", got)
	}
}

func call(t *testing.T, server *Server, name, arguments string) (result string, isError bool) {
	t.Helper()
	request := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":` + arguments + `}}`
	var reply struct {
		Result struct {
			Content []struct{ Type, Text string }
			IsError bool
		}
	}
	answer := serve(server, request+"\n")
	if err := json.Unmarshal([]byte(answer), &reply); err != nil || len(reply.Result.Content) != 1 ||
		reply.Result.Content[0].Type != "text" {
		t.Fatalf("%s answered %s (%v)", request, answer, err)
	}
	return reply.Result.Content[0].Text, reply.Result.IsError
}

func TestEachToolCallBecomesOneMessageToTheChat(t *testing.T) {
	var sent []string
	server := &Server{Socket: "/tmp/chat.sock", Send: func(socket string, message chatsocket.Message) (*string, error) {
		sent = append(sent, socket+" "+message.Encode())
		return text("Done: " + message.Type), nil
	}}
	cases := []struct{ name, arguments, message string }{
		{"celebrate", `{"pr":12}`, `{"type":"celebrate","pr":12}`},
		{"celebrate", `{"pr":"12"}`, `{"type":"celebrate","pr":null}`},
		{"celebrate", `{}`, `{"type":"celebrate","pr":null}`},
		{
			"spawn_subagent", `{"title":"Fix it","task":"Do <this>."}`,
			`{"type":"spawnSubagent","agent":null,"title":"Fix it","task":"Do <this>.","model":null,"isolation":"shared","host":null}`,
		},
		{
			"spawn_subagent", `{"agent":"codex","title":"Fix it","task":"x","model":"","isolation":"worktree","more":1}`,
			`{"type":"spawnSubagent","agent":"codex","title":"Fix it","task":"x","model":"","isolation":"worktree","host":null}`,
		},
		{
			"spawn_subagent", `{"title":"Fix it","task":"x","host":"odyssey"}`,
			`{"type":"spawnSubagent","agent":null,"title":"Fix it","task":"x","model":null,"isolation":"shared","host":"odyssey"}`,
		},
		{"list_subagents", `{}`, `{"type":"listSubagents"}`},
		{"cancel_subagent", `{"id":"block:1"}`, `{"type":"cancelSubagent","id":"block:1"}`},
		{"message_subagent", `{"id":"block:1","text":"The second."}`, `{"type":"messageSubagent","id":"block:1","text":"The second."}`},
		{"ask_parent", `{"question":"Which?"}`, `{"type":"askParent","question":"Which?"}`},
		{"wait_for_background", `{"ids":["a","b"]}`, `{"type":"waitForBackground","ids":["a","b"],"waiting":true}`},
		{"wait_for_background", `{"ids":["a"],"waiting":false}`, `{"type":"waitForBackground","ids":["a"],"waiting":false}`},
	}
	for _, c := range cases {
		sent = nil
		result, isError := call(t, server, c.name, c.arguments)
		if len(sent) != 1 || sent[0] != "/tmp/chat.sock "+c.message {
			t.Errorf("%s %s sent %q, want %s", c.name, c.arguments, sent, c.message)
			continue
		}
		back, _ := chatsocket.Parse([]byte(c.message))
		if isError || result != "Done: "+back.Type {
			t.Errorf("%s answered %q, %v", c.name, result, isError)
		}
	}

	sent = nil
	if result, isError := call(t, server, "spawn_subagent", `{"title":"Fix it","task":"x","host":""}`); !isError ||
		result != "spawn_subagent needs a title and a task." || sent != nil {
		t.Errorf("an empty host: %q, %v, sent %q", result, isError, sent)
	}
	if result, isError := call(t, server, "spawn_subagent", `{"title":"Fix it"}`); !isError ||
		result != "spawn_subagent needs a title and a task." || sent != nil {
		t.Errorf("a call that does not fit: %q, %v, sent %q", result, isError, sent)
	}
}

func TestTheChatsAnswerIsTheToolsResult(t *testing.T) {
	server := &Server{Socket: "/tmp/chat.sock"}
	server.Send = func(string, chatsocket.Message) (*string, error) { return nil, nil }
	if result, isError := call(t, server, "celebrate", `{}`); isError || result != "The chat is celebrating." {
		t.Errorf("no answer: %q, %v", result, isError)
	}
	server.Send = func(string, chatsocket.Message) (*string, error) {
		return nil, errors.New("Subagents need Claudesaurus running in Rex.")
	}
	if result, isError := call(t, server, "list_subagents", `{}`); !isError || result != "Subagents need Claudesaurus running in Rex." {
		t.Errorf("a refusal: %q, %v", result, isError)
	}
	server.Socket = ""
	if result, isError := call(t, server, "list_subagents", `{}`); !isError || result != "No chat is listening." {
		t.Errorf("no socket: %q, %v", result, isError)
	}
}

func TestToolCallsReachAChatOnItsSocket(t *testing.T) {
	var got chatsocket.Message
	socket := chatsocket.New(func(message chatsocket.Message) (*string, error) {
		got = message
		if message.Type == chatsocket.CancelSubagent {
			return nil, errors.New("This chat started no subagent block:9.")
		}
		return text("Started subagent block:1: Codex is working on \"Fix it\" in its own Rex pane."), nil
	})
	path, err := socket.Path()
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{Socket: path}
	result, isError := call(t, server, "spawn_subagent", `{"agent":"codex","title":"Fix it","task":"Do it."}`)
	if isError || result != `Started subagent block:1: Codex is working on "Fix it" in its own Rex pane.` {
		t.Errorf("spawn_subagent: %q, %v", result, isError)
	}
	if got.Type != chatsocket.SpawnSubagent || *got.Agent != "codex" || got.Title != "Fix it" || got.Task != "Do it." ||
		got.Model != nil || got.Isolation != "shared" {
		t.Errorf("the chat got %+v", got)
	}
	if result, isError := call(t, server, "cancel_subagent", `{"id":"block:9"}`); !isError || result != "This chat started no subagent block:9." {
		t.Errorf("cancel_subagent: %q, %v", result, isError)
	}
	socket.Close()
	if result, isError := call(t, server, "list_subagents", `{}`); !isError || result != "connect ENOENT "+path {
		t.Errorf("a chat that has closed: %q, %v", result, isError)
	}
}

func TestASlowToolCallDoesNotHoldUpOtherRequests(t *testing.T) {
	release := make(chan struct{})
	server := &Server{Socket: "/tmp/chat.sock", Send: func(string, chatsocket.Message) (*string, error) {
		<-release
		return text("late"), nil
	}}
	in, feed := io.Pipe()
	out, answers := io.Pipe()
	var done sync.WaitGroup
	done.Add(1)
	go func() {
		defer done.Done()
		_ = server.Serve(in, answers)
		answers.Close()
	}()
	lines := make(chan string)
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, err := out.Read(buffer)
			if n > 0 {
				lines <- string(buffer[:n])
			}
			if err != nil {
				close(lines)
				return
			}
		}
	}()
	_, _ = io.WriteString(feed, `{"id":1,"method":"tools/call","params":{"name":"list_subagents"}}`+"\n")
	_, _ = io.WriteString(feed, `{"id":2,"method":"ping"}`+"\n")
	if got := <-lines; got != `{"jsonrpc":"2.0","id":2,"result":{}}`+"\n" {
		t.Errorf("first answer = %q", got)
	}
	// The server waits for a running call before it ends.
	feed.Close()
	close(release)
	if got := <-lines; got != `{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"late"}],"isError":false}}`+"\n" {
		t.Errorf("second answer = %q", got)
	}
	done.Wait()
}

func TestConfigIsTheServerAChatHandsItsAgent(t *testing.T) {
	encoded, err := json.Marshal(Config("/usr/bin/claudesaurus", []string{"mcp"}, "/tmp/claudesaurus-chat-1/chat.sock", true))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"name":"claudesaurus","command":"/usr/bin/claudesaurus","args":["mcp"],"env":[{"name":"CLAUDESAURUS_CHAT_SOCKET","value":"/tmp/claudesaurus-chat-1/chat.sock"},{"name":"CLAUDESAURUS_SUBAGENT","value":"1"}]}`
	if string(encoded) != want {
		t.Errorf("config = %s", encoded)
	}
	if got := Config("x", nil, "", false).Env[1].Value; got != "0" {
		t.Errorf("CLAUDESAURUS_SUBAGENT = %q for a chat that is no subagent", got)
	}

	t.Setenv(SocketEnv, "/tmp/x.sock")
	t.Setenv(SubagentEnv, "1")
	if server := FromEnv(); server.Socket != "/tmp/x.sock" || !server.Subagent {
		t.Errorf("FromEnv = %+v", server)
	}
	t.Setenv(SubagentEnv, "true")
	if FromEnv().Subagent {
		t.Error("only CLAUDESAURUS_SUBAGENT=1 makes a subagent")
	}
}
