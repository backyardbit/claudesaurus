// Package agenttest is a stand-in for an agent, for tests: a small ACP agent that speaks on its
// standard streams and does what its prompts name. A test binary becomes one by calling
// RunIfAsked first thing in its TestMain, and starts one by running itself with Env set.
package agenttest

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

const (
	// Env names the stand-in's behaviours, a comma-separated list that may be empty. A process
	// that has it set is to be the stand-in.
	Env = "CLAUDESAURUS_FAKE_AGENT"
	// LogEnv names a file the stand-in appends each request it gets to, one a line as
	// {"method": …, "params": …}.
	LogEnv = "CLAUDESAURUS_FAKE_AGENT_LOG"
)

// RunIfAsked runs the stand-in when Env is set, and reports whether it did.
func RunIfAsked() bool {
	behaviours, ok := os.LookupEnv(Env)
	if ok {
		Run(behaviours)
	}
	return ok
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

// ConfigOptions is the JSON of the stand-in's config options, in a mode and with a model.
func ConfigOptions(mode, model string) string {
	return "[" + fmt.Sprintf(fakeModes, mode) + "," + fmt.Sprintf(fakeModels, model) + "]"
}

const fakeModes = `{"id":"mode","name":"Mode","category":"mode","type":"select","currentValue":"%s","options":[{"value":"default","name":"Manual"},{"value":"auto","name":"Auto"},{"value":"bypassPermissions","name":"Bypass"}]}`
const fakeModels = `{"id":"model","name":"Model","category":"model","type":"select","currentValue":"%s","options":[{"value":"opus","name":"Opus"},{"value":"haiku","name":"Haiku"}]}`

// Run speaks ACP on the standard streams until its input ends, as the behaviours named in a
// comma-separated list tell it:
//
//	auth           needs a sign-in before it opens a session
//	signInOnRetry  is signed in once a session was refused
//	bare           reports no capabilities
//	embedded       takes embedded context in a prompt
//	systemPrompt   takes a system prompt
//	steer          says it can be steered
//
// A turn does what the last block of text of its prompt names (see prompt), and otherwise
// answers "Done: " and the text.
func Run(behaviours string) {
	f := &fakeAgent{is: map[string]bool{}, out: bufio.NewWriter(os.Stdout), waiting: map[string]chan json.RawMessage{}}
	for _, behaviour := range strings.Split(behaviours, ",") {
		f.is[behaviour] = true
	}
	if file := os.Getenv(LogEnv); file != "" {
		f.log, _ = os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	}
	mode, model := "default", "opus"
	configOptions := func() string {
		return ConfigOptions(mode, model)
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
	case "always":
		// Asks with no way to allow it once, as Antigravity does for some tools.
		asked := f.request("session/request_permission", `{"sessionId":"`+sessionID+`","toolCall":{"toolCallId":"t","title":"Write a file","_meta":{}},"options":[{"optionId":"no","name":"Reject","kind":"reject_once"},{"optionId":"always","name":"Always allow","kind":"allow_always"}]}`)
		say(string(asked))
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
