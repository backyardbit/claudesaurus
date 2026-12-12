package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/agent/agenttest"
	"github.com/backyardbit/claudesaurus/go/internal/app"
	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
	"github.com/backyardbit/claudesaurus/go/internal/chatsocket/sockettest"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// These tests run the whole main process, launcher included, as a user's terminal would: this
// test binary started again as `claudesaurus`. The page is the debug transport (JSON lines), and
// the agent is the stand-in of internal/agent/agenttest, which the main process starts as it
// starts Claude: "node" is this test binary, and the adapter's entry file is fakeAdapter.

const (
	asProgramEnv = "CLAUDESAURUS_TEST_AS_PROGRAM"
	fakeAdapter  = "fake-adapter.js"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && filepath.Base(os.Args[1]) == fakeAdapter {
		agenttest.Run(os.Getenv(agenttest.Env))
		return
	}
	if os.Getenv(asProgramEnv) == "1" {
		main()
		return
	}
	os.Exit(m.Run())
}

// program is a run of the main process, and the other end of its page.
type program struct {
	t       *testing.T
	command *exec.Cmd
	exited  chan error
	in      io.Writer
	lines   chan string
	seen    []string
	// mu guards connectors, the lines that tell the page of its connectors.
	mu         sync.Mutex
	connectors []string
	home       string
	log        string
}

// environment is a home of its own for the program: nothing of the user's is read or written,
// and there is no Rex to reach.
func environment(t *testing.T) (env []string, home, log string) {
	t.Helper()
	// The folder as the program will see it: on macOS the temporary folder is behind a link
	// (/var to /private/var), and a process asked where it is gets the real path.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	// A rex that is not there, whatever the computer has installed.
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	adapter := filepath.Join(home, fakeAdapter)
	if err := os.WriteFile(adapter, []byte("// stands in for Claude's adapter\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(home, "agent-requests.jsonl")
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "CLAUDESAURUS_") || strings.HasPrefix(name, "REX_") || strings.HasPrefix(name, "XDG_") ||
			name == "HOME" || name == "PATH" || name == "TMPDIR" || name == "OSC7577_TOKEN" || name == "CLAUDE_CONFIG_DIR" {
			continue
		}
		env = append(env, entry)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return append(env,
		asProgramEnv+"=1",
		"HOME="+home,
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"XDG_STATE_HOME="+filepath.Join(home, "state"),
		"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(home, "cache"),
		"XDG_DATA_HOME="+filepath.Join(home, "data"),
		// The chat's socket goes here, and must fit in a socket's path.
		"TMPDIR="+sockettest.ShortTempDir(t),
		// Claude Code's sign-in is looked for here, where there is none.
		"CLAUDE_CONFIG_DIR="+filepath.Join(home, "claude"),
		"CLAUDESAURUS_PAGE=jsonl",
		"CLAUDESAURUS_NODE="+self,
		app.AdapterEnv+"="+adapter,
		agenttest.Env+"=",
		agenttest.LogEnv+"="+log,
	), home, log
}

func (p *program) follow(stream io.Reader) {
	p.lines = make(chan string, 1024)
	go func() {
		defer close(p.lines)
		reader := bufio.NewReaderSize(stream, 1<<20)
		for {
			line, err := reader.ReadString('\n')
			if line = strings.TrimRight(line, "\n"); strings.HasPrefix(line, `{"type":"connectors",`) {
				// What the chat knows of its connectors comes whenever it has looked, between
				// any two other lines: it is kept apart.
				p.mu.Lock()
				p.connectors = append(p.connectors, line)
				p.mu.Unlock()
			} else if line != "" {
				p.lines <- line
			}
			if err != nil {
				return
			}
		}
	}()
}

func (p *program) start() {
	p.t.Helper()
	p.command.Stderr = os.Stderr
	if err := p.command.Start(); err != nil {
		p.t.Fatal(err)
	}
	p.exited = make(chan error, 1)
	go func() { p.exited <- p.command.Wait() }()
	p.t.Cleanup(func() {
		p.command.Process.Kill()
	})
}

// send writes one line to the main process, as the page would.
func (p *program) send(line string) {
	p.t.Helper()
	if _, err := io.WriteString(p.in, line+"\n"); err != nil {
		p.t.Fatalf("sending %s: %v", line, err)
	}
}

// next is the next line from the main process.
func (p *program) next() string {
	p.t.Helper()
	select {
	case line, ok := <-p.lines:
		if !ok {
			p.t.Fatalf("the main process closed the page. It had sent:\n%s", strings.Join(p.seen, "\n"))
		}
		p.seen = append(p.seen, line)
		return line
	case <-time.After(20 * time.Second):
		p.t.Fatalf("nothing came from the main process. It had sent:\n%s", strings.Join(p.seen, "\n"))
	}
	return ""
}

// connectorState waits for the page to be told of its connectors with part in the line.
func (p *program) connectorState(part string) string {
	p.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		p.mu.Lock()
		told := append([]string(nil), p.connectors...)
		p.mu.Unlock()
		for _, line := range told {
			if strings.Contains(line, part) {
				return line
			}
		}
	}
	p.t.Fatalf("the page was never told of connectors with %s", part)
	return ""
}

// until reads on to the first line that has part in it, and returns it.
func (p *program) until(part string) string {
	p.t.Helper()
	for {
		if line := p.next(); strings.Contains(line, part) {
			return line
		}
	}
}

// expect reads the next lines and checks that they are exactly these.
func (p *program) expect(lines ...string) {
	p.t.Helper()
	for _, want := range lines {
		if got := p.next(); got != want {
			p.t.Fatalf("got  %s\nwant %s", got, want)
		}
	}
}

// exit waits for the main process to end and returns its exit status.
func (p *program) exit() int {
	p.t.Helper()
	select {
	case <-p.exited:
		return p.command.ProcessState.ExitCode()
	case <-time.After(20 * time.Second):
		p.t.Fatal("the main process did not exit")
	}
	return -1
}

func field(t *testing.T, line string, path ...string) json.RawMessage {
	t.Helper()
	value := json.RawMessage(line)
	for _, key := range path {
		value = protocol.Field(value, key)
	}
	return value
}

func str(t *testing.T, line string, path ...string) string {
	t.Helper()
	text, ok := protocol.AsString(field(t, line, path...))
	if !ok {
		t.Fatalf("no %s in %s", strings.Join(path, "."), line)
	}
	return text
}

// open starts the program through its launcher with the page on a socket, and takes the
// page's end.
func open(t *testing.T, env []string, home string, args ...string) *program {
	t.Helper()
	listener, err := net.Listen("unix", filepath.Join(sockettest.ShortTempDir(t), "page.sock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	self, _ := os.Executable()
	p := &program{t: t, home: home, command: exec.Command(self, args...)}
	p.command.Dir = home
	p.command.Env = append(env[:len(env):len(env)], "CLAUDESAURUS_PAGE_SOCKET="+listener.Addr().String())
	p.start()

	accepted := make(chan net.Conn, 1)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			accepted <- conn
		}
	}()
	select {
	case conn := <-accepted:
		t.Cleanup(func() { conn.Close() })
		p.in = conn
		p.follow(conn)
	case err := <-p.exited:
		t.Fatalf("the program exited before it opened its page: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("the program never opened its page")
	}
	return p
}

// chatSocket is the socket of the chat an agent was started by, from what the agent was told.
func chatSocket(t *testing.T, log string) (server json.RawMessage, socket string) {
	t.Helper()
	requests, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(requests), "\n") {
		if method, _ := protocol.AsString(protocol.Field([]byte(line), "method")); method == "session/new" {
			servers, _ := protocol.AsArray(field(t, line, "params", "mcpServers"))
			if len(servers) != 1 {
				t.Fatalf("mcpServers: %s", line)
			}
			server = servers[0]
		}
	}
	if server == nil {
		t.Fatalf("the agent got no session/new:\n%s", requests)
	}
	variables, _ := protocol.AsArray(protocol.Field(server, "env"))
	for _, variable := range variables {
		if name, _ := protocol.AsString(protocol.Field(variable, "name")); name == "CLAUDESAURUS_CHAT_SOCKET" {
			socket, _ = protocol.AsString(protocol.Field(variable, "value"))
		}
	}
	if socket == "" {
		t.Fatalf("the MCP server has no chat socket: %s", server)
	}
	return server, socket
}

// The whole way round: the launcher starts the main process, which starts the agent; the page
// says it is ready, sends a prompt, answers a permission request and copies text; the agent's
// own MCP server reaches the chat through its socket; and the page quits.
func TestAPromptGoesThroughTheWholeMainProcess(t *testing.T) {
	env, home, log := environment(t)
	debug := filepath.Join(home, "debug")
	p := open(t, append(env, "CLAUDESAURUS_DEBUG_DIR="+debug), home, "--model", "haiku")

	// The page it wants shown, then how to draw it.
	p.expect(
		`{"type":"page:open","name":"Claudesaurus","html":"ui/index.html","cells":false,"theme":null}`,
		`{"type":"page:drawing","drawing":"tiles","render":null}`,
	)

	// Nothing is sent before the page is ready; then it gets the conversation so far.
	p.send(`{"type":"ready"}`)
	session := p.until(`"type":"session"`)
	if got := str(t, session, "session", "agent", "id"); got != "claude-acp" {
		t.Errorf("the agent is %s", got)
	}
	// The agent answered, so the release it was started from is kept as the installed one,
	// and the page is told of it.
	p.connectorState(`"connectors":[{"id":"claude-acp","name":"Claude","version":"` + app.ClaudeAdapterVersion + `","cli":null,`)
	kept, _ := filepath.Glob(filepath.Join(home, "cache", "claudesaurus", "connectors", "*", "claude-acp.json"))
	if len(kept) != 1 {
		t.Errorf("the release is kept in %v", kept)
	}
	if got := str(t, session, "session", "agentVersion"); got != "9.9.9" {
		t.Errorf("the agent's version is %s", got)
	}
	// --model haiku was applied before the session was announced.
	p.until(`"type":"configOptions"`)
	options := p.seen[len(p.seen)-1]
	if !strings.Contains(options, `"id":"model","name":"Model","category":"model","type":"select","currentValue":"haiku"`) {
		t.Errorf("the model was not set: %s", options)
	}

	p.send(`{"type":"prompt","text":"hello","images":[]}`)
	p.until(`"type":"userMessage"`)
	if got := p.seen[len(p.seen)-1]; got != `{"type":"userMessage","text":"hello","images":[]}` {
		t.Errorf("got %s", got)
	}
	p.expect(
		`{"type":"turnStarted","sessionId":"s1"}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done: hello"}}}`,
		`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`,
	)

	// A permission request for the chat's own tool is allowed without asking; one for anything
	// else comes to the page, and its answer goes back to the agent.
	p.send(`{"type":"prompt","text":"permissions","images":[]}`)
	request := p.until(`"type":"permissionRequest"`)
	if got := str(t, request, "toolCall", "title"); got != "rm -rf build" {
		t.Errorf("asked about %s", got)
	}
	requestID := str(t, request, "requestId")
	p.send(`{"type":"permission","requestId":"` + requestID + `","optionId":"yes"}`)
	p.expect(
		`{"type":"permissionClosed","requestId":"`+requestID+`"}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"{\"outcome\":{\"outcome\":\"selected\",\"optionId\":\"yes\"}}{\"outcome\":{\"outcome\":\"selected\",\"optionId\":\"yes\"}}"}}}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done: permissions"}}}`,
		`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`,
	)

	// What is not a message of the protocol: the clipboard, and a line that cannot be read.
	p.send(`{"type":"copy","text":"a <b> \"c\""}`)
	p.expect(`{"type":"page:clipboard","text":"a <b> \"c\""}`)
	p.send(`{"type":"prompt"`)
	if got := p.next(); !strings.HasPrefix(got, `{"type":"page:error","message":"not a message of the page: `) {
		t.Errorf("got %s", got)
	}

	// The agent was told of the chat's MCP server: this program, as the server.
	server, _ := chatSocket(t, log)
	var config struct {
		Name    string
		Command string
		Args    []string
		Env     []struct{ Name, Value string }
	}
	if err := json.Unmarshal(server, &config); err != nil {
		t.Fatal(err)
	}
	if config.Name != "claudesaurus" || len(config.Args) != 0 || len(config.Env) != 3 ||
		config.Env[0].Name != "CLAUDESAURUS_ENTRY" || config.Env[0].Value != "mcp" ||
		config.Env[1].Name != "CLAUDESAURUS_CHAT_SOCKET" || config.Env[2].Name != "CLAUDESAURUS_SUBAGENT" || config.Env[2].Value != "0" {
		t.Fatalf("the MCP server is %s", server)
	}

	// Start it as an agent does, and call its tools: each call reaches the chat on its socket.
	mcp := exec.Command(config.Command, config.Args...)
	mcp.Env = env
	for _, variable := range config.Env {
		mcp.Env = append(mcp.Env, variable.Name+"="+variable.Value)
	}
	mcpIn, _ := mcp.StdinPipe()
	mcpOut, _ := mcp.StdoutPipe()
	mcp.Stderr = os.Stderr
	if err := mcp.Start(); err != nil {
		t.Fatal(err)
	}
	defer mcp.Process.Kill()
	answers := bufio.NewReader(mcpOut)
	call := func(request string) string {
		t.Helper()
		io.WriteString(mcpIn, request+"\n")
		answer, err := answers.ReadString('\n')
		if err != nil {
			t.Fatalf("the MCP server did not answer %s: %v", request, err)
		}
		return strings.TrimRight(answer, "\n")
	}
	if got := call(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"celebrate","arguments":{"pr":7}}}`); !strings.Contains(got, `"id":1,"result"`) {
		t.Errorf("celebrate: %s", got)
	}
	p.expect(`{"type":"celebrate","pr":7}`)
	if got := call(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_subagents","arguments":{}}}`); !strings.Contains(got, "This chat has started no subagents.") {
		t.Errorf("list_subagents: %s", got)
	}
	if got := call(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"wait_for_background","arguments":{"ids":["nothing"]}}}`); !strings.Contains(got, "nothing") {
		t.Errorf("wait_for_background: %s", got)
	}
	mcpIn.Close()
	mcp.Wait()

	// A reloaded page is shown the conversation again, but not what was only for the moment.
	p.send(`{"type":"page:reload"}`)
	p.send(`{"type":"ready"}`)
	replayed := []string{}
	for {
		line := p.next()
		replayed = append(replayed, line)
		if strings.HasPrefix(line, `{"type":"background"`) {
			break
		}
	}
	again := strings.Join(replayed, "\n")
	for _, want := range []string{
		`{"type":"userMessage","text":"hello","images":[]}`,
		`"text":"Done: permissions"`,
		`{"type":"subagents","subagents":[]}`,
		`{"type":"background","commands":[]}`,
	} {
		if !strings.Contains(again, want) {
			t.Errorf("the reloaded page was not sent %s", want)
		}
	}
	for _, unwanted := range []string{`"type":"celebrate"`, `"type":"page:clipboard"`} {
		if strings.Contains(again, unwanted) {
			t.Errorf("the reloaded page was sent %s again", unwanted)
		}
	}

	p.send(`{"type":"quit"}`)
	if status := p.exit(); status != 0 {
		t.Errorf("exit status %d", status)
	}

	// What it left behind: the session, with the agent and a title from the first prompt, and
	// the debug capture of every message.
	sessions, err := os.ReadFile(filepath.Join(home, "state", "claudesaurus", "sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	if title := str(t, string(sessions), "s1", "title"); title != "hello" {
		t.Errorf("the session's title is %q", title)
	}
	if id := str(t, string(sessions), "s1", "agent"); id != "claude-acp" {
		t.Errorf("the session's agent is %q", id)
	}
	recorded, err := os.ReadFile(filepath.Join(debug, "messages.jsonl"))
	if err != nil || !strings.Contains(string(recorded), `{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`) {
		t.Errorf("the debug capture: %v\n%s", err, recorded)
	}
	if entries, _ := os.ReadDir(filepath.Join(home, "state", "claudesaurus", "chat-sockets")); len(entries) != 0 {
		t.Errorf("a chat socket is still published: %v", entries)
	}
}

// Another pane installs a later version of the connector this chat runs. The chat's next new
// session is started from it: the agent is started again, as the registry publishes that
// version, with the model the chat had.
func TestAChatMovesToTheConnectorAnotherPaneInstalledWhenItStartsANewSession(t *testing.T) {
	env, home, log := environment(t)
	// The npx the main process finds on the PATH: it notes what it was asked for and is the
	// stand-in for the agent again.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	asked := filepath.Join(home, "npx.log")
	npx := "#!/bin/sh\necho \"$@\" >> '" + asked + "'\nexec '" + self + "' '" + filepath.Join(home, fakeAdapter) + "'\n"
	if err := os.WriteFile(filepath.Join(home, "bin", "npx"), []byte(npx), 0o755); err != nil {
		t.Fatal(err)
	}
	p := open(t, env, home, "--model", "haiku")
	p.send(`{"type":"ready"}`)
	p.until(`"type":"session"`)
	p.connectorState(`"connectors":[{"id":"claude-acp","name":"Claude","version":"` + app.ClaudeAdapterVersion + `"`)
	kept, _ := filepath.Glob(filepath.Join(home, "cache", "claudesaurus", "connectors", "*", "claude-acp.json"))
	if len(kept) != 1 {
		t.Fatalf("the release is kept in %v", kept)
	}
	p.until(`"type":"configOptions"`)

	later := `{"entry":{"id":"claude-acp","name":"Claude","version":"9.0.0","distribution":{"npx":{"package":"@agentclientprotocol/claude-agent-acp@9.0.0"}}},"cli":null}`
	if err := os.WriteFile(kept[0], []byte(later), 0o644); err != nil {
		t.Fatal(err)
	}
	p.send(`{"type":"newSession"}`)
	p.until(`{"type":"connecting","agent":{"id":"claude-acp","name":"Claude"},"detail":"Starting Claude, which npx may first download…"}`)
	p.until(`"type":"session"`)
	p.connectorState(`"connectors":[{"id":"claude-acp","name":"Claude","version":"9.0.0"`)
	if fetched, _ := os.ReadFile(asked); string(fetched) != "--yes @agentclientprotocol/claude-agent-acp@9.0.0\n" {
		t.Errorf("npx was asked for %q", fetched)
	}
	p.until(`"type":"configOptions"`)
	p.send(`{"type":"quit"}`)
	if status := p.exit(); status != 0 {
		t.Errorf("exit status %d", status)
	}
	// Both agents were asked for a session, then for the model, then for auto mode.
	requests, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	methods := []string{}
	for _, line := range strings.Split(string(requests), "\n") {
		method, _ := protocol.AsString(protocol.Field([]byte(line), "method"))
		if method == "session/new" {
			methods = append(methods, method)
		}
		if method == "session/set_config_option" {
			value, _ := protocol.AsString(field(t, line, "params", "value"))
			methods = append(methods, "model "+value)
		}
	}
	if got := strings.Join(methods, ", "); !strings.HasPrefix(got, "session/new, model haiku, model auto, session/new, model haiku, model auto") {
		t.Errorf("the agents were asked for %s", got)
	}
}

// The app's side alone, started as the launcher starts it, with the page on two descriptors and
// a recorded conversation in place of an agent.
func TestARecordedConversationIsPlayedToAPageOnDescriptors(t *testing.T) {
	env, home, _ := environment(t)
	fixture, err := filepath.Abs(filepath.Join("..", "..", "..", "test", "fixtures", "hello.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	toProgram, fromTest, _ := os.Pipe()
	toTest, fromProgram, _ := os.Pipe()

	self, _ := os.Executable()
	p := &program{t: t, home: home, command: exec.Command(self)}
	p.command.Dir = home
	// Descriptors 3 and 4 in the child.
	p.command.ExtraFiles = []*os.File{toProgram, fromProgram}
	p.command.Env = append(env, "CLAUDESAURUS_ENTRY=main", "CLAUDESAURUS_PAGE_FD=3,4", "CLAUDESAURUS_REPLAY="+fixture)
	p.start()
	toProgram.Close()
	fromProgram.Close()
	p.in = fromTest
	p.follow(toTest)

	p.until(`"type":"page:drawing"`)
	p.send(`{"type":"ready"}`)
	// The recording comes in its order, as the bytes the TypeScript app would send, whether
	// it was played before the page was ready or after. The two lists a ready page is always
	// sent come among it, and so does the pane's title.
	lists := map[string]bool{`{"type":"subagents","subagents":[]}`: false, `{"type":"background","commands":[]}`: false}
	next := func() string {
		for {
			line := p.next()
			if strings.HasPrefix(line, `{"type":"page:`) {
				continue
			}
			if _, isList := lists[line]; !isList {
				return line
			}
			lists[line] = true
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(string(recorded)), "\n") {
		want, err := protocol.DecodeMainMessage([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		encoded, _ := protocol.EncodeMainMessage(want)
		if got := next(); got != string(encoded) {
			t.Fatalf("got  %s\nwant %s", got, encoded)
		}
	}
	// A chat that started no agent has no connectors to tell the page of.
	p.connectorState(`{"type":"connectors","state":{"connectors":[],"checking":false,"problem":null}}`)
	// When the recording was played before the page was ready, the lists come after it.
	for !lists[`{"type":"subagents","subagents":[]}`] || !lists[`{"type":"background","commands":[]}`] {
		if line := p.next(); !strings.HasPrefix(line, `{"type":"page:`) {
			if _, isList := lists[line]; !isList {
				t.Fatalf("after the recording the page was sent %s", line)
			}
			lists[line] = true
		}
	}

	// The page going away closes the chat, as Ctrl+Q does.
	fromTest.Close()
	if status := p.exit(); status != 0 {
		t.Errorf("exit status %d", status)
	}
}

// Without a renderer and without the debug page there is nothing to show, and the program says
// so instead of starting an agent.
func TestTheProgramSaysWhenItHasNoPageToShow(t *testing.T) {
	env, home, _ := environment(t)
	self, _ := os.Executable()
	command := exec.Command(self)
	command.Dir = home
	for _, entry := range env {
		if entry != "CLAUDESAURUS_PAGE=jsonl" {
			command.Env = append(command.Env, entry)
		}
	}
	command.Env = append(command.Env, "CLAUDESAURUS_ENTRY=main")
	output, err := command.CombinedOutput()
	if err == nil || command.ProcessState.ExitCode() != 1 || string(output) != "claudesaurus: tty required\n" {
		t.Errorf("without a terminal: %v, %q", err, output)
	}
}

// `claudesaurus pr` over the same seam: the viewer shows the pull request it was asked for,
// answers the page's requests, and hands a task to the chat that opened it through that chat's
// socket, where it lands in the composer.
func TestThePullRequestViewerHandsATaskToTheChatThatOpenedIt(t *testing.T) {
	env, home, log := environment(t)
	chat := open(t, env, home)
	chat.send(`{"type":"ready"}`)
	chat.until(`"type":"account"`)
	_, socket := chatSocket(t, log)

	viewer := open(t, env, home, "pr", "backyardbit/claudesaurus#67", "--chat-socket", socket)
	viewer.expect(`{"type":"page:open","name":"backyardbit/claudesaurus#67","html":"pr/index.html","cells":false,"theme":null}`)
	viewer.expect(`{"type":"page:title","title":"backyardbit/claudesaurus#67"}`)

	viewer.send(`{"type":"pr:invoke","id":1,"operation":"target","args":[]}`)
	viewer.expect(`{"type":"pr:result","id":1,"result":{"reference":{"repository":"backyardbit/claudesaurus","number":67},"openedFromChat":true}}`)

	viewer.send(`{"type":"pr:invoke","id":"task","operation":"handoff","args":[{"reference":{"repository":"backyardbit/claudesaurus","number":67},"prompt":"Fix the <title>","checkout":null}]}`)
	viewer.expect(`{"type":"pr:result","id":"task","result":{"chat":"opened-from","cwd":` + string(mustJSON(t, home)) + `,"branch":null,"isOnPullRequestHead":true}}`)
	chat.until(`{"type":"draft","text":"Fix the <title>"}`)

	viewer.send(`{"type":"pr:invoke","id":2,"operation":"nonsense","args":[]}`)
	viewer.expect(`{"type":"pr:result","id":2,"error":"No such request: nonsense"}`)
	viewer.send(`{"type":"pr:send","operation":"copy","args":["https://github.com/backyardbit/claudesaurus/pull/67"]}`)
	viewer.expect(`{"type":"page:clipboard","text":"https://github.com/backyardbit/claudesaurus/pull/67"}`)

	viewer.send(`{"type":"pr:send","operation":"quit","args":[]}`)
	if status := viewer.exit(); status != 0 {
		t.Errorf("the viewer's exit status is %d", status)
	}
	chat.send(`{"type":"page:quit"}`)
	if status := chat.exit(); status != 0 {
		t.Errorf("the chat's exit status is %d", status)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	text, err := protocol.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// A subagent's pane: started with its task in a file, it works on it at once, leaves its reply
// and its session where the chat that started it looks for them, offers its agent the tool to
// ask that chat, and closes by itself once its work is over.
func TestASubagentsPaneDoesItsTaskLeavesItsReplyAndCloses(t *testing.T) {
	env, home, log := environment(t)
	task := filepath.Join(home, "task", "prompt.txt")
	if err := os.Mkdir(filepath.Dir(task), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(task, []byte("count the files"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := filepath.Join(home, "result.txt")
	p := open(t, env, home, "--prompt-file", task, "--result-file", result, "--parent-block", "block:1", "--mode-ceiling", "1")
	p.send(`{"type":"ready"}`)
	p.until(`{"type":"userMessage","text":"count the files","images":[]}`)
	p.until(`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`)

	if reply, err := os.ReadFile(result); err != nil || string(reply) != "Done: count the files" {
		t.Errorf("the reply: %q, %v", reply, err)
	}
	if session, err := os.ReadFile(result + ".session"); err != nil || string(session) != "s1" {
		t.Errorf("the session: %q, %v", session, err)
	}
	if _, err := os.Stat(filepath.Dir(task)); !os.IsNotExist(err) {
		t.Errorf("the task's folder is still there: %v", err)
	}
	server, _ := chatSocket(t, log)
	if !strings.Contains(string(server), `{"name":"CLAUDESAURUS_SUBAGENT","value":"1"}`) {
		t.Errorf("the MCP server does not know it serves a subagent: %s", server)
	}
	// Four seconds after its turn ended, with nobody using it, the pane closes.
	started := time.Now()
	if status := p.exit(); status != 0 {
		t.Errorf("exit status %d", status)
	}
	if waited := time.Since(started); waited < 2*time.Second || waited > 10*time.Second {
		t.Errorf("the pane closed after %s", waited)
	}
}

// A subagent on another machine than the chat that started it: it works in the folder it is
// told, by its path under the home folder, listens where it is told, and sends its reply to
// its parent's socket instead of leaving it in a file. With no such folder it says so and stops.
func TestASubagentOnAnotherMachineWorksInItsFolderAndTellsItsParent(t *testing.T) {
	env, home, _ := environment(t)
	if err := os.Mkdir(filepath.Join(home, "work"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The parent's socket, as Rex would forward it.
	received := make(chan chatsocket.Message, 8)
	parent := chatsocket.NewAt(func(message chatsocket.Message) (*string, error) {
		received <- message
		return nil, nil
	}, filepath.Join(sockettest.ShortTempDir(t), "parent.sock"))
	parentSocket, err := parent.Path()
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	told := func() chatsocket.Message {
		t.Helper()
		select {
		case message := <-received:
			return message
		case <-time.After(20 * time.Second):
			t.Fatal("the parent was told nothing")
		}
		return chatsocket.Message{}
	}
	task := filepath.Join(home, "task", "prompt.md")
	os.Mkdir(filepath.Dir(task), 0o755)
	os.WriteFile(task, []byte("count"), 0o644)
	own := filepath.Join(sockettest.ShortTempDir(t), "links", "ab12", "chat.sock")
	env = append(env, "REX_BLOCK=block:7")

	p := open(t, env, home, "--parent-socket", parentSocket, "--chat-socket", own, "--folder", "work",
		"--parent-block", "block:1", "--prompt-file", task)
	p.send(`{"type":"ready"}`)
	session := p.until(`"type":"session"`)
	if got := str(t, session, "session", "cwd"); got != filepath.Join(home, "work") {
		t.Errorf("it works in %s", got)
	}
	p.until(`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`)
	reply := told()
	if reply.Type != chatsocket.SubagentReply || reply.From != "block:7" || reply.Reply != "Done: count" ||
		reply.SessionID == nil || *reply.SessionID != "s1" {
		t.Errorf("the parent was told %+v", reply)
	}

	// Its parent reaches it where it was told to listen.
	if answer, err := chatsocket.Send(own, chatsocket.Message{Type: chatsocket.ParentMessage, Text: "Now the folders."}); err != nil || answer == nil || *answer != "Delivered." {
		t.Errorf("the parent's message: %v, %v", answer, err)
	}
	p.until(`{"type":"userMessage","text":"<parent-message>\nNow the folders.\n</parent-message>","images":[]}`)
	p.until(`"stopReason":"end_turn"`)
	if again := told(); again.Type != chatsocket.SubagentReply || !strings.HasPrefix(again.Reply, "Done: ") {
		t.Errorf("the parent was told %+v", again)
	}
	p.send(`{"type":"quit"}`)
	if status := p.exit(); status != 0 {
		t.Errorf("exit status %d", status)
	}
	if _, err := os.Stat(own); !os.IsNotExist(err) {
		t.Errorf("its socket is still there: %v", err)
	}

	// A folder that is not there.
	self, _ := os.Executable()
	missing := exec.Command(self, "--parent-socket", parentSocket, "--folder", "nowhere", "--parent-block", "block:1")
	missing.Dir = home
	missing.Env = append(env, "CLAUDESAURUS_ENTRY=main")
	if err := missing.Run(); missing.ProcessState == nil || missing.ProcessState.ExitCode() != 1 {
		t.Errorf("with no folder: %v", err)
	}
	failed := told()
	name, _ := os.Hostname()
	if failed.Type != chatsocket.SubagentFailed || failed.From != "block:7" || failed.Reason != filepath.Join(home, "nowhere")+" does not exist on "+name {
		t.Errorf("the parent was told %+v", failed)
	}
}

// `claudesaurus projects` over the same seam: the viewer names the project it was opened on,
// refuses to change anything in a pane opened read-only, refuses a request that is not in a
// method's form before it asks anyone, and tells its page of the pane's focus.
func TestTheProjectsViewerAnswersItsPage(t *testing.T) {
	env, home, _ := environment(t)
	viewer := open(t, append(env, "CLAUDESAURUS_PROJECTS_READ_ONLY=1"), home, "projects", "chan_01abc")
	viewer.expect(
		`{"type":"page:open","name":"Claude Projects","html":"projects/index.html","cells":false,"theme":null}`,
		`{"type":"page:title","title":"Claude Projects"}`,
	)
	viewer.send(`{"type":"projects:invoke","id":1,"operation":"start"}`)
	if started := viewer.next(); !strings.HasPrefix(started, `{"type":"projects:result","id":1,"result":{"projectId":"chan_01abc","iconFont":`) {
		t.Errorf("start: %s", started)
	}
	viewer.send(`{"type":"projects:invoke","id":2,"operation":"call","args":["send",{"projectId":"chan_01abc","threadId":null,"body":"Hi","clientMessageId":"c-1"}]}`)
	viewer.expect(`{"type":"projects:result","id":2,"error":"This pane was opened read-only, so nothing was sent."}`)
	viewer.send(`{"type":"projects:invoke","id":3,"operation":"call","args":["timeline",{"projectId":"chan_01abc"}]}`)
	viewer.expect(`{"type":"projects:result","id":3,"error":"That is not a request timeline takes."}`)
	viewer.send(`{"type":"projects:invoke","id":4,"operation":"call","args":["thread",{"projectId":"chan_01abc","threadId":"../x"}]}`)
	viewer.expect(`{"type":"projects:result","id":4,"error":"That is not a thread id."}`)
	viewer.send(`{"type":"projects:invoke","id":5,"operation":"erase"}`)
	viewer.expect(`{"type":"projects:result","id":5,"error":"No such request: erase"}`)
	viewer.send(`{"type":"projects:send","operation":"copy","args":["chan_01abc"]}`)
	viewer.expect(`{"type":"page:clipboard","text":"chan_01abc"}`)
	viewer.send(`{"type":"page:focus","focused":false}`)
	viewer.expect(`{"type":"projects:focus","focused":false}`)
	viewer.send(`{"type":"projects:send","operation":"quit"}`)
	if status := viewer.exit(); status != 0 {
		t.Errorf("exit status %d", status)
	}
}

// The chat's /project menu asks for the user's projects. Without a sign-in of Claude Code's to
// borrow, it is told why there are none; and only a chat with Claude is told anything.
func TestTheChatSaysWhyItCannotListProjects(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("on macOS Claude Code's sign-in is in the keychain, which a test cannot empty")
	}
	env, home, _ := environment(t)
	p := open(t, env, home)
	p.send(`{"type":"ready"}`)
	p.until(`"type":"account"`)
	p.send(`{"type":"listProjects"}`)
	p.until("{\"type\":\"projects\",\"projects\":null,\"problem\":\"Claude Code is not signed in to claude.ai. Run `claude` and /login, then reopen this.\",\"iconFont\":null}")
	// It is not kept for a page that starts over.
	p.send(`{"type":"page:reload"}`)
	p.send(`{"type":"ready"}`)
	for {
		line := p.next()
		if strings.Contains(line, `"type":"projects"`) {
			t.Errorf("a reloaded page was sent %s", line)
		}
		if strings.HasPrefix(line, `{"type":"background"`) {
			break
		}
	}
	p.send(`{"type":"quit"}`)
	if status := p.exit(); status != 0 {
		t.Errorf("exit status %d", status)
	}
}
