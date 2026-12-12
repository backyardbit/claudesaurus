package rex

import (
	"context"
	"encoding/json"
	"io"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// The calls below are the ones src/main/subagents.ts makes to run subagents in panes of their
// own Rex session.

// StatusRecord is what a program in a pane last reported about itself.
type StatusRecord struct {
	State        string
	Msg          *string
	App          *string
	EffectiveApp *string
	UpdatedAt    *string
}

func statusRecord(raw json.RawMessage) (StatusRecord, bool) {
	object, ok := jsfmt.AsObject(raw)
	if !ok {
		return StatusRecord{}, false
	}
	state, okState := object.String("state")
	msg, okMsg := object.NullishString("msg")
	app, okApp := object.NullishString("app")
	effective, okEffective := object.NullishString("effective_app")
	updated, okUpdated := object.NullishString("updated_at")
	if !okState || !okMsg || !okApp || !okEffective || !okUpdated {
		return StatusRecord{}, false
	}
	return StatusRecord{State: state, Msg: msg, App: app, EffectiveApp: effective, UpdatedAt: updated}, true
}

// ProgramStatus asks a pane for the status records of the programs in it.
func (c *Client) ProgramStatus(ctx context.Context, pane string) ([]StatusRecord, error) {
	parsed, err := c.object(ctx, "block", "call", "-s", pane, "-b", pane, "program_status")
	if err != nil {
		return nil, err
	}
	items, ok := jsfmt.AsArray(parsed["records"])
	if !ok {
		return nil, errUnexpected
	}
	records := make([]StatusRecord, 0, len(items))
	for _, item := range items {
		record, ok := statusRecord(item)
		if !ok {
			return nil, errUnexpected
		}
		records = append(records, record)
	}
	return records, nil
}

// SessionOf is the session a pane is in.
func (c *Client) SessionOf(ctx context.Context, block string) (string, error) {
	parsed, err := c.object(ctx, "block", "inspect", "-s", block, block, "--json")
	if err != nil {
		return "", err
	}
	session, ok := parsed.String("session_id")
	if !ok {
		return "", errUnexpected
	}
	return session, nil
}

// SessionWindows counts the windows of a session.
func (c *Client) SessionWindows(ctx context.Context, session string) (int, error) {
	parsed, err := c.object(ctx, "session", "inspect", session, "--json")
	if err != nil {
		return 0, err
	}
	raw, present := parsed["windows"]
	if !present {
		return 0, nil
	}
	windows, ok := jsfmt.AsArray(raw)
	if !ok {
		return 0, errUnexpected
	}
	return len(windows), nil
}

// Opened is a pane Rex opened, and the window it is in when Rex named one.
type Opened struct {
	Window string
	Blocks []string
}

// cwdArgs is the --cwd argument for a folder, and nothing for "": a pane on another machine
// finds its folder by itself.
func cwdArgs(cwd string) []string {
	if cwd == "" {
		return nil
	}
	return []string{"--cwd", cwd}
}

// RunInSession runs a command in a new window of a session, without bringing it to the front.
// An empty cwd leaves the folder to Rex.
func (c *Client) RunInSession(
	ctx context.Context, session, title, cwd string, envArgs, command []string,
) (Opened, error) {
	args := []string{"run", "-s", session, "--focus=false", "--json", "--label", title}
	args = append(args, cwdArgs(cwd)...)
	args = append(args, envArgs...)
	args = append(args, "--")
	args = append(args, command...)
	parsed, err := c.object(ctx, args...)
	if err != nil {
		return Opened{}, err
	}
	window, okWindow := parsed.OptionalString("window_id")
	blocks, okBlocks := parsed.Strings("block_ids")
	if !okWindow || !okBlocks {
		return Opened{}, errUnexpected
	}
	opened := Opened{Blocks: blocks}
	if window != nil {
		opened.Window = *window
	}
	return opened, nil
}

// RenameWindow names a window of a session.
func (c *Client) RenameWindow(ctx context.Context, session, window, title string) error {
	_, err := c.run(ctx, "window", "rename", "-s", session, window, title)
	return err
}

// NewEmptySession starts a session that runs nothing to speak of (`true`), for work that has to
// be done in a session before the first pane that matters is opened in it.
func (c *Client) NewEmptySession(ctx context.Context, label string) (session string, err error) {
	parsed, err := c.object(ctx, "session", "new", label, "--json", "--", "true")
	if err != nil {
		return "", err
	}
	session, ok := parsed.String("session_id")
	if _, okWindows := jsfmt.AsArray(parsed["initial_windows"]); !ok || !okWindows {
		return "", errUnexpected
	}
	return session, nil
}

// NewSession starts a session whose first window runs a command. It returns the session and
// the first pane of that window, "" if Rex named none. An empty cwd leaves the folder to Rex.
func (c *Client) NewSession(
	ctx context.Context, label, title, cwd string, envArgs, command []string,
) (session, block string, err error) {
	args := []string{"session", "new", label, "--window", title}
	args = append(args, cwdArgs(cwd)...)
	args = append(args, envArgs...)
	args = append(args, "--json", "--")
	args = append(args, command...)
	parsed, err := c.object(ctx, args...)
	if err != nil {
		return "", "", err
	}
	session, okSession := parsed.String("session_id")
	windows, okWindows := jsfmt.AsArray(parsed["initial_windows"])
	if !okSession || !okWindows {
		return "", "", errUnexpected
	}
	for index, raw := range windows {
		window, ok := jsfmt.AsObject(raw)
		blocks, okBlocks := window.Strings("block_ids")
		if !ok || !okBlocks {
			return "", "", errUnexpected
		}
		if index == 0 && len(blocks) > 0 {
			block = blocks[0]
		}
	}
	return session, block, nil
}

// KillSession ends a session.
func (c *Client) KillSession(ctx context.Context, session string) error {
	_, err := c.run(ctx, "session", "kill", session)
	return err
}

// RenameSession names a session.
func (c *Client) RenameSession(ctx context.Context, session, label string) error {
	_, err := c.run(ctx, "session", "rename", session, label)
	return err
}

// SendEscape presses Escape in a pane, which stops the turn of the chat in it.
func (c *Client) SendEscape(ctx context.Context, pane string) error {
	_, err := c.run(ctx, "send-key", "-s", pane, "-b", pane, "escape")
	return err
}

// Events streams every Rex event as JSON lines until the stream is closed or Rex stops.
func (c *Client) Events(ctx context.Context) (io.ReadCloser, error) {
	return c.Runner.Stream(ctx, []string{"events", "--all", "--json"})
}

// Event is a Rex event the chat acts on.
type Event struct {
	// Type is block_event or block_closed.
	Type string
	// Block is the pane the event is about.
	Block string
	// Name is the name of a block_event.
	Name string
	// Record is the status record a block_event carries, if any.
	Record *StatusRecord
}

// ParseEvent reads one line of Events. ok is false for a line that is not an event the chat
// acts on.
func ParseEvent(line []byte) (event Event, ok bool) {
	top, ok := jsfmt.AsObject(line)
	outer, okOuter := top.Object("payload")
	inner, okInner := outer.Object("event")
	kind, okKind := inner.String("type")
	payload, okPayload := inner.Object("payload")
	block, okBlock := payload.String("block_id")
	if !ok || !okOuter || !okInner || !okKind || !okPayload || !okBlock {
		return Event{}, false
	}
	switch kind {
	case "block_closed":
		return Event{Type: kind, Block: block}, true
	case "block_event":
		name, ok := payload.String("name")
		if !ok {
			return Event{}, false
		}
		event := Event{Type: kind, Block: block, Name: name}
		// A payload that does not fit, or a record that does not, reads as no record.
		if detail, ok := payload.Object("payload"); ok {
			if rawRecord, present := detail["record"]; present {
				if record, ok := statusRecord(rawRecord); ok {
					event.Record = &record
				}
			}
		}
		return event, true
	}
	return Event{}, false
}
