import fs from "node:fs";
import path from "node:path";
import { z } from "zod";
import { ClaudeCodeMetaSchema, ToolOutputSchema } from "../shared/meta";
import type {
  MainMessage,
  WorkflowAgentReport,
  WorkflowReport,
  WorkflowState,
  WorkflowStatus,
} from "../shared/protocol";

const POLL_MS = 1000;
const GIVE_UP_MS = 6 * 60 * 60 * 1000;
const TRANSCRIPT = /Transcript dir: (.+)$/m;

export type RunFiles = { journal: string; state: string };

type Seen = {
  label: string;
  phase: string | null;
  state: WorkflowState;
  at: number;
  end: number | null;
};

const JournalEntrySchema = z.object({
  type: z.string(),
  agentId: z.string(),
  label: z.string().optional(),
  phase: z.string().optional(),
});

const AgentEntrySchema = z.object({
  type: z.literal("workflow_agent"),
  label: z.string(),
  phaseTitle: z.string().optional(),
  state: z.string(),
  startedAt: z.number().optional(),
  durationMs: z.number().optional(),
  tokens: z.number().optional(),
  toolCalls: z.number().optional(),
  attempt: z.number().optional(),
  lastToolName: z.string().optional(),
  lastToolSummary: z.string().optional(),
});

const StateFileSchema = z.object({
  status: z.string(),
  workflowName: z.string().optional(),
  summary: z.string().optional(),
  startTime: z.number().optional(),
  durationMs: z.number().optional(),
  phases: z.array(z.object({ title: z.string() })).optional(),
  workflowProgress: z.array(z.unknown()).optional(),
});

const AGENT_STATES = new Map<string, WorkflowState>([
  ["start", "working"],
  ["running", "working"],
  ["done", "done"],
  ["completed", "done"],
  ["failed", "failed"],
  ["error", "failed"],
  ["cancelled", "stopped"],
  ["killed", "stopped"],
  ["stopped", "stopped"],
]);

const RUN_STATUSES = new Map<string, WorkflowStatus>([
  ["running", "running"],
  ["completed", "completed"],
  ["failed", "failed"],
  ["error", "failed"],
  ["killed", "stopped"],
  ["cancelled", "stopped"],
  ["stopped", "stopped"],
]);

export function runFiles(text: string): RunFiles | null {
  const dir = TRANSCRIPT.exec(text)?.[1]?.trim();
  if (!dir || path.basename(path.dirname(dir)) !== "workflows") return null;
  const session = path.dirname(path.dirname(path.dirname(dir)));
  return {
    journal: path.join(dir, "journal.jsonl"),
    state: path.join(session, "workflows", `${path.basename(dir)}.json`),
  };
}

function journalState(type: string): WorkflowState {
  if (type === "started") return "working";
  if (type === "result") return "done";
  if (/fail|error/i.test(type)) return "failed";
  return /cancel|kill|stop/i.test(type) ? "stopped" : "working";
}

export function readJournal(text: string, seen: Map<string, Seen>, now: number) {
  for (const line of text.split("\n")) {
    if (!line.trim()) continue;
    let value: unknown;
    try {
      value = JSON.parse(line);
    } catch {
      continue;
    }
    const entry = JournalEntrySchema.safeParse(value);
    if (!entry.success) continue;
    const { type, agentId, label, phase } = entry.data;
    const before = seen.get(agentId);
    const state = journalState(type);
    seen.set(agentId, {
      label: label ?? before?.label ?? agentId,
      phase: phase ?? before?.phase ?? null,
      state: before && before.state !== "working" ? before.state : state,
      at: before?.at ?? now,
      end: before?.end ?? (state === "working" ? null : now),
    });
  }
}

export function journalReport(seen: Map<string, Seen>, startedAt: number): WorkflowReport {
  const agents = [...seen.values()];
  const phases = [...new Set(agents.flatMap((a) => (a.phase ? [a.phase] : [])))];
  return {
    status: "running",
    name: null,
    description: null,
    phases,
    startedAt,
    endedAt: null,
    agents: agents.map((a) => ({
      label: a.label,
      phase: a.phase,
      state: a.state,
      startedAt: a.at,
      endedAt: a.end,
      tokens: null,
      toolCalls: null,
      activity: null,
      attempt: 1,
    })),
  };
}

export function stateReport(text: string): WorkflowReport | null {
  let value: unknown;
  try {
    value = JSON.parse(text);
  } catch {
    return null;
  }
  const parsed = StateFileSchema.safeParse(value);
  if (!parsed.success) return null;
  const file = parsed.data;
  const status = RUN_STATUSES.get(file.status) ?? "running";
  const finished = status !== "running";
  const agents = (file.workflowProgress ?? []).flatMap((entry): WorkflowAgentReport[] => {
    const agent = AgentEntrySchema.safeParse(entry);
    if (!agent.success) return [];
    const a = agent.data;
    const state = AGENT_STATES.get(a.state) ?? "working";
    const startedAt = a.startedAt ?? null;
    const activity = a.lastToolName
      ? [a.lastToolName, a.lastToolSummary].filter(Boolean).join(": ")
      : null;
    return [
      {
        label: a.label,
        phase: a.phaseTitle ?? null,
        state: finished && state === "working" ? (status === "failed" ? "failed" : "done") : state,
        startedAt,
        endedAt:
          startedAt !== null && a.durationMs !== undefined && state !== "working"
            ? startedAt + a.durationMs
            : null,
        tokens: a.tokens ?? null,
        toolCalls: a.toolCalls ?? null,
        activity,
        attempt: a.attempt ?? 1,
      },
    ];
  });
  return {
    status,
    name: file.workflowName ?? null,
    description: file.summary ?? null,
    phases: (file.phases ?? []).map((p) => p.title),
    startedAt: file.startTime ?? null,
    endedAt:
      finished && file.startTime !== undefined && file.durationMs !== undefined
        ? file.startTime + file.durationMs
        : null,
    agents,
  };
}

function read(file: string) {
  try {
    return fs.readFileSync(file, "utf8");
  } catch {
    return null;
  }
}

function updateText(update: Extract<MainMessage, { type: "update" }>["update"]) {
  if (update.sessionUpdate !== "tool_call" && update.sessionUpdate !== "tool_call_update") {
    return null;
  }
  if (ClaudeCodeMetaSchema.parse(update._meta).toolName !== "Workflow") return null;
  const texts = (update.content ?? []).flatMap((c) =>
    c.type === "content" && c.content.type === "text" ? [c.content.text] : [],
  );
  const output = update.rawOutput == null ? null : ToolOutputSchema.parse(update.rawOutput);
  return { toolCallId: update.toolCallId, text: [...texts, output ?? ""].join("\n") };
}

type Run = {
  files: RunFiles;
  seen: Map<string, Seen>;
  startedAt: number;
  sent: string;
  timer: NodeJS.Timeout;
};

export function createWorkflowRuns(emit: (message: MainMessage) => void) {
  const runs = new Map<string, Run>();

  function stop(toolCallId: string) {
    const run = runs.get(toolCallId);
    if (run) clearInterval(run.timer);
    runs.delete(toolCallId);
  }

  function poll(toolCallId: string) {
    const run = runs.get(toolCallId);
    if (!run) return;
    const now = Date.now();
    const state = read(run.files.state);
    const final = state === null ? null : stateReport(state);
    const journal = read(run.files.journal);
    if (journal !== null) readJournal(journal, run.seen, now);
    const report = final ?? (run.seen.size > 0 ? journalReport(run.seen, run.startedAt) : null);
    if (report) {
      const text = JSON.stringify(report);
      if (text !== run.sent) {
        run.sent = text;
        emit({ type: "workflowRun", toolCallId, report });
      }
    }
    if ((final && final.status !== "running") || now - run.startedAt > GIVE_UP_MS) stop(toolCallId);
  }

  return {
    observe(message: MainMessage) {
      if (message.type === "connecting" || message.type === "session") {
        for (const id of runs.keys()) stop(id);
        return;
      }
      if (message.type !== "update") return;
      const found = updateText(message.update);
      if (!found || runs.has(found.toolCallId)) return;
      const files = runFiles(found.text);
      if (!files) return;
      const timer = setInterval(() => poll(found.toolCallId), POLL_MS);
      timer.unref();
      runs.set(found.toolCallId, {
        files,
        seen: new Map(),
        startedAt: Date.now(),
        sent: "",
        timer,
      });
      poll(found.toolCallId);
    },
  };
}
