package launcher

import (
	"encoding/json"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ParseArgs reads a command line as Node's util.parseArgs does with strict set to false, which
// is how the TypeScript app reads its flags. stringOptions are the options that take a value;
// every other option is a switch. A value is a string, or true for an option given without one.
//
// The rules worth knowing: a string option takes the next argument whatever it looks like;
// --name=value works for any option; an unknown option is a switch and does not take the next
// argument; -abc is the switches a, b and c; everything after -- is positional; and when an
// option is repeated the last one wins.
func ParseArgs(args []string, stringOptions map[string]bool) (values map[string]any, positionals []string) {
	values = map[string]any{}
	store := func(name string, value *string) {
		if name == "__proto__" {
			return
		}
		if value == nil {
			values[name] = true
		} else {
			values[name] = *value
		}
	}

	remaining := append([]string(nil), args...)
	for len(remaining) > 0 {
		arg := remaining[0]
		remaining = remaining[1:]
		runes := []rune(arg)

		if arg == "--" {
			positionals = append(positionals, remaining...)
			break
		}

		lone := len(runes) == 2 && runes[0] == '-' && runes[1] != '-'
		long := len(runes) > 2 && strings.HasPrefix(arg, "--")
		// Node looks for the equals sign from the fourth character on, so "--=x" is an option
		// named "=x", not an empty name with a value.
		hasValue := long && strings.ContainsRune(string(runes[3:]), '=')

		switch {
		case lone, long && !hasValue:
			name := string(runes[1:])
			if long {
				name = string(runes[2:])
			}
			if stringOptions[name] && len(remaining) > 0 {
				value := remaining[0]
				remaining = remaining[1:]
				store(name, &value)
			} else {
				store(name, nil)
			}
		case len(runes) > 2 && runes[0] == '-' && runes[1] != '-' && !stringOptions[string(runes[1])]:
			// A group of short switches: -abc is -a -b -c. A string option in the middle takes
			// the rest of the group as its value.
			var expanded []string
			for i := 1; i < len(runes); i++ {
				if !stringOptions[string(runes[i])] || i == len(runes)-1 {
					expanded = append(expanded, "-"+string(runes[i]))
				} else {
					expanded = append(expanded, "-"+string(runes[i:]))
					break
				}
			}
			remaining = append(expanded, remaining...)
		case len(runes) > 2 && runes[0] == '-' && runes[1] != '-':
			// A short string option with its value attached: -fFILE.
			value := string(runes[2:])
			store(string(runes[1]), &value)
		case hasValue:
			equal := strings.Index(arg, "=")
			value := arg[equal+1:]
			store(arg[2:equal], &value)
		default:
			positionals = append(positionals, arg)
		}
	}
	return values, positionals
}

// ChatFlags are the chat's own flags, as src/main/main.ts reads them. A nil string was not
// given, or was given without a value; an empty one was given as --name= .
type ChatFlags struct {
	Model       *string
	Effort      *string
	Mode        *string
	Resume      *string
	Continue    bool
	Agent       *string
	DraftFile   *string
	PromptFile  *string
	ResultFile  *string
	ParentBlock *string
	// ParentSocket is where a subagent on another machine reaches the chat that started it: a
	// socket Rex forwards from that chat's machine. A leading ~ is the home folder.
	ParentSocket *string
	// ChatSocket is where the chat is to listen instead of a socket of its own choosing, so
	// that the chat that started it can have Rex forward it. A leading ~ is the home folder.
	ChatSocket *string
	// Folder is the folder to work in, relative to the home folder unless it is absolute.
	Folder *string
	// ModeCeiling is the rank a subagent's permission mode may not exceed. Nil when it was not
	// given or is not a whole number.
	ModeCeiling *int
}

var chatStringFlags = map[string]bool{
	"model":         true,
	"effort":        true,
	"mode":          true,
	"resume":        true,
	"agent":         true,
	"draft-file":    true,
	"prompt-file":   true,
	"result-file":   true,
	"parent-block":  true,
	"parent-socket": true,
	"chat-socket":   true,
	"folder":        true,
	"mode-ceiling":  true,
}

// ParseChatFlags reads the chat's flags. Unknown flags and positionals are ignored, a flag of
// the wrong kind (--model without a value, --continue=yes) counts as not given.
func ParseChatFlags(args []string) ChatFlags {
	values, _ := ParseArgs(args, chatStringFlags)
	text := func(name string) *string {
		if value, ok := values[name].(string); ok {
			return &value
		}
		return nil
	}
	flags := ChatFlags{
		Model:       text("model"),
		Effort:      text("effort"),
		Mode:        text("mode"),
		Resume:      text("resume"),
		Agent:       text("agent"),
		DraftFile:   text("draft-file"),
		PromptFile:  text("prompt-file"),
		ResultFile:  text("result-file"),
		ParentBlock: text("parent-block"),

		ParentSocket: text("parent-socket"),
		ChatSocket:   text("chat-socket"),
		Folder:       text("folder"),
	}
	flags.Continue = values["continue"] == true
	if raw, given := values["mode-ceiling"]; given {
		// z.coerce.number().int(): the value goes through JavaScript's Number(), so a bare
		// --mode-ceiling is Number(true), which is 1.
		number := 1.0
		if value, ok := raw.(string); ok {
			number = jsNumber(value)
		}
		if number == math.Trunc(number) && math.Abs(number) <= 1<<53-1 {
			ceiling := int(number)
			flags.ModeCeiling = &ceiling
		}
	}
	return flags
}

// PullRequestArgs are `claudesaurus pr`'s arguments, as src/main/prViewer.ts reads them.
type PullRequestArgs struct {
	// Target names the pull request: a number, owner/repo#N or a URL. Empty means the pull
	// request of the branch checked out in the working folder.
	Target string
	// Chat is the chat that opened the viewer from a link, when one did: tasks go back to it.
	Chat *ChatLink
}

// ChatLink is the chat a pull request viewer was opened from.
type ChatLink struct {
	// Socket is the chat's socket (--chat-socket).
	Socket string
	// Block is the chat's Rex pane, to focus once a task is in its composer (--chat-block).
	Block *string
}

// ParsePullRequestArgs reads the arguments after `pr`: the first positional is the pull request,
// and --chat-socket with --chat-block say which chat opened the viewer.
func ParsePullRequestArgs(args []string) PullRequestArgs {
	values, positionals := ParseArgs(args, map[string]bool{"chat-socket": true, "chat-block": true})
	var parsed PullRequestArgs
	if len(positionals) > 0 {
		parsed.Target = positionals[0]
	}
	if socket, ok := values["chat-socket"].(string); ok && socket != "" {
		parsed.Chat = &ChatLink{Socket: socket}
		if block, ok := values["chat-block"].(string); ok {
			parsed.Chat.Block = &block
		}
	}
	return parsed
}

var jsDecimal = regexp.MustCompile(`^[+-]?(?:[0-9]+\.?[0-9]*(?:[eE][+-]?[0-9]+)?|\.[0-9]+(?:[eE][+-]?[0-9]+)?)$`)

// jsNumber is JavaScript's Number(text): NaN for what is not a numeric literal.
func jsNumber(text string) float64 {
	text = strings.TrimFunc(text, func(r rune) bool {
		switch r {
		case '\t', '\n', '\v', '\f', '\r', ' ', 0x00a0, 0xfeff, 0x2028, 0x2029, 0x1680, 0x202f, 0x205f, 0x3000:
			return true
		}
		return r >= 0x2000 && r <= 0x200a
	})
	switch text {
	case "":
		return 0
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(text) > 2 && text[0] == '0' {
		base := 0
		switch text[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			digits := text[2:]
			if strings.ContainsAny(digits, "+-_") {
				return math.NaN()
			}
			if value, err := strconv.ParseUint(digits, base, 64); err == nil {
				return float64(value)
			}
			return math.NaN()
		}
	}
	if !jsDecimal.MatchString(text) {
		return math.NaN()
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil && !math.IsInf(value, 0) {
		return math.NaN()
	}
	return value
}

// RestartRequest is what the chat leaves in the restart file when the user runs /restart: the
// session to reopen, and the newer version to switch to if one is installed. A nil field is
// written as null.
type RestartRequest struct {
	SessionID *string `json:"sessionId"`
	AgentID   *string `json:"agentId"`
	Root      *string `json:"root"`
	Version   *string `json:"version"`
}

// RestartArgs is the command line to start again with: the previous one without its session
// flags, then the agent and session to reopen. When a session is reopened its model, effort and
// mode come back with it, so those startup flags are dropped as well.
func RestartArgs(previousArgs []string, request RestartRequest) []string {
	sessionID, agentID := deref(request.SessionID), deref(request.AgentID)
	stripWithValue := map[string]bool{"--resume": true, "--agent": true}
	if sessionID != "" {
		stripWithValue["--model"] = true
		stripWithValue["--effort"] = true
		stripWithValue["--mode"] = true
	}
	kept := []string{}
	for i := 0; i < len(previousArgs); i++ {
		arg := previousArgs[i]
		if arg == "--continue" {
			continue
		}
		if stripWithValue[arg] {
			i++
			continue
		}
		if eq := strings.Index(arg, "="); eq != -1 && stripWithValue[arg[:eq]] {
			continue
		}
		kept = append(kept, arg)
	}
	if agentID != "" {
		kept = append(kept, "--agent", agentID)
	}
	if sessionID != "" {
		kept = append(kept, "--resume", sessionID)
	}
	return kept
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// ResolveResumeFileArgs replaces --resume-file with what the file says to reopen: a chat's agent
// and session (or, for a chat that never started a session, its startup settings), or a pull
// request. The file is the state a pane reports to the terminal so it can be brought back after
// a restart; reading it marks it as still in use. A file that is missing or unreadable leaves
// the other arguments.
func ResolveResumeFileArgs(args []string) []string {
	file := ""
	remaining := []string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--resume-file":
			i++
			file = ""
			if i < len(args) {
				file = args[i]
			}
		case strings.HasPrefix(arg, "--resume-file="):
			file = arg[len("--resume-file="):]
		default:
			remaining = append(remaining, arg)
		}
	}
	if file == "" {
		return args
	}

	content, err := os.ReadFile(file)
	if err != nil {
		return remaining
	}
	var parsed any
	if err := json.Unmarshal(content, &parsed); err != nil {
		return remaining
	}
	now := time.Now()
	if err := os.Chtimes(file, now, now); err != nil {
		return remaining
	}
	state, ok := parsed.(map[string]any)
	if !ok || state["version"] != float64(1) {
		return remaining
	}
	text := func(name string) string {
		value, _ := state[name].(string)
		return value
	}
	if state["kind"] == "pr" && text("target") != "" {
		return append([]string{"pr", text("target")}, remaining...)
	}
	if state["kind"] == "chat" && text("agentId") != "" {
		resolved := []string{"--agent", text("agentId")}
		if text("sessionId") != "" {
			resolved = append(resolved, "--resume", text("sessionId"))
		} else {
			for _, key := range []string{"model", "effort", "mode"} {
				if text(key) != "" {
					resolved = append(resolved, "--"+key, text(key))
				}
			}
		}
		return append(resolved, remaining...)
	}
	return remaining
}
