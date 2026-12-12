package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/workflowRuns.test.ts.

const workflowSession = "/home/me/.claude/projects/-w/d726584f"

const workflowLaunch = "Workflow launched in background. Task ID: wnnkokg1i\n" +
	"Summary: Count .ts files\n" +
	"Transcript dir: " + workflowSession + "/subagents/workflows/wf_ba7aaf07-423"

var workflowJournal = strings.Join([]string{
	`{"type":"launched"}`,
	`{"type":"started","key":"v2:a","agentId":"a1","label":"count:src/ui","phase":"Count"}`,
	`{"type":"started","key":"v2:b","agentId":"a2","label":"count:src/main","phase":"Count"}`,
	`{"type":"result","key":"v2:a","agentId":"a1","result":{"count":26}}`,
}, "\n")

const workflowState = `{"runId":"wf_ba7aaf07-423","status":"completed","workflowName":"count-ts-files",` +
	`"summary":"Count .ts files under src/ui and src/main in parallel","startTime":1000,"durationMs":5890,` +
	`"phases":[{"title":"Count","detail":"one agent per directory"}],"workflowProgress":[` +
	`{"type":"workflow_phase","index":1,"title":"Count"},` +
	`{"type":"workflow_agent","label":"count:src/ui","phaseTitle":"Count","state":"done","startedAt":1030,` +
	`"attempt":1,"lastToolName":"StructuredOutput","lastToolSummary":"src/ui","tokens":34123,"toolCalls":2,"durationMs":3357}]}`

func TestFindsALaunchedWorkflowsJournalAndStateFileFromTheWorkflowResult(t *testing.T) {
	files, ok := WorkflowRunFiles(workflowLaunch)
	equal(t, ok, true)
	equal(t, files, RunFiles{
		Journal: workflowSession + "/subagents/workflows/wf_ba7aaf07-423/journal.jsonl",
		State:   workflowSession + "/workflows/wf_ba7aaf07-423.json",
	})
	_, ok = WorkflowRunFiles("Workflow finished.")
	equal(t, ok, false)
	_, ok = WorkflowRunFiles("Transcript dir: /somewhere/else/wf_1")
	equal(t, ok, false)
}

func TestTheJournalGivesEachAgentsPhaseAndStateWhileTheRunGoesOn(t *testing.T) {
	var journal Journal
	journal.Read(workflowJournal, 2000)
	journal.Read(workflowJournal+"\nnot json", 9000)
	report := journal.Report(1500)
	equal(t, report.Status, protocol.WorkflowRunning)
	equal(t, report.Phases, []string{"Count"})
	equal(t, *report.StartedAt, 1500.0)
	sameJSON(t, report.Agents, `[
		{"label":"count:src/ui","phase":"Count","state":"done","startedAt":2000,"endedAt":2000,
		 "tokens":null,"toolCalls":null,"activity":null,"attempt":1},
		{"label":"count:src/main","phase":"Count","state":"working","startedAt":2000,"endedAt":null,
		 "tokens":null,"toolCalls":null,"activity":null,"attempt":1}]`)
}

func TestTheStateFileGivesTheFinishedRunsTimesTokensAndLastTool(t *testing.T) {
	sameJSON(t, WorkflowStateReport(workflowState), `{
		"status":"completed","name":"count-ts-files",
		"description":"Count .ts files under src/ui and src/main in parallel",
		"phases":["Count"],"startedAt":1000,"endedAt":6890,
		"agents":[{"label":"count:src/ui","phase":"Count","state":"done","startedAt":1030,"endedAt":4387,
			"tokens":34123,"toolCalls":2,"activity":"StructuredOutput: src/ui","attempt":1}]}`)
	equal(t, WorkflowStateReport("{"), (*protocol.WorkflowReport)(nil))
	// What zod refuses: no status, a null where a string may only be missing, phases that are
	// not titled.
	equal(t, WorkflowStateReport(`{"workflowName":"x"}`), (*protocol.WorkflowReport)(nil))
	equal(t, WorkflowStateReport(`{"status":"running","summary":null}`), (*protocol.WorkflowReport)(nil))
	equal(t, WorkflowStateReport(`{"status":"running","phases":[{}]}`), (*protocol.WorkflowReport)(nil))
	// A run that ended takes its open agents with it, and an entry that is no agent is left out.
	sameJSON(t, WorkflowStateReport(`{"status":"error","workflowProgress":[
		{"type":"workflow_agent","label":"a","state":"running","startedAt":5,"durationMs":7},
		{"type":"workflow_agent","label":7,"state":"done"}]}`), `{
		"status":"failed","name":null,"description":null,"phases":[],"startedAt":null,"endedAt":null,
		"agents":[{"label":"a","phase":null,"state":"failed","startedAt":5,"endedAt":null,
			"tokens":null,"toolCalls":null,"activity":null,"attempt":1}]}`)
}

func TestWatchesALaunchedWorkflowUntilItsStateFileSaysItEnded(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "subagents", "workflows", "wf_1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	clock := newFakeClock()
	var sent []protocol.MainMessage
	runs := NewWorkflowRuns(func(message protocol.MainMessage) { sent = append(sent, message) }, clock)
	launch := func(id string) protocol.MainMessage {
		text, _ := protocol.Marshal("Workflow launched in background.\nTranscript dir: " + dir)
		return protocol.MainUpdate{Update: protocol.MustSessionUpdate(`{"sessionUpdate":"tool_call_update","toolCallId":"` + id + `","status":"completed",` +
			`"content":[{"type":"content","content":{"type":"text","text":` + string(text) + `}}],"_meta":{"claudeCode":{"toolName":"Workflow"}}}`)}
	}
	last := func() protocol.MainWorkflowRun {
		t.Helper()
		if len(sent) == 0 {
			t.Fatal("nothing was sent")
		}
		return sent[len(sent)-1].(protocol.MainWorkflowRun)
	}

	runs.Observe(launch("wf"))
	equal(t, len(sent), 0)
	os.WriteFile(filepath.Join(dir, "journal.jsonl"), []byte(workflowJournal), 0o644)
	clock.Advance(1000)
	equal(t, last().ToolCallID, "wf")
	equal(t, last().Report.Status, protocol.WorkflowRunning)
	clock.Advance(3000)
	equal(t, len(sent), 1)
	os.WriteFile(filepath.Join(root, "workflows", "wf_1.json"), []byte(workflowState), 0o644)
	clock.Advance(1000)
	equal(t, last().Report.Status, protocol.WorkflowCompleted)
	equal(t, *last().Report.Name, "count-ts-files")
	clock.Advance(5000)
	equal(t, len(sent), 2)

	// A new session ends the watch on a run that is still going.
	os.Remove(filepath.Join(root, "workflows", "wf_1.json"))
	runs.Observe(launch("again"))
	equal(t, len(sent), 3)
	runs.Observe(protocol.MainConnecting{Agent: protocol.AgentIdentity{ID: "claude-acp", Name: "Claude"}})
	os.WriteFile(filepath.Join(root, "workflows", "wf_1.json"), []byte(workflowState), 0o644)
	clock.Advance(5000)
	equal(t, len(sent), 3)

	// Only Claude's Workflow tool is followed.
	runs.Observe(protocol.MainUpdate{Update: protocol.MustSessionUpdate(`{"sessionUpdate":"tool_call","toolCallId":"bash",` +
		`"rawOutput":"Transcript dir: ` + dir + `","_meta":{"claudeCode":{"toolName":"Bash"}}}`)})
	clock.Advance(2000)
	equal(t, len(sent), 3)
}
