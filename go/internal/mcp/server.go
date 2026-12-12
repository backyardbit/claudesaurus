package mcp

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/chatsocket"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// The variables the chat starts the server with.
const (
	SocketEnv   = "CLAUDESAURUS_CHAT_SOCKET"
	SubagentEnv = "CLAUDESAURUS_SUBAGENT"
)

// EnvVar is one variable of a ServerConfig.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ServerConfig is the stdio MCP server as a chat names it to its agent when it opens a
// session: the entry of ACP's mcpServers.
type ServerConfig struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Env     []EnvVar `json:"env"`
}

// Config is the claudesaurus server for a chat that listens at socket. command and args start
// the server (a program that calls Main). subagent tells that the chat was started with
// --parent-block, which adds the ask_parent tool.
func Config(command string, args []string, socket string, subagent bool) ServerConfig {
	flag := "0"
	if subagent {
		flag = "1"
	}
	return ServerConfig{
		Name:    "claudesaurus",
		Command: command,
		Args:    args,
		Env:     []EnvVar{{Name: SocketEnv, Value: socket}, {Name: SubagentEnv, Value: flag}},
	}
}

// Server is the claudesaurus MCP server.
type Server struct {
	// Socket is the chat's socket, "" when no chat listens.
	Socket string
	// Subagent adds the ask_parent tool.
	Subagent bool
	// Send hands a message to the chat; chatsocket.Send unless set.
	Send func(socketPath string, message chatsocket.Message) (*string, error)
}

// FromEnv is the server as the chat configured it through the environment.
func FromEnv() *Server {
	return &Server{Socket: os.Getenv(SocketEnv), Subagent: os.Getenv(SubagentEnv) == "1"}
}

// Main serves on stdin and stdout until stdin ends.
func Main() {
	_ = FromEnv().Serve(os.Stdin, os.Stdout)
}

func integer(raw json.RawMessage) (*int64, bool) {
	value, ok := jsfmt.AsInt(raw)
	return &value, ok
}

// chatMessage turns a tool call into the message for the chat, or into the refusal for a call
// whose arguments do not fit. arguments is nil when the call has none.
func chatMessage(name string, arguments json.RawMessage) (message chatsocket.Message, refusal string) {
	input, isObject := jsfmt.AsObject(arguments)
	switch name {
	case "celebrate":
		message = chatsocket.Message{Type: chatsocket.Celebrate}
		if raw, present := input["pr"]; isObject && present {
			if pr, ok := integer(raw); ok {
				message.PR = pr
			}
		}
		return message, ""
	case "spawn_subagent":
		agent, okAgent := input.OptionalString("agent")
		title, okTitle := input.String("title")
		task, okTask := input.String("task")
		model, okModel := input.OptionalString("model")
		isolation, okIsolation := input.OptionalString("isolation")
		host, okHost := input.OptionalString("host")
		if !isObject || !okAgent || !okTitle || !okTask || !okModel || !okIsolation || !okHost ||
			(agent != nil && *agent == "") || title == "" || task == "" || (host != nil && *host == "") ||
			(isolation != nil && *isolation != "shared" && *isolation != "worktree") {
			return message, "spawn_subagent needs a title and a task."
		}
		message = chatsocket.Message{
			Type: chatsocket.SpawnSubagent, Agent: agent, Title: title, Task: task, Model: model,
			Isolation: "shared", Host: host,
		}
		if isolation != nil {
			message.Isolation = *isolation
		}
		return message, ""
	case "message_subagent":
		id, okID := input.String("id")
		text, okText := input.String("text")
		if !okID || !okText || id == "" || text == "" {
			return message, "message_subagent needs the subagent's id and a text."
		}
		return chatsocket.Message{Type: chatsocket.MessageSubagent, ID: id, Text: text}, ""
	case "ask_parent":
		question, ok := input.String("question")
		if !ok || question == "" {
			return message, "ask_parent needs a question."
		}
		return chatsocket.Message{Type: chatsocket.AskParent, Question: question}, ""
	case "cancel_subagent":
		id, ok := input.String("id")
		if !ok || id == "" {
			return message, "cancel_subagent needs the subagent's id."
		}
		return chatsocket.Message{Type: chatsocket.CancelSubagent, ID: id}, ""
	case "wait_for_background":
		ids, ok := input.Strings("ids")
		waiting := true
		if raw, present := input["waiting"]; present {
			var okWaiting bool
			waiting, okWaiting = jsfmt.AsBool(raw)
			ok = ok && okWaiting
		}
		if !ok || len(ids) == 0 || slices.Contains(ids, "") {
			return message, "wait_for_background needs the commands' ids."
		}
		return chatsocket.Message{Type: chatsocket.WaitForBackground, IDs: ids, Waiting: waiting}, ""
	case "list_subagents":
		return chatsocket.Message{Type: chatsocket.ListSubagents}, ""
	}
	return message, "No tool named " + name + "."
}

func textResult(value string, isError bool) string {
	flag := "false"
	if isError {
		flag = "true"
	}
	return `{"content":[{"type":"text","text":` + jsfmt.Quote(value) + `}],"isError":` + flag + `}`
}

// call runs a tool and returns the result of tools/call.
func (s *Server) call(name string, arguments json.RawMessage) string {
	message, refusal := chatMessage(name, arguments)
	if refusal != "" {
		return textResult(refusal, true)
	}
	if s.Socket == "" {
		return textResult("No chat is listening.", true)
	}
	send := s.Send
	if send == nil {
		send = chatsocket.Send
	}
	answer, err := send(s.Socket, message)
	switch {
	case err != nil:
		return textResult(err.Error(), true)
	case answer == nil:
		return textResult("The chat is celebrating.", false)
	}
	return textResult(*answer, false)
}

// requestID reads the id of a request, a string or a number, as JSON.stringify writes it back.
func requestID(raw json.RawMessage) (string, bool) {
	if text, ok := jsfmt.AsString(raw); ok {
		return jsfmt.Quote(text), true
	}
	if number, ok := jsfmt.AsNumber(raw); ok {
		return jsfmt.Number(number), true
	}
	return "", false
}

// Serve answers the JSON-RPC requests that arrive on in, one per line, on out, until in ends.
// A line that is no request with an id is ignored. Tool calls run concurrently, so their
// answers can come in another order than the calls.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	var writing sync.Mutex
	write := func(id, key, value string) {
		writing.Lock()
		defer writing.Unlock()
		_, _ = io.WriteString(out, `{"jsonrpc":"2.0","id":`+id+`,"`+key+`":`+value+"}\n")
	}
	var calls sync.WaitGroup
	defer calls.Wait()

	handle := func(line []byte) {
		request, ok := jsfmt.AsObject(line)
		if !ok {
			return
		}
		id, okID := requestID(request["id"])
		method, okMethod := request.String("method")
		if !okID || !okMethod {
			return
		}
		rawParams, hasParams := request["params"]
		params, paramsFit := jsfmt.AsObject(rawParams)
		switch method {
		case "initialize":
			version, okVersion := params.OptionalString("protocolVersion")
			if hasParams && (!paramsFit || !okVersion) {
				break
			}
			if version == nil {
				latest := "2025-06-18"
				version = &latest
			}
			write(id, "result", `{"protocolVersion":`+jsfmt.Quote(*version)+
				`,"capabilities":{"tools":{}},"serverInfo":{"name":"claudesaurus","version":"1.0.0"}}`)
			return
		case "ping":
			write(id, "result", "{}")
			return
		case "tools/list":
			write(id, "result", ToolsJSON(s.Subagent))
			return
		case "tools/call":
			name, okName := params.String("name")
			if !paramsFit || !okName {
				break
			}
			calls.Add(1)
			go func() {
				defer calls.Done()
				write(id, "result", s.call(name, params["arguments"]))
			}()
			return
		}
		write(id, "error", `{"code":-32601,"message":`+jsfmt.Quote("No method "+method+".")+`}`)
	}

	reader := bufio.NewReader(in)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			handle(line)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// AutoAllowed are the tools of this server that an agent may call without asking the user, in
// the order the chat names them to an agent.
var AutoAllowed = []string{
	"celebrate",
	"spawn_subagent",
	"list_subagents",
	"cancel_subagent",
	"message_subagent",
	"wait_for_background",
	"ask_parent",
}

var autoAllowed = func() map[string]bool {
	allowed := map[string]bool{}
	for _, tool := range AutoAllowed {
		allowed[tool] = true
	}
	return allowed
}()

// ClaudePrefix is what Claude Code puts before the name of one of this server's tools.
const ClaudePrefix = "mcp__claudesaurus__"

var titlePattern = regexp.MustCompile(`^(?:mcp\.)?claudesaurus(?:: |_|\.)(\w+)$`)

// IsAutoAllowed reports whether a tool call an agent asks permission for is one of this
// server's tools, which run without asking: the isAutoAllowed of src/main/agent.ts. title is
// the tool call's title ("" if it has none) and meta its _meta (nil if it has none). The tool
// is read from _meta.claudeCode.toolName as Claude reports it, else from _meta.mcp as
// Antigravity does, else from the title.
func IsAutoAllowed(title string, meta json.RawMessage) bool {
	object, _ := jsfmt.AsObject(meta)
	tool := ""
	if claude, ok := object.Object("claudeCode"); ok {
		if name, ok := claude.String("toolName"); ok {
			name, ours := strings.CutPrefix(name, ClaudePrefix)
			return ours && autoAllowed[name]
		}
	}
	if mcp, ok := object.Object("mcp"); ok {
		server, okServer := mcp.String("server")
		name, okTool := mcp.String("tool")
		if okServer && okTool {
			return server == "claudesaurus" && autoAllowed[name]
		}
	}
	if match := titlePattern.FindStringSubmatch(title); match != nil {
		tool = match[1]
	}
	return autoAllowed[tool]
}
