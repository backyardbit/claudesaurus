package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// peer is the agent's end of a connection: what the Conn writes arrives on lines, and write sends
// it a message.
type peer struct {
	t     *testing.T
	conn  *Conn
	lines chan string
	in    *io.PipeWriter
}

func connect(t *testing.T, setup func(*Conn)) *peer {
	t.Helper()
	fromAgent, toClient := io.Pipe()
	fromClient, toAgent := io.Pipe()
	conn := New()
	if setup != nil {
		setup(conn)
	}
	conn.Start(fromAgent, toAgent)
	p := &peer{t: t, conn: conn, lines: make(chan string, 64), in: toClient}
	go func() {
		scanner := bufio.NewScanner(fromClient)
		scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
		for scanner.Scan() {
			p.lines <- scanner.Text()
		}
		close(p.lines)
	}()
	t.Cleanup(func() {
		conn.Close()
		toClient.Close()
		fromClient.Close()
	})
	return p
}

func (p *peer) write(line string) {
	p.t.Helper()
	if _, err := io.WriteString(p.in, line+"\n"); err != nil {
		p.t.Fatal(err)
	}
}

func (p *peer) read() string {
	p.t.Helper()
	select {
	case line, ok := <-p.lines:
		if !ok {
			p.t.Fatal("the connection wrote nothing more")
		}
		return line
	case <-time.After(5 * time.Second):
		p.t.Fatal("timed out waiting for the connection to write")
		return ""
	}
}

func (p *peer) expect(want string) {
	p.t.Helper()
	if got := p.read(); got != want {
		p.t.Errorf("wrote %s\n want %s", got, want)
	}
}

var background = context.Background()

func TestARequestIsNumberedFromZeroAndGetsItsResponse(t *testing.T) {
	p := connect(t, nil)
	results := make(chan string, 2)
	go func() {
		result, err := p.conn.Request(background, "initialize", protocol.Object{{Key: "protocolVersion", Value: 1}})
		if err != nil {
			t.Error(err)
		}
		results <- string(result)
	}()
	p.expect(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1}}`)
	p.write(`{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":1,"extra":"<kept>"}}`)
	if got := <-results; got != `{"protocolVersion":1,"extra":"<kept>"}` {
		t.Errorf("result %s", got)
	}
	go func() {
		_, err := p.conn.Request(background, "session/list", nil)
		results <- err.Error()
	}()
	p.expect(`{"jsonrpc":"2.0","id":1,"method":"session/list"}`)
	p.write(`{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"Authentication required","data":{"why":"expired"}}}`)
	if got := <-results; got != "Authentication required" {
		t.Errorf("error %q", got)
	}
}

func TestAnErrorResponseKeepsItsCodeAndData(t *testing.T) {
	p := connect(t, nil)
	done := make(chan error, 1)
	go func() {
		_, err := p.conn.Request(background, "session/new", nil)
		done <- err
	}()
	p.read()
	p.write(`{"jsonrpc":"2.0","id":0,"error":{"code":-32000,"message":"Authentication required","data":{"why":"expired"}}}`)
	var failure *RPCError
	if err := <-done; !errors.As(err, &failure) || failure.Code != CodeAuthRequired || string(failure.Data) != `{"why":"expired"}` {
		t.Errorf("error %#v", err)
	}
}

func TestNotificationsAreHandledInOrderBeforeTheResponseThatFollowsThem(t *testing.T) {
	var mu sync.Mutex
	seen := []string{}
	note := func(event string) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, event)
	}
	p := connect(t, func(c *Conn) {
		c.OnNotification("session/update", func(_ string, params json.RawMessage) {
			time.Sleep(time.Millisecond)
			text, _ := protocol.AsString(protocol.Field(params, "n"))
			note("update " + text)
		})
	})
	done := make(chan struct{})
	go func() {
		_, release, err := p.conn.Call(background, "session/prompt", nil)
		if err != nil {
			t.Error(err)
		}
		time.Sleep(5 * time.Millisecond)
		note("response")
		release()
		close(done)
	}()
	p.read()
	p.write(`{"jsonrpc":"2.0","method":"session/update","params":{"n":"1"}}`)
	p.write(`{"jsonrpc":"2.0","method":"session/update","params":{"n":"2"}}`)
	p.write(`{"jsonrpc":"2.0","id":0,"result":{}}`)
	p.write(`{"jsonrpc":"2.0","method":"session/update","params":{"n":"3"}}`)
	<-done
	want := []string{"update 1", "update 2", "response", "update 3"}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		got := append([]string(nil), seen...)
		mu.Unlock()
		if reflect.DeepEqual(got, want) {
			return
		}
		if time.Now().After(deadline) || len(got) > len(want) {
			t.Fatalf("saw %v, want %v", got, want)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestARequestNothingHandlesIsAnsweredMethodNotFound(t *testing.T) {
	p := connect(t, nil)
	p.write(`{"jsonrpc":"2.0","id":"agent-1","method":"fs/read_text_file","params":{"path":"/etc/passwd"}}`)
	p.expect(`{"jsonrpc":"2.0","id":"agent-1","error":{"code":-32601,"message":"\"Method not found\": fs/read_text_file","data":{"method":"fs/read_text_file"}}}`)
}

func TestARequestIsAnsweredUnderTheIdItCameWithWhateverItsType(t *testing.T) {
	p := connect(t, func(c *Conn) {
		c.OnRequest("echo", func(_ string, params json.RawMessage, reply *Responder) { reply.Reply(params) })
		c.OnRequest("*", func(method string, _ json.RawMessage, reply *Responder) {
			reply.Reply(protocol.Object{{Key: "fallback", Value: method}})
		})
	})
	p.write(`{"jsonrpc":"2.0","id":"agent-1","method":"echo","params":{"b":1,"a":"<x>"}}`)
	p.expect(`{"jsonrpc":"2.0","id":"agent-1","result":{"b":1,"a":"<x>"}}`)
	p.write(`{"jsonrpc":"2.0","id":7,"method":"echo","params":[1]}`)
	p.expect(`{"jsonrpc":"2.0","id":7,"result":[1]}`)
	p.write(`{"jsonrpc":"2.0","id":null,"method":"echo"}`)
	p.expect(`{"jsonrpc":"2.0","id":null,"result":null}`)
	p.write(`{"jsonrpc":"2.0","id":8,"method":"_x.ai/ask_user_question"}`)
	p.expect(`{"jsonrpc":"2.0","id":8,"result":{"fallback":"_x.ai/ask_user_question"}}`)
}

func TestAHandlersErrorBecomesAnErrorResponse(t *testing.T) {
	p := connect(t, func(c *Conn) {
		c.OnRequest("rpc", func(_ string, _ json.RawMessage, reply *Responder) { reply.Fail(InvalidParams("no mode")) })
		c.OnRequest("plain", func(_ string, _ json.RawMessage, reply *Responder) { reply.Fail(errors.New("boom")) })
		c.OnRequest("twice", func(_ string, _ json.RawMessage, reply *Responder) {
			reply.Reply("first")
			reply.Reply("second")
			reply.Fail(errors.New("third"))
		})
	})
	p.write(`{"jsonrpc":"2.0","id":1,"method":"rpc"}`)
	p.expect(`{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"Invalid params","data":{"details":"no mode"}}}`)
	p.write(`{"jsonrpc":"2.0","id":2,"method":"plain"}`)
	p.expect(`{"jsonrpc":"2.0","id":2,"error":{"code":-32603,"message":"Internal error","data":{"details":"boom"}}}`)
	p.write(`{"jsonrpc":"2.0","id":3,"method":"twice"}`)
	p.expect(`{"jsonrpc":"2.0","id":3,"result":"first"}`)
	p.write(`{"jsonrpc":"2.0","id":4,"method":"rpc"}`)
	p.expect(`{"jsonrpc":"2.0","id":4,"error":{"code":-32602,"message":"Invalid params","data":{"details":"no mode"}}}`)
}

func TestCancelRequestCancelsTheHandlersContext(t *testing.T) {
	p := connect(t, func(c *Conn) {
		c.OnRequest("session/request_permission", func(_ string, _ json.RawMessage, reply *Responder) {
			context.AfterFunc(reply.Context(), func() { reply.Reply(PermissionCancelled()) })
		})
		c.OnRequest("slow", Async(func(ctx context.Context, _ json.RawMessage) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}))
	})
	p.write(`{"jsonrpc":"2.0","id":"agent-1","method":"session/request_permission"}`)
	p.write(`{"jsonrpc":"2.0","method":"$/cancel_request","params":{"requestId":"agent-1"}}`)
	p.expect(`{"jsonrpc":"2.0","id":"agent-1","result":{"outcome":{"outcome":"cancelled"}}}`)
	p.write(`{"jsonrpc":"2.0","id":5,"method":"slow"}`)
	p.write(`{"jsonrpc":"2.0","method":"$/cancel_request","params":{"requestId": 5}}`)
	p.expect(`{"jsonrpc":"2.0","id":5,"error":{"code":-32800,"message":"Request cancelled"}}`)
}

func TestTheEndOfTheAgentsOutputFailsEveryPendingRequestAndCancelsItsOwn(t *testing.T) {
	cancelled := make(chan struct{})
	p := connect(t, func(c *Conn) {
		c.OnRequest("ask", func(_ string, _ json.RawMessage, reply *Responder) {
			context.AfterFunc(reply.Context(), func() { close(cancelled) })
		})
	})
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := p.conn.Request(background, "session/prompt", nil)
			errs <- err
		}()
	}
	p.read()
	p.read()
	p.write(`{"jsonrpc":"2.0","id":"a","method":"ask"}`)
	p.in.Close()
	for range 2 {
		if err := <-errs; !errors.Is(err, ErrClosed) || err.Error() != "ACP connection closed" {
			t.Errorf("error %v", err)
		}
	}
	<-cancelled
	<-p.conn.Done()
	if _, err := p.conn.Request(background, "late", nil); !errors.Is(err, ErrClosed) {
		t.Errorf("a request after the close gave %v", err)
	}
	if err := p.conn.Notify("late", nil); !errors.Is(err, ErrClosed) {
		t.Errorf("a notification after the close gave %v", err)
	}
}

func TestWhatIsNotAMessageIsRefusedWithoutClosingTheConnection(t *testing.T) {
	notified := make(chan string, 1)
	p := connect(t, func(c *Conn) {
		c.OnNotification("*", func(method string, _ json.RawMessage) { notified <- method })
	})
	p.write(`[{"jsonrpc":"2.0","id":1,"method":"a"}]`)
	p.expect(`{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"Invalid request: JSON-RPC batches are not supported"}}`)
	p.write(`{not json`)
	p.expect(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Parse error"}}`)
	p.write(`{"jsonrpc":"2.0","hello":"<there>"}`)
	p.expect(`{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"Invalid request","data":{"jsonrpc":"2.0","hello":"<there>"}}}`)
	p.write(``)
	p.write(`{"jsonrpc":"2.0","id":99,"result":{}}`)
	p.write(`   {"jsonrpc":"2.0","method":"_x.ai/task_completed","params":{}}  `)
	if got := <-notified; got != "_x.ai/task_completed" {
		t.Errorf("notified of %q", got)
	}
}

func TestACallWhoseContextEndsIsWithdrawn(t *testing.T) {
	p := connect(t, nil)
	ctx, cancel := context.WithCancel(background)
	done := make(chan error, 1)
	go func() {
		_, err := p.conn.Request(ctx, "session/prompt", nil)
		done <- err
	}()
	p.expect(`{"jsonrpc":"2.0","id":0,"method":"session/prompt"}`)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	p.expect(`{"jsonrpc":"2.0","method":"$/cancel_request","params":{"requestId":0}}`)
	p.write(`{"jsonrpc":"2.0","id":0,"result":{}}`)
	go p.conn.Notify("still/alive", nil)
	p.expect(`{"jsonrpc":"2.0","method":"still/alive"}`)
}

func TestALongLineIsReadWhole(t *testing.T) {
	got := make(chan int, 1)
	p := connect(t, func(c *Conn) {
		c.OnNotification("session/update", func(_ string, params json.RawMessage) {
			text, _ := protocol.AsString(protocol.Field(params, "text"))
			got <- len(text)
		})
	})
	p.write(`{"jsonrpc":"2.0","method":"session/update","params":{"text":"` + strings.Repeat("x", 3_000_000) + `"}}`)
	if n := <-got; n != 3_000_000 {
		t.Errorf("read %d characters", n)
	}
}

func TestTypedRequestsWriteTheParamsTheTypeScriptWrites(t *testing.T) {
	p := connect(t, nil)
	answer := func(want, result string) {
		t.Helper()
		line := p.read()
		id := protocol.Field([]byte(line), "id")
		if got := strings.Replace(line, `"id":`+string(id)+`,`, "", 1); got != want {
			t.Errorf("wrote %s\n want %s", got, want)
		}
		p.write(`{"jsonrpc":"2.0","id":` + string(id) + `,"result":` + result + `}`)
	}
	go answer(
		`{"jsonrpc":"2.0","method":"initialize","params":{"protocolVersion":1,"clientInfo":{"name":"claudesaurus","title":"Claudesaurus","version":"0.1.0"},"clientCapabilities":{"terminal":false}}}`,
		`{"protocolVersion":1,"agentInfo":{"name":"a","version":"0.110.0"},"agentCapabilities":{"loadSession":true,"promptCapabilities":{"image":true,"embeddedContext":true},"sessionCapabilities":{"list":{},"systemPrompt":null}},"authMethods":[{"id":"login","name":"Log in","type":"terminal","args":["login"],"env":{"Z":"1","A":"2"}},{"id":"key","name":"Key","description":"Use a key"},{"name":"broken"}],"_meta":{"steering":{"supported":true}}}`,
	)
	initialized, err := p.conn.Initialize(background, InitializeRequest{
		ProtocolVersion:    1,
		ClientInfo:         Implementation{Name: "claudesaurus", Title: "Claudesaurus", Version: "0.1.0"},
		ClientCapabilities: protocol.Object{{Key: "terminal", Value: false}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := InitializeResponse{
		AgentVersion: "0.110.0", LoadSession: true, ListSessions: true, EmbeddedContext: true,
		AuthMethods: []AuthMethod{
			{ID: "login", Name: "Log in", Type: "terminal", Args: []string{"login"}, Env: []EnvVariable{{"Z", "1"}, {"A", "2"}}},
			{ID: "key", Name: "Key", Description: protocol.Ptr("Use a key")},
		},
		Meta: json.RawMessage(`{"steering":{"supported":true}}`),
	}
	if !reflect.DeepEqual(initialized, want) {
		t.Errorf("got  %+v\nwant %+v", initialized, want)
	}

	servers := []McpServer{{Name: "claudesaurus", Command: "/usr/bin/node", Args: []string{"mcp.cjs"}, Env: []EnvVariable{{"A", "1"}}}}
	meta := protocol.Object{{Key: "claudeCode", Value: protocol.Object{}}}
	prompt := &SystemPrompt{Mode: "append", Content: []ContentBlock{TextBlock("guide")}}
	go answer(
		`{"jsonrpc":"2.0","method":"session/new","params":{"cwd":"/w","mcpServers":[{"name":"claudesaurus","command":"/usr/bin/node","args":["mcp.cjs"],"env":[{"name":"A","value":"1"}]}],"_meta":{"claudeCode":{}},"systemPrompt":{"mode":"append","content":[{"type":"text","text":"guide"}]}}}`,
		`{"sessionId":"s1","configOptions":[{"id":"fast","name":"Fast","type":"boolean","currentValue":true},{"id":"bad"}]}`,
	)
	session, err := p.conn.NewSession(background, SessionRequest{Cwd: "/w", McpServers: servers, Meta: meta, SystemPrompt: prompt})
	if err != nil || session.SessionID != "s1" || len(session.ConfigOptions) != 1 {
		t.Errorf("session %+v %v", session, err)
	}

	go answer(`{"jsonrpc":"2.0","method":"session/load","params":{"sessionId":"s1","cwd":"/w","mcpServers":[]}}`, `{}`)
	if loaded, err := p.conn.LoadSession(background, SessionRequest{SessionID: "s1", Cwd: "/w"}); err != nil || len(loaded.ConfigOptions) != 0 {
		t.Errorf("loaded %+v %v", loaded, err)
	}

	go answer(
		`{"jsonrpc":"2.0","method":"session/list","params":{"cwd":"/w","cursor":null}}`,
		`{"sessions":[{"sessionId":"a","cwd":"/w","title":"T","updatedAt":"2026-01-01T00:00:00Z"},{"sessionId":"b","cwd":"/w","title":null}],"nextCursor":"page-2"}`,
	)
	listed, err := p.conn.ListSessions(background, ListSessionsRequest{Cwd: "/w"})
	if err != nil || len(listed.Sessions) != 2 || *listed.Sessions[0].Title != "T" || listed.Sessions[1].UpdatedAt != nil || *listed.NextCursor != "page-2" {
		t.Errorf("listed %+v %v", listed, err)
	}

	blocks := []ContentBlock{
		ResourceBlock("claudesaurus://display-guide", "text/markdown", "guide"),
		ImageBlock(protocol.PromptImage{Data: "aGk=", MimeType: "image/png"}),
		TextBlock("hi"),
	}
	go answer(
		`{"jsonrpc":"2.0","method":"session/prompt","params":{"sessionId":"s1","prompt":[{"type":"resource","resource":{"uri":"claudesaurus://display-guide","mimeType":"text/markdown","text":"guide"}},{"type":"image","data":"aGk=","mimeType":"image/png"},{"type":"text","text":"hi"}]}}`,
		`{"stopReason":"end_turn"}`,
	)
	if ended, err := p.conn.Prompt(background, PromptRequest{SessionID: "s1", Prompt: blocks}); err != nil || ended.StopReason != protocol.StopEndTurn {
		t.Errorf("ended %+v %v", ended, err)
	}

	go answer(
		`{"jsonrpc":"2.0","method":"_session/steering","params":{"sessionId":"s1","prompt":[{"type":"text","text":"hi"}],"_meta":{"steering":{"idleBehavior":"promptRequired"}}}}`,
		`{"outcome":"promptRequired"}`,
	)
	if steered, err := p.conn.Steer(background, SteerRequest{SessionID: "s1", Prompt: blocks[2:]}); err != nil || steered.Outcome != "promptRequired" {
		t.Errorf("steered %+v %v", steered, err)
	}

	go answer(`{"jsonrpc":"2.0","method":"session/set_config_option","params":{"sessionId":"s1","configId":"mode","value":"auto"}}`, `{"configOptions":[]}`)
	if _, err := p.conn.SetConfigOption(background, SetConfigOptionRequest{SessionID: "s1", ConfigID: "mode", Value: protocol.TextValue("auto")}); err != nil {
		t.Error(err)
	}
	go answer(`{"jsonrpc":"2.0","method":"session/set_config_option","params":{"sessionId":"s1","configId":"fast","type":"boolean","value":true}}`, `{"configOptions":[]}`)
	if _, err := p.conn.SetConfigOption(background, SetConfigOptionRequest{SessionID: "s1", ConfigID: "fast", Value: protocol.BoolValue(true)}); err != nil {
		t.Error(err)
	}

	go answer(`{"jsonrpc":"2.0","method":"authenticate","params":{"methodId":"key"}}`, `{}`)
	if err := p.conn.Authenticate(background, "key"); err != nil {
		t.Error(err)
	}

	if err := p.conn.Cancel("s1"); err != nil {
		t.Error(err)
	}
	p.expect(`{"jsonrpc":"2.0","method":"session/cancel","params":{"sessionId":"s1"}}`)
}

func TestReadsTheParamsOfTheAgentsRequests(t *testing.T) {
	var permission PermissionRequest
	text := `{"sessionId":"s","toolCall":{"toolCallId":"t","title":"Run","_meta":{"claudeCode":{"toolName":"Bash"}}},"options":[{"optionId":"a","name":"Allow","kind":"allow_once"}]}`
	if err := json.Unmarshal([]byte(text), &permission); err != nil {
		t.Fatal(err)
	}
	if permission.ToolCall.ToolCallID != "t" || *permission.ToolCall.Title != "Run" || permission.Options[0].Kind != "allow_once" {
		t.Errorf("permission %+v", permission)
	}

	var form, link, other ElicitationRequest
	if err := json.Unmarshal([]byte(`{"sessionId":"s","mode":"form","message":"Which?","toolCallId":"t","requestedSchema":{"type":"object","properties":{"b":{},"a":{}}}}`), &form); err != nil {
		t.Fatal(err)
	}
	if form.ToolCallID != "t" || !reflect.DeepEqual(form.RequestedSchema.PropertyKeys(), []string{"b", "a"}) {
		t.Errorf("form %+v", form)
	}
	if err := json.Unmarshal([]byte(`{"sessionId":"s","mode":"url","message":"Sign in","url":"https://example.com","elicitationId":"e"}`), &link); err != nil {
		t.Fatal(err)
	}
	if link.URL != "https://example.com" || link.ElicitationID != "e" || link.ToolCallID != "" {
		t.Errorf("link %+v", link)
	}
	if err := json.Unmarshal([]byte(`{"mode":"voice","message":"Say it"}`), &other); err != nil || other.Mode != "voice" {
		t.Errorf("other %+v %v", other, err)
	}
	for _, bad := range []string{`{"mode":"form","message":"m"}`, `{"mode":"url","message":"m","url":"https://x"}`, `{"mode":"form"}`} {
		if err := json.Unmarshal([]byte(bad), &ElicitationRequest{}); err == nil {
			t.Errorf("read %s", bad)
		}
	}

	var update SessionNotification
	if err := json.Unmarshal([]byte(`{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hi"}}}`), &update); err != nil {
		t.Fatal(err)
	}
	if text, _ := update.Update.ChunkText(); update.SessionID != "s" || text != "hi" {
		t.Errorf("update %+v", update)
	}
	if err := json.Unmarshal([]byte(`{"sessionId":"s","update":{"sessionUpdate":4}}`), &SessionNotification{}); err == nil {
		t.Error("read an update whose kind is not a string")
	}
}
