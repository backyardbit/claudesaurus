package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// src/main/workflowRuns.ts: following the agents of a Claude workflow from its files on disk.
// Claude's Workflow tool runs its agents out of the chat's sight; all the chat hears is where
// the run keeps its transcripts. Beside them the run writes a journal as it goes and, in the
// session's folder, a state file with the whole picture.

const (
	workflowPoll   = time.Second
	workflowGiveUp = 6 * 60 * 60 * 1000
)

var transcriptDir = regexp.MustCompile(`(?m)Transcript dir: ([^\n\r\x{2028}\x{2029}]+)$`)

// RunFiles are the two files a workflow run is followed by.
type RunFiles struct {
	Journal string
	State   string
}

// journalAgent is what the journal has said of one agent so far.
type journalAgent struct {
	label string
	phase *string
	state protocol.WorkflowState
	at    int64
	end   *int64
}

// Journal is the agents a run's journal has named, in the order it named them.
type Journal struct {
	ids    []string
	agents map[string]journalAgent
}

var agentStates = map[string]protocol.WorkflowState{
	"start":     protocol.WorkflowWorking,
	"running":   protocol.WorkflowWorking,
	"done":      protocol.WorkflowDone,
	"completed": protocol.WorkflowDone,
	"failed":    protocol.WorkflowFailed,
	"error":     protocol.WorkflowFailed,
	"cancelled": protocol.WorkflowStoppedWork,
	"killed":    protocol.WorkflowStoppedWork,
	"stopped":   protocol.WorkflowStoppedWork,
}

var runStatuses = map[string]protocol.WorkflowStatus{
	"running":   protocol.WorkflowRunning,
	"completed": protocol.WorkflowCompleted,
	"failed":    protocol.WorkflowRunFailed,
	"error":     protocol.WorkflowRunFailed,
	"killed":    protocol.WorkflowStopped,
	"cancelled": protocol.WorkflowStopped,
	"stopped":   protocol.WorkflowStopped,
}

// WorkflowRunFiles finds a launched workflow's journal and state file in what the Workflow tool
// answered, and reports false when it names no transcript folder of a workflow.
func WorkflowRunFiles(text string) (RunFiles, bool) {
	match := transcriptDir.FindStringSubmatch(text)
	if match == nil {
		return RunFiles{}, false
	}
	dir := jsfmt.Trim(match[1])
	if dir == "" || filepath.Base(filepath.Dir(dir)) != "workflows" {
		return RunFiles{}, false
	}
	session := filepath.Dir(filepath.Dir(filepath.Dir(dir)))
	return RunFiles{
		Journal: filepath.Join(dir, "journal.jsonl"),
		State:   filepath.Join(session, "workflows", filepath.Base(dir)+".json"),
	}, true
}

var (
	failedEntry  = regexp.MustCompile(`(?i)fail|error`)
	stoppedEntry = regexp.MustCompile(`(?i)cancel|kill|stop`)
)

func journalState(kind string) protocol.WorkflowState {
	switch {
	case kind == "started":
		return protocol.WorkflowWorking
	case kind == "result":
		return protocol.WorkflowDone
	case failedEntry.MatchString(kind):
		return protocol.WorkflowFailed
	case stoppedEntry.MatchString(kind):
		return protocol.WorkflowStoppedWork
	}
	return protocol.WorkflowWorking
}

// record reads the members of a JSON object as zod does: a member that must be there, or one
// that may be missing but not null, each of one type. ok turns false at the first that is not.
type record struct {
	members map[string]json.RawMessage
	ok      bool
}

func readRecord(data []byte) record {
	var members map[string]json.RawMessage
	if !protocol.IsObject(data) || json.Unmarshal(data, &members) != nil {
		return record{}
	}
	return record{members: members, ok: true}
}

func (r *record) text(key string, required bool) *string {
	raw, present := r.members[key]
	if !present {
		r.ok = r.ok && !required
		return nil
	}
	text, isText := protocol.AsString(raw)
	if !isText {
		r.ok = false
		return nil
	}
	return &text
}

func (r *record) number(key string) *float64 {
	raw, present := r.members[key]
	if !present {
		return nil
	}
	number, isNumber := protocol.AsNumber(raw)
	if !isNumber {
		r.ok = false
		return nil
	}
	return &number
}

// Read takes in a journal, whole, as it stands at the time now: each line names an agent and
// what became of it. A line that is not such an entry is passed over. An agent's first state
// that is not "working" stays, and so do the times it was first seen and first seen ended.
func (j *Journal) Read(text string, now int64) {
	if j.agents == nil {
		j.agents = map[string]journalAgent{}
	}
	for _, line := range strings.Split(text, "\n") {
		if jsfmt.Trim(line) == "" {
			continue
		}
		entry := readRecord([]byte(line))
		kind := entry.text("type", true)
		id := entry.text("agentId", true)
		label := entry.text("label", false)
		phase := entry.text("phase", false)
		if !entry.ok {
			continue
		}
		before, known := j.agents[*id]
		state := journalState(*kind)
		agent := journalAgent{label: *id, phase: phase, state: state, at: now}
		if known {
			agent.label, agent.at, agent.end = before.label, before.at, before.end
			if phase == nil {
				agent.phase = before.phase
			}
			if before.state != protocol.WorkflowWorking {
				agent.state = before.state
			}
		} else {
			j.ids = append(j.ids, *id)
		}
		if label != nil {
			agent.label = *label
		}
		if agent.end == nil && state != protocol.WorkflowWorking {
			agent.end = &now
		}
		j.agents[*id] = agent
	}
}

// Len is the number of agents the journal has named.
func (j *Journal) Len() int { return len(j.ids) }

// Report is the run as its journal tells it while it goes on: who is at work in which phase, and
// who has ended. startedAt is when the chat first saw the run.
func (j *Journal) Report(startedAt int64) protocol.WorkflowReport {
	report := protocol.WorkflowReport{
		Status:    protocol.WorkflowRunning,
		Phases:    []string{},
		StartedAt: protocol.Ptr(float64(startedAt)),
		Agents:    []protocol.WorkflowAgentReport{},
	}
	seen := map[string]bool{}
	for _, id := range j.ids {
		agent := j.agents[id]
		if agent.phase != nil && *agent.phase != "" && !seen[*agent.phase] {
			seen[*agent.phase] = true
			report.Phases = append(report.Phases, *agent.phase)
		}
		entry := protocol.WorkflowAgentReport{
			Label:     agent.label,
			Phase:     agent.phase,
			State:     agent.state,
			StartedAt: protocol.Ptr(float64(agent.at)),
			Attempt:   1,
		}
		if agent.end != nil {
			entry.EndedAt = protocol.Ptr(float64(*agent.end))
		}
		report.Agents = append(report.Agents, entry)
	}
	return report
}

// WorkflowStateReport reads a run's state file, which has its name, its phases and each agent's
// times, tokens and last tool. It is nil for a file that is not one.
func WorkflowStateReport(text string) *protocol.WorkflowReport {
	if !json.Valid([]byte(text)) {
		return nil
	}
	file := readRecord([]byte(text))
	rawStatus := file.text("status", true)
	name := file.text("workflowName", false)
	summary := file.text("summary", false)
	startTime := file.number("startTime")
	duration := file.number("durationMs")
	phases := []string{}
	if raw, present := file.members["phases"]; present {
		items, isList := protocol.AsArray(raw)
		file.ok = file.ok && isList
		for _, item := range items {
			phase := readRecord(item)
			title := phase.text("title", true)
			if !phase.ok {
				file.ok = false
				break
			}
			phases = append(phases, *title)
		}
	}
	var progress []json.RawMessage
	if raw, present := file.members["workflowProgress"]; present {
		items, isList := protocol.AsArray(raw)
		file.ok = file.ok && isList
		progress = items
	}
	if !file.ok {
		return nil
	}

	status, known := runStatuses[*rawStatus]
	if !known {
		status = protocol.WorkflowRunning
	}
	finished := status != protocol.WorkflowRunning
	agents := []protocol.WorkflowAgentReport{}
	for _, item := range progress {
		entry := readRecord(item)
		kind := entry.text("type", true)
		label := entry.text("label", true)
		phase := entry.text("phaseTitle", false)
		rawState := entry.text("state", true)
		startedAt := entry.number("startedAt")
		lasted := entry.number("durationMs")
		tokens := entry.number("tokens")
		toolCalls := entry.number("toolCalls")
		attempt := entry.number("attempt")
		tool := entry.text("lastToolName", false)
		toolSummary := entry.text("lastToolSummary", false)
		if !entry.ok || *kind != "workflow_agent" {
			continue
		}
		state, known := agentStates[*rawState]
		if !known {
			state = protocol.WorkflowWorking
		}
		agent := protocol.WorkflowAgentReport{
			Label: *label, Phase: phase, State: state, StartedAt: startedAt,
			Tokens: tokens, ToolCalls: toolCalls, Attempt: 1,
		}
		if tool != nil && *tool != "" {
			activity := *tool
			if toolSummary != nil && *toolSummary != "" {
				activity += ": " + *toolSummary
			}
			agent.Activity = &activity
		}
		if startedAt != nil && lasted != nil && state != protocol.WorkflowWorking {
			agent.EndedAt = protocol.Ptr(*startedAt + *lasted)
		}
		if finished && state == protocol.WorkflowWorking {
			// The run is over, so an agent it never closed is over with it.
			agent.State = protocol.WorkflowDone
			if status == protocol.WorkflowRunFailed {
				agent.State = protocol.WorkflowFailed
			}
		}
		if attempt != nil {
			agent.Attempt = *attempt
		}
		agents = append(agents, agent)
	}
	report := &protocol.WorkflowReport{
		Status:      status,
		Name:        name,
		Description: summary,
		Phases:      phases,
		StartedAt:   startTime,
		Agents:      agents,
	}
	if finished && startTime != nil && duration != nil {
		report.EndedAt = protocol.Ptr(*startTime + *duration)
	}
	return report
}

// workflowText is what a Workflow tool call has shown so far, and false for any other update.
func workflowText(update protocol.SessionUpdate) (text string, ok bool) {
	if !update.IsToolCall() {
		return "", false
	}
	if name := protocol.ParseClaudeCodeMeta(update.Meta).ToolName; name == nil || *name != "Workflow" {
		return "", false
	}
	texts := update.ContentTexts()
	output := ""
	if len(update.RawOutput) > 0 && !protocol.IsNull(update.RawOutput) {
		if parsed := protocol.ParseToolOutput(update.RawOutput); parsed != nil {
			output = *parsed
		}
	}
	return strings.Join(append(texts, output), "\n"), true
}

type workflowRun struct {
	files     RunFiles
	journal   Journal
	startedAt int64
	sent      string
	timer     Timer
}

// WorkflowRuns watches the messages on their way to the page for Claude workflows that were
// launched, and follows each from its files on disk: once a second it reads them and, when
// what they say has changed, sends the page a workflowRun for the tool call. A run is followed
// until its state file says it ended, the session changes, or six hours have passed.
//
// Like the TypeScript it ports it is written for one thread. Hold one lock around every call
// into it, and give it a SerialClock of that lock so its timers take the same lock.
type WorkflowRuns struct {
	emit  func(message protocol.MainMessage)
	clock Clock
	ids   []string
	runs  map[string]*workflowRun
}

// NewWorkflowRuns makes the watcher of one chat. A nil clock is the real one.
func NewWorkflowRuns(emit func(message protocol.MainMessage), clock Clock) *WorkflowRuns {
	if clock == nil {
		clock = SystemClock()
	}
	return &WorkflowRuns{emit: emit, clock: clock, runs: map[string]*workflowRun{}}
}

func (w *WorkflowRuns) stop(toolCallID string) {
	if run := w.runs[toolCallID]; run != nil && run.timer != nil {
		run.timer.Stop()
	}
	delete(w.runs, toolCallID)
	for i, id := range w.ids {
		if id == toolCallID {
			w.ids = append(w.ids[:i:i], w.ids[i+1:]...)
			break
		}
	}
}

func readOrNil(file string) *string {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	text := string(data)
	return &text
}

func (w *WorkflowRuns) poll(toolCallID string) {
	run := w.runs[toolCallID]
	if run == nil {
		return
	}
	now := w.clock.NowMs()
	var final *protocol.WorkflowReport
	if state := readOrNil(run.files.State); state != nil {
		final = WorkflowStateReport(*state)
	}
	if journal := readOrNil(run.files.Journal); journal != nil {
		run.journal.Read(*journal, now)
	}
	report := final
	if report == nil && run.journal.Len() > 0 {
		fromJournal := run.journal.Report(run.startedAt)
		report = &fromJournal
	}
	if report != nil {
		if text, err := protocol.Marshal(*report); err == nil && string(text) != run.sent {
			run.sent = string(text)
			w.emit(protocol.MainWorkflowRun{ToolCallID: toolCallID, Report: *report})
		}
	}
	if final != nil && final.Status != protocol.WorkflowRunning || now-run.startedAt > workflowGiveUp {
		w.stop(toolCallID)
		return
	}
	if w.runs[toolCallID] == run {
		run.timer = w.clock.AfterFunc(workflowPoll, func() { w.poll(toolCallID) })
	}
}

// Observe takes a message on its way to the page.
func (w *WorkflowRuns) Observe(message protocol.MainMessage) {
	switch message := message.(type) {
	case protocol.MainConnecting, protocol.MainSession:
		w.Dispose()
	case protocol.MainUpdate:
		text, ok := workflowText(message.Update)
		id := message.Update.ToolCallID
		if !ok || w.runs[id] != nil {
			return
		}
		files, ok := WorkflowRunFiles(text)
		if !ok {
			return
		}
		w.ids = append(w.ids, id)
		w.runs[id] = &workflowRun{files: files, startedAt: w.clock.NowMs()}
		w.poll(id)
	}
}

// Dispose stops following every run.
func (w *WorkflowRuns) Dispose() {
	for _, id := range append([]string(nil), w.ids...) {
		w.stop(id)
	}
}
