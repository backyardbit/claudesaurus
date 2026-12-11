import { z } from "zod";
import type { WorkflowReport, WorkflowStatus } from "../shared/protocol";
import type { ToolState } from "./store";

export type WorkflowPhase = { index: number; title: string };

export type WorkflowAgentState = "working" | "done" | "failed" | "stopped";

export type WorkflowAgent = {
  key: string;
  label: string;
  state: WorkflowAgentState;
  phase: number | null;
  attempt: number;
  tokens: number | null;
  toolCalls: number | null;
  durationMs: number | null;
  activity: string | null;
};

export type WorkflowMember = WorkflowAgent & { startedAt: number; endedAt: number | null };

export type WorkflowRun = {
  name: string | null;
  description: string | null;
  summary: string | null;
  tokens: number | null;
  toolCalls: number | null;
  phases: WorkflowPhase[];
  members: WorkflowMember[];
  status: WorkflowStatus | null;
  startedAt: number | null;
  endedAt: number | null;
};

type Snapshot = {
  summary: string | null;
  tokens: number | null;
  toolCalls: number | null;
  phases: WorkflowPhase[];
  agents: WorkflowAgent[];
};

const optional = z.string().optional().catch(undefined);
const WorkflowInputSchema = z
  .object({ name: optional, title: optional, description: optional, script: optional })
  .catch({});

const USAGE = /^([\d,]+) tokens · ([\d,]+) tool calls · (\d+)s$/;
const PHASE = /^\*\*(.+)\*\*$/;
const AGENT_HEAD = /^(.*): ([\w-]+)(?: \(attempt (\d+)\))?$/;
const TOKENS = /^([\d,]+) tokens$/;
const TOOL_CALLS = /^([\d,]+) tool calls?$/;
const SECONDS = /^(\d+)s$/;
const STRING = String.raw`(?:'((?:[^'\\]|\\.)*)'|"((?:[^"\\]|\\.)*)"|\`((?:[^\`\\]|\\.)*)\`)`;

const STATES = new Map<string, WorkflowAgentState>([
  ["running", "working"],
  ["start", "working"],
  ["done", "done"],
  ["completed", "done"],
  ["failed", "failed"],
  ["error", "failed"],
  ["cancelled", "stopped"],
  ["stopped", "stopped"],
  ["killed", "stopped"],
]);

const count = (text: string) => Number(text.replaceAll(",", ""));
const LAUNCHED = /^Workflow launched in background\./m;
const EMPTY: Snapshot = { summary: null, tokens: null, toolCalls: null, phases: [], agents: [] };

export const isWorkflowCall = (tool: ToolState) =>
  tool.toolName === "Workflow" || /^Workflow(?::|$)/.test(tool.title);

function matching(source: string, from: number, open: string, close: string) {
  let depth = 0;
  for (let i = from; i < source.length; i += 1) {
    if (source[i] === open) depth += 1;
    else if (source[i] === close) {
      depth -= 1;
      if (depth === 0) return source.slice(from, i + 1);
    }
  }
  return null;
}

function stringField(source: string, key: string) {
  const found = new RegExp(String.raw`\b${key}\s*:\s*${STRING}`).exec(source);
  return found ? (found[1] ?? found[2] ?? found[3] ?? null) : null;
}

export function scriptMeta(script: string) {
  const start = script.search(/export\s+const\s+meta\s*=\s*\{/);
  if (start === -1) return { name: null, description: null, phases: [] };
  const meta = matching(script, script.indexOf("{", start), "{", "}") ?? "";
  const phasesAt = meta.search(/\bphases\s*:\s*\[/);
  const phaseList =
    phasesAt === -1 ? "" : (matching(meta, meta.indexOf("[", phasesAt), "[", "]") ?? "");
  const withoutPhases = phaseList ? meta.replace(phaseList, "[]") : meta;
  const titles = [...phaseList.matchAll(new RegExp(String.raw`\btitle\s*:\s*${STRING}`, "g"))];
  return {
    name: stringField(withoutPhases, "name"),
    description: stringField(withoutPhases, "description"),
    phases: titles.map((m, index) => ({ index, title: m[1] ?? m[2] ?? m[3] ?? "" })),
  };
}

function agentLine(line: string, phase: number | null): WorkflowAgent | null {
  const [head = "", ...rest] = line.slice(2).split(" · ");
  const found = AGENT_HEAD.exec(head);
  if (!found) return null;
  const label = found[1] ?? "";
  const raw = (found[2] ?? "").toLowerCase();
  let tokens: number | null = null;
  let toolCalls: number | null = null;
  let durationMs: number | null = null;
  const other: string[] = [];
  for (const part of rest) {
    const t = TOKENS.exec(part);
    const c = TOOL_CALLS.exec(part);
    const s = SECONDS.exec(part);
    if (t?.[1]) tokens = count(t[1]);
    else if (c?.[1]) toolCalls = count(c[1]);
    else if (s?.[1]) durationMs = Number(s[1]) * 1000;
    else other.push(part);
  }
  return {
    key: `${phase ?? "-"}:${label}`,
    label,
    state: STATES.get(raw) ?? "working",
    phase,
    attempt: found[3] ? Number(found[3]) : 1,
    tokens,
    toolCalls,
    durationMs,
    activity: other.length > 0 ? other.join(" · ") : null,
  };
}

export function parseWorkflowText(text: string): Snapshot {
  const snapshot: Snapshot = {
    summary: null,
    tokens: null,
    toolCalls: null,
    phases: [],
    agents: [],
  };
  const sections = text
    .split(/\n{2,}/)
    .map((s) => s.trim())
    .filter(Boolean);
  sections.forEach((section, i) => {
    const lines = section.split("\n").map((l) => l.trim());
    const heading = PHASE.exec(lines[0] ?? "");
    const usage = USAGE.exec(section);
    const add = (phase: number | null) => (line: string) => {
      const agent = line.startsWith("- ") ? agentLine(line, phase) : null;
      if (agent) snapshot.agents.push(agent);
    };
    if (heading?.[1]) {
      const index = snapshot.phases.length;
      snapshot.phases.push({ index, title: heading[1] });
      lines.slice(1).forEach(add(index));
    } else if (lines.every((l) => l.startsWith("- "))) {
      lines.forEach(add(null));
    } else if (usage?.[1] && usage[2]) {
      snapshot.tokens = count(usage[1]);
      snapshot.toolCalls = count(usage[2]);
    } else if (i === 0 && !section.startsWith("Last activity: ")) {
      snapshot.summary = section;
    }
  });
  return snapshot;
}

function contentText(tool: ToolState) {
  return tool.content
    .flatMap((e) => (e.type === "content" && e.content.type === "text" ? [e.content.text] : []))
    .join("\n\n");
}

function advanceMember(
  previous: WorkflowMember | undefined,
  agent: WorkflowAgent,
  now: number,
): WorkflowMember {
  const settled = agent.state !== "working";
  const restarted = previous !== undefined && agent.attempt > previous.attempt;
  const startedAt = previous && !restarted ? previous.startedAt : now - (agent.durationMs ?? 0);
  const finished = agent.durationMs === null ? now : Math.min(now, startedAt + agent.durationMs);
  return {
    ...agent,
    startedAt,
    endedAt: settled ? (previous && !restarted ? (previous.endedAt ?? finished) : finished) : null,
  };
}

export function advanceWorkflow(
  previous: WorkflowRun | undefined,
  tool: ToolState,
  now: number,
): WorkflowRun {
  const input = WorkflowInputSchema.parse(tool.rawInput);
  const meta = scriptMeta(input.script ?? "");
  const text = contentText(tool);
  const launched = LAUNCHED.test(text);
  const snapshot = launched ? EMPTY : parseWorkflowText(text);
  const byKey = new Map(previous?.members.map((m) => [m.key, m]));
  const seen = snapshot.agents.map((agent) => advanceMember(byKey.get(agent.key), agent, now));
  const seenKeys = new Set(seen.map((m) => m.key));
  const members = [...(previous?.members.filter((m) => !seenKeys.has(m.key)) ?? []), ...seen];
  const phases =
    snapshot.phases.length > 0
      ? snapshot.phases
      : previous?.phases.length
        ? previous.phases
        : meta.phases;
  return {
    name: input.name ?? meta.name ?? input.title ?? previous?.name ?? null,
    description: input.description ?? meta.description ?? previous?.description ?? null,
    summary: snapshot.summary ?? previous?.summary ?? null,
    tokens: snapshot.tokens ?? previous?.tokens ?? null,
    toolCalls: snapshot.toolCalls ?? previous?.toolCalls ?? null,
    phases,
    members: members.sort((a, b) => (a.phase ?? -1) - (b.phase ?? -1)),
    status: previous?.status ?? (launched ? "running" : null),
    startedAt: previous?.startedAt ?? null,
    endedAt: previous?.endedAt ?? null,
  };
}

export function applyReport(
  previous: WorkflowRun | undefined,
  report: WorkflowReport,
): WorkflowRun {
  const titles = previous?.phases.map((p) => p.title) ?? [];
  for (const title of report.phases) if (!titles.includes(title)) titles.push(title);
  const phaseOf = (title: string | null) => {
    const index = title === null ? -1 : titles.indexOf(title);
    return index === -1 ? null : index;
  };
  const members = report.agents.map(
    (a): WorkflowMember => ({
      key: `${a.phase ?? "-"}:${a.label}`,
      label: a.label,
      state: a.state,
      phase: phaseOf(a.phase),
      attempt: a.attempt,
      tokens: a.tokens,
      toolCalls: a.toolCalls,
      durationMs: a.startedAt !== null && a.endedAt !== null ? a.endedAt - a.startedAt : null,
      activity: a.activity,
      startedAt: a.startedAt ?? report.startedAt ?? 0,
      endedAt: a.endedAt,
    }),
  );
  const sum = (values: (number | null)[]) =>
    values.some((v) => v !== null)
      ? values.reduce<number>((total, v) => total + (v ?? 0), 0)
      : null;
  return {
    name: previous?.name ?? report.name,
    description: previous?.description ?? report.description,
    summary: previous?.summary ?? null,
    tokens: sum(members.map((m) => m.tokens)) ?? previous?.tokens ?? null,
    toolCalls: sum(members.map((m) => m.toolCalls)) ?? previous?.toolCalls ?? null,
    phases: titles.map((title, index) => ({ index, title })),
    members: members.sort((a, b) => (a.phase ?? -1) - (b.phase ?? -1)),
    status: report.status,
    startedAt: report.startedAt ?? previous?.startedAt ?? null,
    endedAt: report.endedAt,
  };
}
