package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

const (
	outputLimit     = 8000
	updateLines     = 40
	selfWakeGrace   = 10 * time.Second
	selfTurnQuiet   = 120 * time.Second
	endsByTerminal  = "terminal"
	endsByStatus    = "status"
	endsByTask      = "task"
	terminalNone    = "none"
	terminalOpen    = "open"
	terminalExited  = "exited"
	statusCompleted = "completed"
)

// startsWork are the updates that show an agent working.
var startsWork = map[string]bool{"agent_message_chunk": true, "agent_thought_chunk": true, "tool_call": true}

// BackgroundCall is a tool call the chat is watching: a command that may be left running after
// its turn.
type BackgroundCall struct {
	ID          string
	Kind        *string
	Command     *string
	Description *string
	// TaskID is the agent's own id for the command once it runs in the background.
	TaskID *string
	// Output is the end of what the command printed.
	Output   string
	Status   string
	Terminal string
	ExitCode *int
	// StartedAt and EndedAt are in milliseconds since 1970.
	StartedAt int64
	// EndsBy says what ends the command once it is in the background: its terminal exiting, its
	// tool call settling, or the agent's own task notification. It is "" for a call that is not
	// (yet) a background command.
	EndsBy string
	// WakesAgent is set when the agent hears of the command's end by itself.
	WakesAgent bool
	EndedAt    *int64
	// Awaited is set when the agent asked to be woken when the command ends.
	Awaited bool
}

func tail(text string) string { return utf16Tail(text, outputLimit) }

func isSettled(status string) bool { return status == statusCompleted || status == "failed" }

func (c BackgroundCall) isTracked() bool { return c.EndsBy != "" }

func (c BackgroundCall) isRunningCommand() bool {
	return c.EndsBy == "" && !isSettled(c.Status) && (c.Terminal == terminalOpen || (c.Kind != nil && *c.Kind == "execute"))
}

// BackgroundInfo is a background command as the page shows it.
func BackgroundInfo(c BackgroundCall) protocol.BackgroundCommand {
	return protocol.BackgroundCommand{
		ID:          c.ID,
		Command:     c.Command,
		Description: c.Description,
		StartedAt:   c.StartedAt,
		EndedAt:     c.EndedAt,
		ExitCode:    c.ExitCode,
		Awaited:     c.Awaited,
	}
}

// BackgroundLabel names a command: by its description, or by the first line of the command.
func BackgroundLabel(command, description *string) string {
	if description != nil {
		return *description
	}
	if command != nil {
		first, _, _ := strings.Cut(*command, "\n")
		return first
	}
	return "Background command"
}

func (c BackgroundCall) label() string { return BackgroundLabel(c.Command, c.Description) }

// name is the id the agent knows the command by.
func (c BackgroundCall) name() string {
	if c.TaskID != nil {
		return *c.TaskID
	}
	return c.ID
}

func blankCall(id string, now int64) BackgroundCall {
	return BackgroundCall{ID: id, Status: "pending", Terminal: terminalNone, StartedAt: now}
}

// wholeNumber reads a JSON number as an exit code.
func wholeNumber(number float64) *int {
	code := int(math.Trunc(number))
	return &code
}

// exitCodeOf reads the exit code of a tool call's rawOutput, under either of the names agents
// give it.
func exitCodeOf(rawOutput json.RawMessage) *int {
	for _, key := range []string{"exit_code", "exitCode"} {
		if number, ok := protocol.AsNumber(protocol.Field(rawOutput, key)); ok {
			return wholeNumber(number)
		}
	}
	return nil
}

func mergeCall(call BackgroundCall, update protocol.SessionUpdate) BackgroundCall {
	meta := protocol.ParseTerminalMeta(update.Meta)
	if texts := update.ContentTexts(); len(texts) > 0 {
		call.Output = tail(strings.Join(texts, "\n"))
	}
	printed := meta.Output
	if printed == nil {
		printed = meta.OutputDelta
	}
	if printed != nil {
		call.Output = tail(call.Output + *printed)
	}
	if (meta.Info || printed != nil) && call.Terminal == terminalNone {
		call.Terminal = terminalOpen
	}
	if meta.Exit != nil {
		call.Terminal = terminalExited
		if meta.Exit.ExitCode != nil {
			call.ExitCode = wholeNumber(*meta.Exit.ExitCode)
		}
	}
	if update.Kind != nil {
		call.Kind = update.Kind
	}
	if update.RawInput != nil {
		input := protocol.ParseToolInput(update.RawInput)
		if input.Command != nil {
			call.Command = input.Command
		}
		if input.Description != nil {
			call.Description = input.Description
		}
	}
	response := protocol.Field(protocol.Field(update.Meta, "claudeCode"), "toolResponse")
	if taskID := protocol.OptionalString(protocol.Field(response, "backgroundTaskId")); taskID != nil {
		call.TaskID = taskID
	}
	if call.ExitCode == nil {
		call.ExitCode = exitCodeOf(update.RawOutput)
	}
	if update.Status != nil {
		call.Status = *update.Status
	}
	return call
}

func (c BackgroundCall) hasEnded() bool {
	switch c.EndsBy {
	case endsByTerminal:
		return c.Terminal == terminalExited
	case endsByStatus:
		return isSettled(c.Status) || c.Terminal == terminalExited
	}
	return false
}

// lastLines is text.split("\n").slice(-count).join("\n").
func lastLines(text string, count int) string {
	lines := strings.Split(text, "\n")
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return strings.Join(lines, "\n")
}

// backgroundUpdate is the message that tells an agent its background commands have ended.
func backgroundUpdate(commands []BackgroundCall) string {
	parts := make([]string, len(commands))
	for i, c := range commands {
		ended := "finished"
		if c.ExitCode != nil {
			ended = fmt.Sprintf("exited with code %d", *c.ExitCode)
		}
		head := fmt.Sprintf(`Command "%s" (%s) %s.`, c.label(), c.name(), ended)
		if out := lastLines(jsTrimEnd(c.Output), updateLines); out != "" {
			parts[i] = head + " The end of its output:\n\n" + out
		} else {
			parts[i] = head + " It printed nothing."
		}
	}
	return protocol.BackgroundTag + "\n" + strings.Join(parts, "\n\n---\n\n") + "\n</background-update>"
}

// callList is the calls in the order they were first seen, as a JavaScript Map keeps them.
type callList struct {
	ids   []string
	calls map[string]BackgroundCall
}

func (l *callList) get(id string) (BackgroundCall, bool) {
	call, ok := l.calls[id]
	return call, ok
}

func (l *callList) set(call BackgroundCall) {
	if _, ok := l.calls[call.ID]; !ok {
		l.ids = append(l.ids, call.ID)
	}
	l.calls[call.ID] = call
}

func (l *callList) delete(id string) {
	if _, ok := l.calls[id]; !ok {
		return
	}
	delete(l.calls, id)
	for i, known := range l.ids {
		if known == id {
			l.ids = append(l.ids[:i:i], l.ids[i+1:]...)
			return
		}
	}
}

func (l *callList) clear() { l.ids, l.calls = nil, map[string]BackgroundCall{} }

func (l *callList) values() []BackgroundCall {
	values := make([]BackgroundCall, 0, len(l.ids))
	for _, id := range l.ids {
		values = append(values, l.calls[id])
	}
	return values
}

// BackgroundOptions are how BackgroundWork reaches the rest of the chat.
type BackgroundOptions struct {
	// Emit sends a message to the page: the list of background commands, and the start and end
	// of a turn the agent started by itself. Such a message may be shown straight back to
	// Observe.
	Emit func(message protocol.MainMessage)
	// Wake sends the agent a message saying its command has ended.
	Wake func(text string)
	// HoldChanged is called when what Held returns may have changed.
	HoldChanged func()
	// Clock is the clock; nil is the real one.
	Clock Clock
}

// BackgroundWork watches the messages on their way to the page for commands an agent left
// running in the background, lists them, and sees to it that an agent that asked to be woken
// when one ends is: by its own notification where it has one, by a message from the chat where
// it has not. It also notices a turn the agent starts by itself, which no prompt of the chat's
// began, and gives it a start and an end.
//
// Like the TypeScript it ports it is written for one thread. Hold one lock around every call
// into it, and give it a SerialClock of that lock (see SerialClock) so its timers take the same
// lock.
type BackgroundWork struct {
	options BackgroundOptions
	clock   Clock

	calls             callList
	sessionID         string
	replaying         bool
	promptRunning     bool
	selfTurn          bool
	hasSelfTurn       bool
	selfTurnStartedAt int64
	quietTimer        Timer
	pendingWakes      map[string]Timer
	sent              string
}

// NewBackgroundWork makes the watcher of one chat.
func NewBackgroundWork(options BackgroundOptions) *BackgroundWork {
	clock := options.Clock
	if clock == nil {
		clock = SystemClock()
	}
	work := &BackgroundWork{options: options, clock: clock, pendingWakes: map[string]Timer{}}
	work.calls.clear()
	return work
}

// List is the background commands, running and ended, in the order they were first seen.
func (w *BackgroundWork) List() []BackgroundCall {
	list := []BackgroundCall{}
	for _, call := range w.calls.values() {
		if call.isTracked() {
			list = append(list, call)
		}
	}
	return list
}

// Candidates are the commands an agent could ask to wait on: the background commands still
// running, and the commands still running in its turn.
func (w *BackgroundWork) Candidates() []BackgroundCall {
	candidates := []BackgroundCall{}
	for _, call := range w.calls.values() {
		if (call.isTracked() && call.EndedAt == nil) || call.isRunningCommand() {
			candidates = append(candidates, call)
		}
	}
	return candidates
}

func (w *BackgroundWork) store(next BackgroundCall, now int64) BackgroundCall {
	if next.EndsBy != "" && next.EndedAt == nil && next.hasEnded() {
		next.EndedAt = &now
	}
	if next.EndsBy == "" && isSettled(next.Status) && next.Terminal != terminalOpen {
		w.calls.delete(next.ID)
	} else {
		w.calls.set(next)
	}
	return next
}

func (w *BackgroundWork) sendList() {
	commands := []protocol.BackgroundCommand{}
	for _, call := range w.List() {
		commands = append(commands, BackgroundInfo(call))
	}
	if text, err := protocol.Marshal(commands); err == nil && string(text) != w.sent {
		w.sent = string(text)
		w.options.Emit(protocol.MainBackground{Commands: commands})
	}
	w.options.HoldChanged()
}

func (w *BackgroundWork) clearQuiet() {
	if w.quietTimer != nil {
		w.quietTimer.Stop()
	}
	w.quietTimer = nil
}

func (w *BackgroundWork) clearWake(id string) {
	if timer, ok := w.pendingWakes[id]; ok {
		timer.Stop()
	}
	delete(w.pendingWakes, id)
}

func (w *BackgroundWork) clearAll() {
	for id := range w.pendingWakes {
		w.clearWake(id)
	}
	w.clearQuiet()
}

func (w *BackgroundWork) endSelfTurn(stopReason protocol.StopReason) {
	if !w.selfTurn {
		return
	}
	w.selfTurn = false
	w.clearQuiet()
	if w.sessionID != "" {
		w.options.Emit(protocol.MainTurnEnded{SessionID: w.sessionID, StopReason: stopReason})
	}
}

// keepSelfTurn ends a turn the agent started by itself once it has been quiet for two minutes:
// most agents do not say when such a turn is over.
func (w *BackgroundWork) keepSelfTurn() {
	w.clearQuiet()
	w.quietTimer = w.clock.AfterFunc(selfTurnQuiet, func() { w.endSelfTurn(protocol.StopEndTurn) })
}

// ended sees to it that the agent hears of the end of a command it asked to wait on. An agent
// that hears of it by itself is given ten seconds to show that it has, by working.
func (w *BackgroundWork) ended(command BackgroundCall) {
	if !command.Awaited {
		return
	}
	grace := time.Duration(0)
	if command.WakesAgent {
		grace = selfWakeGrace
	}
	w.pendingWakes[command.ID] = w.clock.AfterFunc(grace, func() {
		delete(w.pendingWakes, command.ID)
		endedAt := int64(0)
		if command.EndedAt != nil {
			endedAt = *command.EndedAt
		}
		informed := command.WakesAgent && ((w.hasSelfTurn && w.selfTurnStartedAt >= endedAt) || w.promptRunning || w.selfTurn)
		if !informed {
			w.options.Wake(backgroundUpdate([]BackgroundCall{command}))
		}
		w.options.HoldChanged()
	})
}

// Mark sets whether the agent is waiting on the commands it names: by tool call id, by the
// agent's task id, by an id the command printed, or by the command line itself. It returns the
// commands matched and the names that matched nothing.
func (w *BackgroundWork) Mark(ids []string, awaited bool) (matched []BackgroundCall, unmatched []string) {
	matched, unmatched = []BackgroundCall{}, []string{}
	found := []BackgroundCall{}
	for _, call := range w.calls.values() {
		if call.isTracked() {
			found = append(found, call)
		} else if call.isRunningCommand() {
			call.EndsBy = endsByStatus
			found = append(found, call)
		}
	}
	for _, id := range ids {
		named := false
		for _, command := range found {
			if command.ID != id && !(command.TaskID != nil && *command.TaskID == id) && !strings.Contains(command.Output, id) &&
				!(command.Command != nil && jsfmt.Trim(*command.Command) == jsfmt.Trim(id)) {
				continue
			}
			named = true
			if command.EndedAt == nil {
				command.Awaited = awaited
			}
			w.calls.set(command)
			matched = append(matched, command)
		}
		if !named {
			unmatched = append(unmatched, id)
		}
	}
	w.sendList()
	return matched, unmatched
}

// Observe takes a message on its way to the page.
func (w *BackgroundWork) Observe(message protocol.MainMessage) {
	now := w.clock.NowMs()
	switch m := message.(type) {
	case protocol.MainConnecting:
		w.reset("", false)
	case protocol.MainSession:
		w.reset(m.Session.SessionID, m.Session.LoadingHistory)
	case protocol.MainHistoryLoaded:
		w.replaying = false
	case protocol.MainTurnStarted:
		if !w.selfTurn {
			w.promptRunning = true
		}
	case protocol.MainTurnEnded:
		if !w.promptRunning {
			return
		}
		w.promptRunning = false
		changed := false
		for _, call := range w.calls.values() {
			if !call.isRunningCommand() {
				continue
			}
			call.EndsBy, call.WakesAgent = endsByStatus, false
			w.store(call, now)
			changed = true
		}
		if changed {
			w.sendList()
		}
	case protocol.MainError:
		if !m.Fatal {
			break
		}
		w.clearAll()
		for _, call := range w.List() {
			if call.EndedAt == nil {
				call.EndedAt = &now
				w.calls.set(call)
			}
		}
		w.endSelfTurn(protocol.StopCancelled)
		w.sendList()
	case protocol.MainUpdate:
		w.observeUpdate(m.Update, now)
	case protocol.MainBackgroundTask:
		call, ok := w.calls.get(m.ToolCallID)
		if !ok {
			call = blankCall(m.ToolCallID, now)
		}
		call.TaskID = &m.TaskID
		if call.Command == nil {
			call.Command = m.Command
		}
		call.EndsBy, call.WakesAgent = endsByTask, true
		w.store(call, now)
		w.sendList()
	case protocol.MainBackgroundTaskEnded:
		for _, call := range w.calls.values() {
			if call.TaskID == nil || *call.TaskID != m.TaskID {
				continue
			}
			if call.EndedAt != nil {
				break
			}
			if m.Output != nil {
				call.Output = tail(*m.Output)
			}
			call.ExitCode, call.EndedAt = m.ExitCode, &now
			stored := w.store(call, now)
			if stored.isTracked() {
				w.ended(stored)
				w.sendList()
			}
			break
		}
	case protocol.MainSelfTurnEnded:
		w.endSelfTurn(protocol.StopEndTurn)
	}
}

func (w *BackgroundWork) reset(sessionID string, replaying bool) {
	w.clearAll()
	w.calls.clear()
	w.selfTurn = false
	w.promptRunning = false
	w.sessionID = sessionID
	w.replaying = replaying
	w.sendList()
}

func (w *BackgroundWork) observeUpdate(update protocol.SessionUpdate, now int64) {
	if w.selfTurn {
		w.keepSelfTurn()
		if _, hasCost := update.CostAmount(); update.SessionUpdate == "usage_update" && hasCost {
			w.endSelfTurn(protocol.StopEndTurn)
		}
	} else if startsWork[update.SessionUpdate] && !w.promptRunning && !w.replaying && w.sessionID != "" {
		w.selfTurn = true
		w.hasSelfTurn, w.selfTurnStartedAt = true, now
		for _, call := range w.List() {
			if call.WakesAgent {
				w.clearWake(call.ID)
			}
		}
		w.options.Emit(protocol.MainTurnStarted{SessionID: w.sessionID})
		w.options.HoldChanged()
		w.keepSelfTurn()
	}
	if !update.IsToolCall() {
		return
	}
	before, known := w.calls.get(update.ToolCallID)
	if !known {
		before = blankCall(update.ToolCallID, now)
	}
	call := mergeCall(before, update)
	if call.EndsBy == "" && call.Status == statusCompleted && call.Terminal == terminalOpen {
		call.EndsBy, call.WakesAgent = endsByTerminal, call.TaskID != nil
	}
	stored := w.store(call, now)
	if !stored.isTracked() {
		return
	}
	if known && before.EndedAt == nil && stored.EndedAt != nil {
		w.ended(stored)
	}
	w.sendList()
}

// PromptStarting is for the chat about to send a prompt: a turn the agent started by itself
// gives way to it.
func (w *BackgroundWork) PromptStarting() {
	if !w.selfTurn {
		return
	}
	w.selfTurn = false
	w.clearQuiet()
}

// Cancel ends a turn the agent started by itself, as stopped by the user.
func (w *BackgroundWork) Cancel() { w.endSelfTurn(protocol.StopCancelled) }

// InSelfTurn reports whether the agent is in a turn it started by itself.
func (w *BackgroundWork) InSelfTurn() bool { return w.selfTurn }

func labels(commands []BackgroundCall) string {
	names := make([]string, len(commands))
	for i, command := range commands {
		names[i] = command.label()
	}
	return strings.Join(names, ", ")
}

// WaitFor marks the commands an agent names as waited on, or no longer, and answers the agent
// in words: what it is now waiting on, what had already finished, and what matched nothing,
// with the commands it could have meant.
func (w *BackgroundWork) WaitFor(ids []string, waiting bool) string {
	matched, unmatched := w.Mark(ids, waiting)
	waited, finished := []BackgroundCall{}, []BackgroundCall{}
	for _, command := range matched {
		if command.EndedAt == nil {
			waited = append(waited, command)
		} else {
			finished = append(finished, command)
		}
	}
	parts := []string{}
	if len(waited) > 0 {
		if waiting {
			parts = append(parts, "Waiting on "+labels(waited)+". You will be woken when each exits; do not sleep or poll.")
		} else {
			parts = append(parts, "No longer waiting on "+labels(waited)+".")
		}
	}
	if len(finished) > 0 {
		parts = append(parts, "Already finished: "+labels(finished)+". Read their output now.")
	}
	if len(unmatched) > 0 {
		known := []string{}
		for _, c := range w.Candidates() {
			command := c.label()
			if c.Command != nil {
				command = *c.Command
			}
			known = append(known, "- "+c.name()+": "+command)
		}
		names := strings.Join(unmatched, ", ")
		if len(known) > 0 {
			parts = append(parts, "No running command matches "+names+". Call this again with the command line exactly as you ran it, or with one of these ids:\n"+strings.Join(known, "\n"))
		} else {
			parts = append(parts, "No running command matches "+names+", and none is running.")
		}
	}
	return strings.Join(parts, "\n\n")
}

// Held says what the agent is waiting on, as "Waiting on …", while a command it asked to wait on
// is running or its end has yet to reach the agent. It is nil when there is nothing.
func (w *BackgroundWork) Held() *string {
	for _, c := range w.List() {
		if _, waking := w.pendingWakes[c.ID]; c.Awaited && (c.EndedAt == nil || waking) {
			label := "Waiting on " + c.label()
			return &label
		}
	}
	return nil
}

// Dispose calls off every timer.
func (w *BackgroundWork) Dispose() { w.clearAll() }

// GrokNotification is one of Grok's own notifications about a background task or a turn.
type GrokNotification struct {
	SessionID string
	// Update is "task_backgrounded", "task_completed" or "turn_completed".
	Update     string
	ToolCallID string
	TaskID     string
	Command    *string
	ExitCode   *int
	Output     *string
	PromptID   string
}

var grokMethods = map[string]bool{"x.ai/task_backgrounded": true, "x.ai/task_completed": true, "x.ai/session_notification": true}

// nullish reads a field that may be missing or null. It reports false when the field is there
// and is something else that read does not take.
func nullish[T any](raw json.RawMessage, read func([]byte) (T, bool)) (*T, bool) {
	if protocol.IsNull(raw) {
		return nil, true
	}
	value, ok := read(raw)
	if !ok {
		return nil, false
	}
	return &value, true
}

// ParseGrokNotification reads a notification as one of Grok's, and reports false for any other
// method and for params that are not exactly as Grok sends them.
func ParseGrokNotification(method string, params json.RawMessage) (GrokNotification, bool) {
	var note GrokNotification
	if !grokMethods[strings.TrimPrefix(method, "_")] {
		return note, false
	}
	sessionID, ok := protocol.AsString(protocol.Field(params, "sessionId"))
	update := protocol.Field(params, "update")
	kind, okKind := protocol.AsString(protocol.Field(update, "sessionUpdate"))
	if !ok || !okKind {
		return note, false
	}
	note.SessionID, note.Update = sessionID, kind
	text := func(from json.RawMessage, key string) (string, bool) {
		return protocol.AsString(protocol.Field(from, key))
	}
	switch kind {
	case "task_backgrounded":
		var okCall, okTask, okCommand bool
		note.ToolCallID, okCall = text(update, "tool_call_id")
		note.TaskID, okTask = text(update, "task_id")
		note.Command, okCommand = nullish(protocol.Field(update, "command"), protocol.AsString)
		return note, okCall && okTask && okCommand
	case "task_completed":
		snapshot := protocol.Field(update, "task_snapshot")
		var okTask bool
		note.TaskID, okTask = text(snapshot, "task_id")
		code, okCode := nullish(protocol.Field(snapshot, "exit_code"), protocol.AsNumber)
		if code != nil {
			note.ExitCode = wholeNumber(*code)
		}
		var okOutput bool
		note.Output, okOutput = nullish(protocol.Field(snapshot, "output"), protocol.AsString)
		return note, okTask && okCode && okOutput
	case "turn_completed":
		var okPrompt bool
		note.PromptID, okPrompt = text(update, "prompt_id")
		return note, okPrompt
	}
	return note, false
}

// GrokMessage turns one of Grok's notifications into the message it means for the session, or
// nil when it is about another session or means nothing here.
func GrokMessage(note GrokNotification, sessionID string) protocol.MainMessage {
	if sessionID == "" || note.SessionID != sessionID {
		return nil
	}
	switch note.Update {
	case "task_backgrounded":
		return protocol.MainBackgroundTask{ToolCallID: note.ToolCallID, TaskID: note.TaskID, Command: note.Command}
	case "task_completed":
		return protocol.MainBackgroundTaskEnded{TaskID: note.TaskID, ExitCode: note.ExitCode, Output: note.Output}
	case "turn_completed":
		if strings.HasPrefix(note.PromptID, "task-completed-") {
			return protocol.MainSelfTurnEnded{}
		}
	}
	return nil
}
