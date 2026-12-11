import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, expect, test, vi } from "vitest";
import type { MainMessage } from "../shared/protocol";
import {
  createWorkflowRuns,
  journalReport,
  readJournal,
  runFiles,
  stateReport,
} from "./workflowRuns";

const SESSION = "/home/me/.claude/projects/-w/d726584f";
const LAUNCH = `Workflow launched in background. Task ID: wnnkokg1i
Summary: Count .ts files
Transcript dir: ${SESSION}/subagents/workflows/wf_ba7aaf07-423`;

const JOURNAL = [
  { type: "launched" },
  { type: "started", key: "v2:a", agentId: "a1", label: "count:src/ui", phase: "Count" },
  { type: "started", key: "v2:b", agentId: "a2", label: "count:src/main", phase: "Count" },
  { type: "result", key: "v2:a", agentId: "a1", result: { count: 26 } },
]
  .map((e) => JSON.stringify(e))
  .join("\n");

const STATE = JSON.stringify({
  runId: "wf_ba7aaf07-423",
  status: "completed",
  workflowName: "count-ts-files",
  summary: "Count .ts files under src/ui and src/main in parallel",
  startTime: 1000,
  durationMs: 5890,
  phases: [{ title: "Count", detail: "one agent per directory" }],
  workflowProgress: [
    { type: "workflow_phase", index: 1, title: "Count" },
    {
      type: "workflow_agent",
      label: "count:src/ui",
      phaseTitle: "Count",
      state: "done",
      startedAt: 1030,
      attempt: 1,
      lastToolName: "StructuredOutput",
      lastToolSummary: "src/ui",
      tokens: 34123,
      toolCalls: 2,
      durationMs: 3357,
    },
  ],
});

afterEach(() => {
  vi.useRealTimers();
});

test("finds a launched workflow's journal and state file from the Workflow result", () => {
  expect(runFiles(LAUNCH)).toEqual({
    journal: `${SESSION}/subagents/workflows/wf_ba7aaf07-423/journal.jsonl`,
    state: `${SESSION}/workflows/wf_ba7aaf07-423.json`,
  });
  expect(runFiles("Workflow finished.")).toBeNull();
});

test("the journal gives each agent's phase and state while the run goes on", () => {
  const seen = new Map();
  readJournal(JOURNAL, seen, 2000);
  readJournal(`${JOURNAL}\nnot json`, seen, 9000);
  const report = journalReport(seen, 1500);
  expect(report).toMatchObject({ status: "running", phases: ["Count"], startedAt: 1500 });
  expect(report.agents).toEqual([
    expect.objectContaining({
      label: "count:src/ui",
      state: "done",
      startedAt: 2000,
      endedAt: 2000,
    }),
    expect.objectContaining({ label: "count:src/main", state: "working", endedAt: null }),
  ]);
});

test("the state file gives the finished run's times, tokens and last tool", () => {
  expect(stateReport(STATE)).toEqual({
    status: "completed",
    name: "count-ts-files",
    description: "Count .ts files under src/ui and src/main in parallel",
    phases: ["Count"],
    startedAt: 1000,
    endedAt: 6890,
    agents: [
      {
        label: "count:src/ui",
        phase: "Count",
        state: "done",
        startedAt: 1030,
        endedAt: 4387,
        tokens: 34123,
        toolCalls: 2,
        activity: "StructuredOutput: src/ui",
        attempt: 1,
      },
    ],
  });
  expect(stateReport("{")).toBeNull();
});

test("watches a launched workflow until its state file says it ended", () => {
  vi.useFakeTimers();
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "workflow-runs-"));
  const dir = path.join(root, "subagents", "workflows", "wf_1");
  fs.mkdirSync(dir, { recursive: true });
  fs.mkdirSync(path.join(root, "workflows"));
  const sent: MainMessage[] = [];
  const runs = createWorkflowRuns((m) => sent.push(m));
  const launch: MainMessage = {
    type: "update",
    update: {
      sessionUpdate: "tool_call_update",
      toolCallId: "wf",
      status: "completed",
      content: [
        {
          type: "content",
          content: {
            type: "text",
            text: `Workflow launched in background.\nTranscript dir: ${dir}`,
          },
        },
      ],
      _meta: { claudeCode: { toolName: "Workflow" } },
    },
  };
  try {
    runs.observe(launch);
    expect(sent).toEqual([]);
    fs.writeFileSync(path.join(dir, "journal.jsonl"), JOURNAL);
    vi.advanceTimersByTime(1000);
    expect(sent.at(-1)).toMatchObject({ type: "workflowRun", report: { status: "running" } });
    vi.advanceTimersByTime(3000);
    expect(sent).toHaveLength(1);
    fs.writeFileSync(path.join(root, "workflows", "wf_1.json"), STATE);
    vi.advanceTimersByTime(1000);
    expect(sent.at(-1)).toMatchObject({ report: { status: "completed", name: "count-ts-files" } });
    vi.advanceTimersByTime(5000);
    expect(sent).toHaveLength(2);
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});
