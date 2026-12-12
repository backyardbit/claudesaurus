// Package fixture reads the golden fixtures in spec/golden/fixtures and plays them to a page
// from the Go side, as spec/golden/fixtures/bridge.js plays them inside the page: a chat fixture's
// messages after the page says "ready", its replies after each message of a type, and a PR
// fixture's answers to claudesaurusPr calls.
package fixture

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Step is one message and the delay before it, after the previous step.
type Step struct {
	Delay   time.Duration
	Message json.RawMessage
}

// Chat is a chat fixture: {description, messages: [[delayMs, MainMessage] | {"$include": file}],
// replies?: {<UiMessage type>: [[delayMs, MainMessage]]}}.
type Chat struct {
	Description string
	Messages    []Step
	Replies     map[string][]Step
}

// PR is a PR fixture: {target, calls: {<method> | <method>:<JSON input>: result}}.
type PR struct {
	Target json.RawMessage            `json:"target"`
	Calls  map[string]json.RawMessage `json:"calls"`
}

// LoadChat reads dir/name.json, expanding includes.
func LoadChat(dir, name string) (*Chat, error) {
	var raw struct {
		Description string                       `json:"description"`
		Messages    []json.RawMessage            `json:"messages"`
		Replies     map[string][]json.RawMessage `json:"replies"`
	}
	if err := readJSON(dir, name, &raw); err != nil {
		return nil, err
	}
	c := &Chat{Description: raw.Description, Replies: map[string][]Step{}}
	var err error
	if c.Messages, err = expand(dir, raw.Messages); err != nil {
		return nil, err
	}
	for kind, steps := range raw.Replies {
		if c.Replies[kind], err = expand(dir, steps); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// LoadPR reads a PR fixture.
func LoadPR(dir, name string) (*PR, error) {
	var p PR
	return &p, readJSON(dir, name, &p)
}

func readJSON(dir, name string, v any) error {
	data, err := os.ReadFile(filepath.Join(dir, strings.TrimSuffix(name, ".json")+".json"))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func expand(dir string, steps []json.RawMessage) ([]Step, error) {
	var out []Step
	for _, s := range steps {
		if bytes.HasPrefix(bytes.TrimSpace(s), []byte("[")) {
			var pair []json.RawMessage
			if err := json.Unmarshal(s, &pair); err != nil || len(pair) != 2 {
				return nil, fmt.Errorf("bad step %s", s)
			}
			var ms float64
			if err := json.Unmarshal(pair[0], &ms); err != nil {
				return nil, err
			}
			out = append(out, Step{Delay: time.Duration(ms * float64(time.Millisecond)), Message: pair[1]})
			continue
		}
		var include struct {
			Include string `json:"$include"`
		}
		if err := json.Unmarshal(s, &include); err != nil || include.Include == "" {
			return nil, fmt.Errorf("bad step %s", s)
		}
		inner, err := LoadChat(dir, include.Include)
		if err != nil {
			return nil, err
		}
		out = append(out, inner.Messages...)
	}
	return out, nil
}

// Resolve replaces {"$now": ms} with epoch+ms in milliseconds and {"$iso": ms} with that time
// as an ISO string, as bridge.js does.
func Resolve(raw json.RawMessage, epoch time.Time) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return raw
	}
	out, err := json.Marshal(resolve(v, epoch))
	if err != nil {
		return raw
	}
	return out
}

func resolve(v any, epoch time.Time) any {
	switch x := v.(type) {
	case []any:
		for i := range x {
			x[i] = resolve(x[i], epoch)
		}
		return x
	case map[string]any:
		if n, ok := x["$now"].(json.Number); ok && len(x) == 1 {
			ms, _ := n.Float64()
			return json.Number(fmt.Sprint(epoch.UnixMilli() + int64(ms)))
		}
		if n, ok := x["$iso"].(json.Number); ok && len(x) == 1 {
			ms, _ := n.Float64()
			return epoch.Add(time.Duration(ms * float64(time.Millisecond))).UTC().Format("2006-01-02T15:04:05.000Z")
		}
		for k, e := range x {
			x[k] = resolve(e, epoch)
		}
		return x
	}
	return v
}

// Player plays a chat fixture: Ui is called with each message type the page sends, and emit
// gets each MainMessage, resolved against the epoch, at its time.
type Player struct {
	chat  *Chat
	epoch time.Time
	emit  func(json.RawMessage)
	mu    sync.Mutex
}

// NewPlayer makes a player.
func NewPlayer(chat *Chat, epoch time.Time, emit func(json.RawMessage)) *Player {
	return &Player{chat: chat, epoch: epoch, emit: emit}
}

// Ui reacts to a message from the page.
func (p *Player) Ui(messageType string) {
	if messageType == "ready" {
		p.play(p.chat.Messages)
	}
	p.play(p.chat.Replies[messageType])
}

func (p *Player) play(steps []Step) {
	if len(steps) == 0 {
		return
	}
	go func() {
		start := time.Now()
		at := time.Duration(0)
		for _, s := range steps {
			at += s.Delay
			if wait := time.Until(start.Add(at)); wait > 0 {
				time.Sleep(wait)
			}
			p.mu.Lock()
			p.emit(Resolve(s.Message, p.epoch))
			p.mu.Unlock()
		}
	}()
}

// ErrPending is returned for a call the fixture has no answer to (the page's promise never
// settles, as in bridge.js).
var ErrPending = errors.New("no answer in the fixture")

// Answer is claudesaurusPr's operation (target, call, handoff) against the fixture: the result
// as JSON, or an error for {"$error": message}.
func (p *PR) Answer(args []json.RawMessage, epoch time.Time) (json.RawMessage, error) {
	var op string
	if len(args) == 0 || json.Unmarshal(args[0], &op) != nil {
		return nil, errors.New("bad call")
	}
	var value json.RawMessage
	switch op {
	case "target":
		value = p.Target
	case "handoff":
		value = json.RawMessage(`{"chat":"opened-from","cwd":"/home/you/work/my-app","branch":null,"isOnPullRequestHead":true}`)
	case "call":
		var method string
		if len(args) < 2 || json.Unmarshal(args[1], &method) != nil {
			return nil, errors.New("bad call")
		}
		input := "undefined"
		if len(args) > 2 {
			input = string(args[2])
		}
		if v, ok := p.Calls[method+":"+input]; ok {
			value = v
		} else {
			value = p.Calls[method]
		}
	}
	if value == nil {
		return nil, ErrPending
	}
	value = Resolve(value, epoch)
	var e struct {
		Error string `json:"$error"`
	}
	if json.Unmarshal(value, &e) == nil && e.Error != "" {
		return nil, errors.New(e.Error)
	}
	return value, nil
}
