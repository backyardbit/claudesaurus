package agent

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/acp"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The TypeScript has one test of the session itself (in agentQuestions.test.ts). These add the
// rest of what agent.ts does, against a stand-in for an agent: this test binary, run again with
// fakeAgentEnv set, speaks ACP on its standard streams as the behaviours named there tell it.

const (
	fakeAgentEnv = "CLAUDESAURUS_FAKE_AGENT"
	fakeLogEnv   = "CLAUDESAURUS_FAKE_AGENT_LOG"
)

func TestMain(m *testing.M) {
	if behaviours, ok := os.LookupEnv(fakeAgentEnv); ok {
		runFakeAgent(behaviours)
		return
	}
	os.Exit(m.Run())
}

type fakeAgent struct {
	is      map[string]bool
	mu      sync.Mutex
	out     *bufio.Writer
	log     *os.File
	next    int
	waiting map[string]chan json.RawMessage
	options string
	news    int
}

func (f *fakeAgent) send(message protocol.Object) {
	f.mu.Lock()
	defer f.mu.Unlock()
	line, _ := protocol.Marshal(append(protocol.Object{{Key: "jsonrpc", Value: "2.0"}}, message...))
	f.out.Write(append(line, '\n'))
	f.out.Flush()
}

func (f *fakeAgent) respond(id json.RawMessage, result string) {
	f.send(protocol.Object{{Key: "id", Value: id}, {Key: "result", Value: json.RawMessage(result)}})
}

func (f *fakeAgent) fail(id json.RawMessage, code int, message string) {
	f.send(protocol.Object{{Key: "id", Value: id}, {Key: "error", Value: protocol.Object{{Key: "code", Value: code}, {Key: "message", Value: message}}}})
}

func (f *fakeAgent) notify(method, params string) {
	f.send(protocol.Object{{Key: "method", Value: method}, {Key: "params", Value: json.RawMessage(params)}})
}

func (f *fakeAgent) update(sessionID, update string) {
	f.notify("session/update", `{"sessionId":"`+sessionID+`","update":`+update+`}`)
}

// request asks the client something and waits for its answer.
func (f *fakeAgent) request(method, params string) json.RawMessage {
	f.mu.Lock()
	f.next++
	id := fmt.Sprintf("agent-%d", f.next)
	answer := make(chan json.RawMessage, 1)
	f.waiting[id] = answer
	f.mu.Unlock()
	f.send(protocol.Object{{Key: "id", Value: id}, {Key: "method", Value: method}, {Key: "params", Value: json.RawMessage(params)}})
	return <-answer
}

const fakeModes = `{"id":"mode","name":"Mode","category":"mode","type":"select","currentValue":"%s","options":[{"value":"default","name":"Manual"},{"value":"auto","name":"Auto"},{"value":"bypassPermissions","name":"Bypass"}]}`
const fakeModels = `{"id":"model","name":"Model","category":"model","type":"select","currentValue":"%s","options":[{"value":"opus","name":"Opus"},{"value":"haiku","name":"Haiku"}]}`

func runFakeAgent(behaviours string) {
	f := &fakeAgent{is: map[string]bool{}, out: bufio.NewWriter(os.Stdout), waiting: map[string]chan json.RawMessage{}}
	for _, behaviour := range strings.Split(behaviours, ",") {
		f.is[behaviour] = true
	}
	if file := os.Getenv(fakeLogEnv); file != "" {
		f.log, _ = os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	}
	mode, model := "default", "opus"
	configOptions := func() string {
		return "[" + fmt.Sprintf(fakeModes, mode) + "," + fmt.Sprintf(fakeModels, model) + "]"
	}
	signedIn := !f.is["auth"]
	reader := bufio.NewReaderSize(os.Stdin, 1<<20)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			return
		}
		id := protocol.Field(line, "id")
		method, isCall := protocol.AsString(protocol.Field(line, "method"))
		params := protocol.Field(line, "params")
		if !isCall {
			text, _ := protocol.AsString(id)
			f.mu.Lock()
			answer := f.waiting[text]
			delete(f.waiting, text)
			f.mu.Unlock()
			if answer != nil {
				if result := protocol.Field(line, "result"); result != nil {
					answer <- result
				} else {
					answer <- protocol.Field(line, "error")
				}
			}
			continue
		}
		if f.log != nil {
			entry, _ := protocol.Marshal(protocol.Object{{Key: "method", Value: method}, {Key: "params", Value: params}})
			f.log.Write(append(entry, '\n'))
		}
		sessionID, _ := protocol.AsString(protocol.Field(params, "sessionId"))
		switch method {
		case "initialize":
			sessions := `{"list":{}}`
			if f.is["systemPrompt"] {
				sessions = `{"list":{},"systemPrompt":{}}`
			}
			capabilities := `{"loadSession":true,"promptCapabilities":{"embeddedContext":` + fmt.Sprint(f.is["embedded"]) + `},"sessionCapabilities":` + sessions + `}`
			if f.is["bare"] {
				capabilities = `{}`
			}
			methods := `[]`
			if f.is["auth"] {
				methods = `[{"id":"login","name":"Log in","type":"terminal","args":["login"],"env":{"FAKE_MODE":"login","A":"1"}},{"id":"browser","name":"Browser","description":"Sign in on the web"}]`
			}
			f.respond(id, `{"protocolVersion":1,"agentInfo":{"name":"fake","version":"9.9.9"},"agentCapabilities":`+capabilities+`,"authMethods":`+methods+`,"_meta":{"steering":{"supported":`+fmt.Sprint(f.is["steer"])+`}}}`)
		case "authenticate":
			signedIn = true
			f.respond(id, `{}`)
		case "session/new":
			if !signedIn {
				if f.is["signInOnRetry"] {
					signedIn = true
				}
				f.fail(id, -32000, "Authentication required")
				continue
			}
			f.news++
			sessionID := fmt.Sprintf("s%d", f.news)
			f.respond(id, `{"sessionId":"`+sessionID+`","configOptions":`+configOptions()+`}`)
			// Sent on the heels of the response: it must find the session announced.
			f.update(sessionID, `{"sessionUpdate":"available_commands_update","availableCommands":[]}`)
			f.notify("auth/status_update", `{"accounts":[{"label":"Free"},{"email":"someone@example.com","active":true}]}`)
		case "session/list":
			if cursor := protocol.Field(params, "cursor"); protocol.IsNull(cursor) {
				f.respond(id, `{"sessions":[{"sessionId":"old","cwd":"/w","title":"Old","updatedAt":"2026-01-01T00:00:00Z"},{"sessionId":"untimed","cwd":"/w"}],"nextCursor":"page-2"}`)
			} else {
				f.respond(id, `{"sessions":[{"sessionId":"new","cwd":"/w","title":null,"updatedAt":"2026-06-01T00:00:00Z"}]}`)
			}
		case "session/load":
			if sessionID == "missing" {
				f.fail(id, -32002, "Resource not found")
				continue
			}
			f.update(sessionID, `{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"Earlier."}}`)
			f.update("another", `{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Not ours."}}`)
			f.respond(id, `{"configOptions":`+configOptions()+`}`)
		case "session/set_config_option":
			configID, _ := protocol.AsString(protocol.Field(params, "configId"))
			value, _ := protocol.AsString(protocol.Field(params, "value"))
			switch configID {
			case "mode":
				mode = value
			case "model":
				model = value
			default:
				f.fail(id, -32602, "no such option")
				continue
			}
			f.respond(id, `{"configOptions":`+configOptions()+`}`)
		case "_session/steering":
			f.respond(id, `{"outcome":"promptRequired"}`)
		case "session/cancel":
		case "session/prompt":
			go f.prompt(id, sessionID, params)
		default:
			if id != nil {
				f.fail(id, -32601, "Method not found")
			}
		}
	}
}

// prompt plays a turn: what it does is named by the prompt's last block of text.
func (f *fakeAgent) prompt(id json.RawMessage, sessionID string, params json.RawMessage) {
	blocks, _ := protocol.AsArray(protocol.Field(params, "prompt"))
	text := ""
	if len(blocks) > 0 {
		text, _ = protocol.AsString(protocol.Field(blocks[len(blocks)-1], "text"))
	}
	toolCall := func(meta, title string) string {
		return `{"sessionId":"` + sessionID + `","toolCall":{"toolCallId":"t","title":"` + title + `","_meta":` + meta + `},"options":[{"optionId":"no","name":"Reject","kind":"reject_once"},{"optionId":"yes","name":"Allow","kind":"allow_once"}]}`
	}
	say := func(text string) {
		chunk, _ := protocol.Marshal(protocol.Object{{Key: "sessionUpdate", Value: "agent_message_chunk"}, {Key: "content", Value: protocol.Object{{Key: "type", Value: "text"}, {Key: "text", Value: text}}}})
		f.update(sessionID, string(chunk))
	}
	switch text {
	case "permissions":
		own := f.request("session/request_permission", toolCall(`{"claudeCode":{"toolName":"mcp__claudesaurus__celebrate"}}`, "celebrate"))
		asked := f.request("session/request_permission", toolCall(`{"claudeCode":{"toolName":"Bash"}}`, "rm -rf build"))
		say(string(own) + string(asked))
	case "wait":
		answer := f.request("session/request_permission", toolCall(`{}`, "Wait"))
		question := f.request("elicitation/create", `{"sessionId":"`+sessionID+`","mode":"form","message":"Sure?","requestedSchema":{"type":"object","properties":{}}}`)
		say(string(answer) + string(question))
		f.respond(id, `{"stopReason":"cancelled"}`)
		return
	case "crash":
		fmt.Fprint(os.Stderr, "one\ntwo\nthree\nfour\nfive\nsix\nseven: it broke\n\n")
		os.Exit(3)
	case "fail":
		f.fail(id, -32603, "The model is overloaded")
		return
	case "slow":
		time.Sleep(150 * time.Millisecond)
	}
	say("Done: " + text)
	f.respond(id, `{"stopReason":"end_turn"}`)
}

// sessionHarness runs a Session against the fake agent and collects what it emits.
type sessionHarness struct {
	t       *testing.T
	session *Session
	log     string

	mu       sync.Mutex
	messages []protocol.MainMessage
	opened   []string
	onEmit   func(protocol.MainMessage)
}

func startFake(t *testing.T, behaviours string, configure func(*Options)) *sessionHarness {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	h := &sessionHarness{t: t, log: filepath.Join(t.TempDir(), "requests.jsonl")}
	options := Options{
		Cwd:   t.TempDir(),
		Env:   append(os.Environ(), fakeAgentEnv+"="+behaviours, fakeLogEnv+"="+h.log),
		Agent: protocol.AgentIdentity{ID: "fake", Name: "fake"},
		Prepare: func(report func(string)) (Prepared, error) {
			report("Getting ready…")
			return Prepared{Name: "Fake", Launch: LaunchCommand{Command: self, Env: []acp.EnvVariable{{Name: "FAKE_MODE", Value: "acp"}}}}, nil
		},
		DefaultMode:        ModeDefault,
		SystemPromptAppend: "GUIDE",
		OpenTerminal:       func(LaunchCommand, string) (<-chan bool, bool) { return nil, false },
		OpenInBrowser: func(url string) {
			h.opened = append(h.opened, url)
		},
		Emit: func(message protocol.MainMessage) {
			h.mu.Lock()
			h.messages = append(h.messages, message)
			onEmit := h.onEmit
			h.mu.Unlock()
			if onEmit != nil {
				onEmit(message)
			}
		},
	}
	if configure != nil {
		configure(&options)
	}
	h.session = NewSession(options)
	t.Cleanup(h.session.Dispose)
	h.session.Start()
	// A new session's two notifications follow the response to session/new, and so may arrive
	// after Start has returned.
	for _, line := range h.lines() {
		if strings.Contains(line, `"type":"session"`) && strings.Contains(line, `"loadingHistory":false`) {
			h.waitFor(`"type":"account"`)
		}
	}
	return h
}

// lines is every message emitted so far, each as its JSON.
func (h *sessionHarness) lines() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	lines := make([]string, len(h.messages))
	for i, message := range h.messages {
		line, err := protocol.EncodeMainMessage(message)
		if err != nil {
			h.t.Fatal(err)
		}
		lines[i] = string(line)
	}
	return lines
}

// take returns the messages emitted since the last take.
func (h *sessionHarness) take() []string {
	lines := h.lines()
	h.mu.Lock()
	h.messages = nil
	h.mu.Unlock()
	return lines
}

// waitFor waits until a message containing text has been emitted.
func (h *sessionHarness) waitFor(text string) {
	h.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, line := range h.lines() {
			if strings.Contains(line, text) {
				return
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.t.Fatalf("no message with %q among\n%s", text, strings.Join(h.lines(), "\n"))
}

// requests is what the agent was sent, each as {"method", "params"}.
func (h *sessionHarness) requests() []string {
	data, _ := os.ReadFile(h.log)
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func expectLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d messages, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("message %d:\n got %s\nwant %s", i, got[i], want[i])
		}
	}
}

const (
	fakeIdentity = `{"id":"fake","name":"Fake"}`
	allowedTools = `["mcp__claudesaurus__celebrate","mcp__claudesaurus__spawn_subagent","mcp__claudesaurus__list_subagents","mcp__claudesaurus__cancel_subagent","mcp__claudesaurus__message_subagent","mcp__claudesaurus__wait_for_background","mcp__claudesaurus__ask_parent"]`
)

func fakeOptions(mode, model string) string {
	return "[" + fmt.Sprintf(fakeModes, mode) + "," + fmt.Sprintf(fakeModels, model) + "]"
}

func fakeSession(sessionID, features, options string, loading bool) string {
	return `{"type":"session","session":{"sessionId":"` + sessionID + `","cwd":"CWD","agent":` + fakeIdentity + `,"agentVersion":"9.9.9","features":` + features + `,"configOptions":` + options + `,"loadingHistory":` + fmt.Sprint(loading) + `}}`
}

func (h *sessionHarness) cwd(text string) string {
	return strings.ReplaceAll(text, `"cwd":"CWD"`, `"cwd":"`+h.session.options.Cwd+`"`)
}

func TestStartsAnAgentOpensASessionAppliesTheSettingsAndSendsTheFirstPrompt(t *testing.T) {
	h := startFake(t, "embedded,steer", func(o *Options) {
		o.StartupConfig = []StartupSetting{{"model", "HAIKU"}, {"effort", "high"}}
		o.DefaultMode = ModeAuto
		o.FirstPrompt = ptr("hello")
		o.McpServers = []acp.McpServer{{Name: "claudesaurus", Command: "/usr/bin/node", Args: []string{"mcp.cjs"}, Env: []acp.EnvVariable{{Name: "CLAUDESAURUS_SUBAGENT", Value: "0"}}}}
	})
	h.waitFor(`"turnEnded"`)
	features := `{"resume":true,"steer":true,"systemPrompt":false,"embeddedContext":true}`
	expectLines(t, h.lines(),
		`{"type":"connecting","agent":{"id":"fake","name":"fake"},"detail":null}`,
		`{"type":"connecting","agent":{"id":"fake","name":"fake"},"detail":"Getting ready…"}`,
		`{"type":"connecting","agent":`+fakeIdentity+`,"detail":"Starting Fake…"}`,
		h.cwd(fakeSession("s1", features, fakeOptions("default", "opus"), false)),
		// These two followed the response to session/new at once, and still found the session.
		`{"type":"update","update":{"sessionUpdate":"available_commands_update","availableCommands":[]}}`,
		`{"type":"account","account":{"label":"Fake","email":"someone@example.com"}}`,
		`{"type":"configOptions","configOptions":`+fakeOptions("default", "haiku")+`}`,
		`{"type":"configOptions","configOptions":`+fakeOptions("auto", "haiku")+`}`,
		`{"type":"error","fatal":false,"message":"Fake has no setting for --effort."}`,
		`{"type":"userMessage","text":"hello","images":[]}`,
		`{"type":"turnStarted","sessionId":"s1"}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done: hello"}}}`,
		`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`,
	)
	session := `"cwd":"` + h.session.options.Cwd + `","mcpServers":[{"name":"claudesaurus","command":"/usr/bin/node","args":["mcp.cjs"],"env":[{"name":"CLAUDESAURUS_SUBAGENT","value":"0"}]}],"_meta":{"claudeCode":{"options":{"allowedTools":` + allowedTools + `}}}`
	expectLines(t, h.requests(),
		`{"method":"initialize","params":{"protocolVersion":1,"clientInfo":{"name":"claudesaurus","title":"Claudesaurus","version":"0.1.0"},"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false,"auth":{"terminal":true},"elicitation":{"form":{},"url":{}},"session":{"notices":{},"compaction":{},"promptSuggestions":{}},"_meta":{"terminal_output":true}}}}`,
		`{"method":"session/new","params":{`+session+`}}`,
		`{"method":"session/set_config_option","params":{"sessionId":"s1","configId":"model","value":"haiku"}}`,
		`{"method":"session/set_config_option","params":{"sessionId":"s1","configId":"mode","value":"auto"}}`,
		// An agent that takes no system prompt gets the guide with its first prompt, as a
		// resource when it takes those.
		`{"method":"session/prompt","params":{"sessionId":"s1","prompt":[{"type":"resource","resource":{"uri":"claudesaurus://display-guide","mimeType":"text/markdown","text":"GUIDE"}},{"type":"text","text":"hello"}]}}`,
	)

	h.take()
	h.session.Prompt("again", []protocol.PromptImage{{Data: "aGk=", MimeType: "image/png"}})
	requests := h.requests()
	equal(t, requests[len(requests)-1], `{"method":"session/prompt","params":{"sessionId":"s1","prompt":[{"type":"image","data":"aGk=","mimeType":"image/png"},{"type":"text","text":"again"}]}}`)

	// Steering a turn that is not running becomes a prompt of its own.
	h.session.Steer("steered", nil)
	requests = h.requests()
	equal(t, requests[len(requests)-2], `{"method":"_session/steering","params":{"sessionId":"s1","prompt":[{"type":"text","text":"steered"}],"_meta":{"steering":{"idleBehavior":"promptRequired"}}}}`)
	equal(t, requests[len(requests)-1], `{"method":"session/prompt","params":{"sessionId":"s1","prompt":[{"type":"text","text":"steered"}]}}`)

	// The agent's environment is the one given, with the launch command's variables over it.
	if got, _ := h.session.SetConfig("nope", protocol.TextValue("x")); got != nil {
		t.Errorf("got %v", got)
	}
	lines := h.take()
	equal(t, lines[len(lines)-1], `{"type":"error","fatal":false,"message":"Could not change nope: no such option"}`)
}

func TestAnAgentWithASystemPromptGetsTheGuideThereAndOneWithoutEmbeddedContextAsText(t *testing.T) {
	withPrompt := startFake(t, "systemPrompt", nil)
	withPrompt.session.Prompt("hi", nil)
	requests := withPrompt.requests()
	if !strings.HasSuffix(requests[1], `,"systemPrompt":{"mode":"append","content":[{"type":"text","text":"GUIDE"}]}}}`) {
		t.Errorf("session/new was %s", requests[1])
	}
	equal(t, requests[2], `{"method":"session/prompt","params":{"sessionId":"s1","prompt":[{"type":"text","text":"hi"}]}}`)

	plain := startFake(t, "bare", func(o *Options) { o.Resume = LatestSession() })
	plain.session.Prompt("hi", nil)
	plain.session.Prompt("more", nil)
	plain.session.Steer("ignored", nil)
	requests = plain.requests()
	equal(t, requests[2:], []string{
		`{"method":"session/prompt","params":{"sessionId":"s1","prompt":[{"type":"text","text":"GUIDE\n\n---\n\n"},{"type":"text","text":"hi"}]}}`,
		`{"method":"session/prompt","params":{"sessionId":"s1","prompt":[{"type":"text","text":"more"}]}}`,
	})
	if line := plain.lines()[3]; line != `{"type":"error","fatal":false,"message":"Fake cannot reopen past sessions, so this is a new one."}` {
		t.Errorf("got %s", line)
	}
}

func TestResumesTheLatestSessionAndReplaysItsHistory(t *testing.T) {
	h := startFake(t, "", func(o *Options) {
		o.Resume = LatestSession()
		o.ModeCeiling = ptr(ModeRank("default"))
	})
	features := `{"resume":true,"steer":false,"systemPrompt":false,"embeddedContext":false}`
	expectLines(t, h.take()[3:],
		h.cwd(fakeSession("new", features, "[]", true)),
		`{"type":"update","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"Earlier."}}}`,
		`{"type":"historyLoaded"}`,
		`{"type":"configOptions","configOptions":`+fakeOptions("default", "opus")+`}`,
	)
	requests := h.requests()
	equal(t, requests[1], `{"method":"session/list","params":{"cwd":"`+h.session.options.Cwd+`","cursor":null}}`)
	equal(t, requests[2], `{"method":"session/list","params":{"cwd":"`+h.session.options.Cwd+`","cursor":"page-2"}}`)
	if !strings.HasPrefix(requests[3], `{"method":"session/load","params":{"sessionId":"new","cwd":"`) {
		t.Errorf("got %s", requests[3])
	}

	h.session.ListSessions()
	expectLines(t, h.take(), `{"type":"sessions","sessions":[{"sessionId":"new","title":null,"updatedAt":"2026-06-01T00:00:00Z"},{"sessionId":"old","title":"Old","updatedAt":"2026-01-01T00:00:00Z"},{"sessionId":"untimed","title":null,"updatedAt":null}]}`)

	h.session.Resume("missing")
	expectLines(t, h.take(),
		h.cwd(fakeSession("missing", features, "[]", true)),
		`{"type":"error","fatal":false,"message":"Could not open session missing: Resource not found"}`,
	)

	// A mode broader than the ceiling is brought down when a session opens.
	h.session.SetConfig("mode", protocol.TextValue("bypassPermissions"))
	h.session.NewSession()
	expectLines(t, h.take(),
		`{"type":"configOptions","configOptions":`+fakeOptions("bypassPermissions", "opus")+`}`,
		h.cwd(fakeSession("s1", features, fakeOptions("bypassPermissions", "opus"), false)),
		`{"type":"update","update":{"sessionUpdate":"available_commands_update","availableCommands":[]}}`,
		`{"type":"account","account":{"label":"Fake","email":"someone@example.com"}}`,
		`{"type":"configOptions","configOptions":`+fakeOptions("default", "opus")+`}`,
	)
}

func TestAnAgentThatWantsTheUserSignedInShowsTheSignInPanel(t *testing.T) {
	panes := make(chan bool, 1)
	var login LaunchCommand
	var label string
	hasPane := false
	h := startFake(t, "auth,signInOnRetry", func(o *Options) {
		o.OpenTerminal = func(command LaunchCommand, name string) (<-chan bool, bool) {
			login, label = command, name
			return panes, hasPane
		}
	})
	methods := `[{"id":"login","name":"Log in","description":null,"kind":"terminal"},{"id":"browser","name":"Browser","description":"Sign in on the web","kind":"agent"}]`
	auth := func(status, command string) string {
		return `{"type":"auth","auth":{"methods":` + methods + `,"status":` + status + `,"command":` + command + `}}`
	}
	expectLines(t, h.take()[3:], auth("null", "null"))

	h.session.Authenticate("unknown")
	h.session.Authenticate("login")
	equal(t, label, "Fake sign-in")
	equal(t, login.Args, []string{"login"})
	equal(t, login.Env, []acp.EnvVariable{{Name: "FAKE_MODE", Value: "login"}, {Name: "A", Value: "1"}})
	expectLines(t, h.take(), auth(`"Run this in a terminal to sign in, then choose Try again."`, `"FAKE_MODE=login A=1 `+login.Command+` login"`))

	hasPane = true
	panes <- false
	h.session.Authenticate("login")
	expectLines(t, h.take(),
		auth(`"Sign in in the pane that opened below this one. This carries on when it closes."`, "null"),
		auth(`"The sign-in pane closed without signing in."`, "null"),
	)

	panes <- true
	h.session.Authenticate("login")
	h.waitFor(`"type":"account"`)
	lines := h.take()
	expectLines(t, lines[:2],
		auth(`"Sign in in the pane that opened below this one. This carries on when it closes."`, "null"),
		auth(`"Trying again…"`, "null"),
	)
	if !strings.HasPrefix(lines[2], `{"type":"session","session":{"sessionId":"s1"`) {
		t.Errorf("got %s", lines[2])
	}
	h.session.RetryAuth()
	equal(t, h.take(), []string{})
}

func TestSignsInThroughTheAgentAndSaysSoWhenStillNotSignedIn(t *testing.T) {
	h := startFake(t, "auth", nil)
	h.take()
	h.session.RetryAuth()
	lines := h.take()
	if len(lines) != 2 || !strings.Contains(lines[0], `"status":"Trying again…"`) || !strings.Contains(lines[1], `"status":"Still not signed in: Authentication required"`) {
		t.Errorf("got\n%s", strings.Join(lines, "\n"))
	}
	h.session.Authenticate("browser")
	lines = h.take()
	if !strings.Contains(lines[0], `"status":"Signing in with Browser. Finish in the browser window that opens."`) {
		t.Errorf("got %s", lines[0])
	}
	if !strings.HasPrefix(lines[1], `{"type":"session","session":{"sessionId":"s1"`) {
		t.Errorf("got %s", lines[1])
	}
	requests := h.requests()
	equal(t, requests[len(requests)-2], `{"method":"authenticate","params":{"methodId":"browser"}}`)
}

func TestTheChatsOwnToolsAreAllowedWithoutAskingAndOthersAskTheUser(t *testing.T) {
	h := startFake(t, "", nil)
	h.take()
	h.mu.Lock()
	h.onEmit = func(message protocol.MainMessage) {
		if request, ok := message.(protocol.MainPermissionRequest); ok {
			go h.session.ResolvePermission(request.RequestID, ptr("no"))
		}
	}
	h.mu.Unlock()
	h.session.Prompt("permissions", nil)
	lines := h.take()
	if len(lines) != 6 {
		t.Fatalf("got\n%s", strings.Join(lines, "\n"))
	}
	requestID, _ := protocol.AsString(protocol.Field([]byte(lines[1]), "requestId"))
	expectLines(t, lines[1:],
		`{"type":"permissionRequest","requestId":"`+requestID+`","toolCall":{"toolCallId":"t","title":"rm -rf build","_meta":{"claudeCode":{"toolName":"Bash"}}},"options":[{"optionId":"no","name":"Reject","kind":"reject_once"},{"optionId":"yes","name":"Allow","kind":"allow_once"}]}`,
		`{"type":"permissionClosed","requestId":"`+requestID+`"}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"{\"outcome\":{\"outcome\":\"selected\",\"optionId\":\"yes\"}}{\"outcome\":{\"outcome\":\"selected\",\"optionId\":\"no\"}}"}}}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done: permissions"}}}`,
		`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`,
	)
}

func TestStoppingATurnWithdrawsWhatItWasAskingTheUser(t *testing.T) {
	h := startFake(t, "", nil)
	h.take()
	done := make(chan struct{})
	go func() {
		h.session.Prompt("wait", nil)
		close(done)
	}()
	h.waitFor(`"permissionRequest"`)
	h.session.Cancel()
	h.waitFor(`"question"`)
	h.session.Cancel()
	<-done
	lines := h.take()
	kinds := []string{}
	for _, line := range lines {
		kind, _ := protocol.AsString(protocol.Field([]byte(line), "type"))
		kinds = append(kinds, kind)
	}
	equal(t, kinds, []string{"turnStarted", "permissionRequest", "permissionClosed", "question", "questionClosed", "update", "turnEnded"})
	equal(t, lines[5], `{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"{\"outcome\":{\"outcome\":\"cancelled\"}}{\"action\":\"cancel\"}"}}}`)
	equal(t, lines[6], `{"type":"turnEnded","sessionId":"s1","stopReason":"cancelled"}`)
	requests := h.requests()
	equal(t, requests[len(requests)-1], `{"method":"session/cancel","params":{"sessionId":"s1"}}`)

	// Answers to requests that are gone, or were never made, do nothing.
	h.session.ResolvePermission("gone", nil)
	h.session.AnswerQuestion("gone", protocol.QuestionAnswer{Action: protocol.AnswerDecline})
	equal(t, h.take(), []string{})
}

func TestTurnsRunInTheOrderAskedAndOneWaitingIsNotSentOnceTheChatChanged(t *testing.T) {
	h := startFake(t, "", nil)
	h.take()
	var turns sync.WaitGroup
	for _, text := range []string{"slow", "second", "third"} {
		turns.Add(1)
		reserved := make(chan struct{})
		go func() {
			defer turns.Done()
			var run func()
			h.session.locked(func() { run = h.session.reserveTurn(text, nil) })
			close(reserved)
			run()
		}()
		<-reserved
	}
	turns.Wait()
	expectLines(t, h.take(),
		`{"type":"turnStarted","sessionId":"s1"}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done: slow"}}}`,
		`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`,
		`{"type":"turnStarted","sessionId":"s1"}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done: second"}}}`,
		`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`,
		`{"type":"turnStarted","sessionId":"s1"}`,
		`{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Done: third"}}}`,
		`{"type":"turnEnded","sessionId":"s1","stopReason":"end_turn"}`,
	)

	started := make(chan struct{})
	h.mu.Lock()
	h.onEmit = func(message protocol.MainMessage) {
		if _, ok := message.(protocol.MainTurnStarted); ok {
			close(started)
		}
	}
	h.mu.Unlock()
	first := make(chan struct{})
	go func() {
		h.session.Prompt("slow", nil)
		close(first)
	}()
	<-started
	h.mu.Lock()
	h.onEmit = nil
	h.mu.Unlock()
	var late func()
	h.session.locked(func() { late = h.session.reserveTurn("late", nil) })
	h.session.NewSession()
	late()
	<-first
	lines := h.take()
	equal(t, lines[len(lines)-1], `{"type":"error","fatal":false,"message":"A message waiting for the last turn was not sent, since the chat changed."}`)

	h.session.Prompt("fail", nil)
	expectLines(t, h.take(),
		`{"type":"turnStarted","sessionId":"s2"}`,
		`{"type":"error","fatal":false,"message":"The model is overloaded"}`,
		`{"type":"turnEnded","sessionId":"s2","stopReason":"error"}`,
	)
}

func TestSaysSoWhenTheAgentExitsOrCannotBeStarted(t *testing.T) {
	h := startFake(t, "", nil)
	h.take()
	h.session.Prompt("crash", nil)
	expectLines(t, h.take(),
		`{"type":"turnStarted","sessionId":"s1"}`,
		`{"type":"error","fatal":true,"message":"Fake exited (code 3).\ntwo\nthree\nfour\nfive\nsix\nseven: it broke"}`,
		`{"type":"error","fatal":false,"message":"ACP connection closed"}`,
		`{"type":"turnEnded","sessionId":"s1","stopReason":"error"}`,
	)

	missing := &sessionHarness{t: t}
	session := NewSession(Options{
		Cwd:   t.TempDir(),
		Agent: protocol.AgentIdentity{ID: "none", Name: "None"},
		Prepare: func(func(string)) (Prepared, error) {
			return Prepared{Name: "None", Launch: LaunchCommand{Command: filepath.Join(t.TempDir(), "no-such-agent")}}, nil
		},
		Emit: func(message protocol.MainMessage) { missing.messages = append(missing.messages, message) },
	})
	session.Start()
	lines := missing.lines()
	if len(lines) != 4 || !strings.HasPrefix(lines[2], `{"type":"error","fatal":true,"message":"Could not start None: `) {
		t.Fatalf("got\n%s", strings.Join(lines, "\n"))
	}
	equal(t, lines[3], `{"type":"error","fatal":true,"message":"Could not start a None session: ACP connection closed"}`)

	unprepared := &sessionHarness{t: t}
	session = NewSession(Options{
		Agent:   protocol.AgentIdentity{ID: "goose", Name: "goose"},
		Prepare: func(func(string)) (Prepared, error) { return Prepared{}, fmt.Errorf("%s", UnsupportedAgent("goose")) },
		Emit:    func(message protocol.MainMessage) { unprepared.messages = append(unprepared.messages, message) },
	})
	session.Start()
	session.Prompt("nothing to send it to", nil)
	session.Cancel()
	session.NewSession()
	expectLines(t, unprepared.lines(),
		`{"type":"connecting","agent":{"id":"goose","name":"goose"},"detail":null}`,
		`{"type":"error","fatal":true,"message":"Could not start a goose session: Claudesaurus does not run goose. Use one of claude, codex, grok, cursor, antigravity, opencode, kiro, muse, pi."}`,
	)
}

func TestNothingReachesThePageOnceTheSessionIsDisposed(t *testing.T) {
	h := startFake(t, "", nil)
	done := make(chan struct{})
	go func() {
		h.session.Prompt("wait", nil)
		close(done)
	}()
	h.waitFor(`"permissionRequest"`)
	h.take()
	h.session.Dispose()
	<-done
	h.session.Prompt("more", nil)
	time.Sleep(50 * time.Millisecond)
	equal(t, h.take(), []string{})
}

func TestTheChatsOwnToolsAreKnownByEveryNameAgentsGiveThem(t *testing.T) {
	tool := func(text string) protocol.ToolCallUpdate {
		var toolCall protocol.ToolCallUpdate
		if err := json.Unmarshal([]byte(text), &toolCall); err != nil {
			t.Fatal(err)
		}
		return toolCall
	}
	for text, want := range map[string]bool{
		`{"toolCallId":"t","_meta":{"claudeCode":{"toolName":"mcp__claudesaurus__spawn_subagent"}}}`:                 true,
		`{"toolCallId":"t","_meta":{"claudeCode":{"toolName":"mcp__claudesaurus__delete_everything"}}}`:              false,
		`{"toolCallId":"t","title":"claudesaurus: celebrate","_meta":{"claudeCode":{"toolName":"Bash"}}}`:            false,
		`{"toolCallId":"t","_meta":{"mcp":{"server":"claudesaurus","tool":"ask_parent"}}}`:                           true,
		`{"toolCallId":"t","title":"claudesaurus: celebrate","_meta":{"mcp":{"server":"other","tool":"celebrate"}}}`: false,
		`{"toolCallId":"t","title":"claudesaurus: celebrate"}`:                                                       true,
		`{"toolCallId":"t","title":"mcp.claudesaurus.wait_for_background"}`:                                          true,
		`{"toolCallId":"t","title":"claudesaurus_list_subagents","_meta":{"mcp":{"server":7}}}`:                      true,
		`{"toolCallId":"t","title":"claudesaurus: rm"}`:                                                              false,
		`{"toolCallId":"t","title":"Run claudesaurus: celebrate"}`:                                                   false,
		`{"toolCallId":"t"}`: false,
	} {
		if got := IsAutoAllowed(tool(text)); got != want {
			t.Errorf("IsAutoAllowed(%s) = %v", text, got)
		}
	}
}
