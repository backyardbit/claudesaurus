import { z } from "zod";
import type { AgentIdentity, SubagentInfo, SubagentStatus } from "../shared/protocol";
import { BACKGROUND_TAG, PARENT_TAG, UPDATE_TAG } from "../shared/subagents";
import { isSpawnCall, spawnedId } from "./spawnCalls";
import type { Item, ToolState } from "./store";
import { isWorkflowCall, type WorkflowPhase, type WorkflowRun } from "./workflow";

export type MemberStatus =
  | "queued"
  | "working"
  | "asking"
  | "blocked"
  | "done"
  | "failed"
  | "stopped";

export type SwarmSource = "workflow" | "agents" | "subagents";

export type SwarmMember = {
  key: string;
  label: string;
  agentId: string | null;
  agentName: string;
  status: MemberStatus;
  activity: string | null;
  phase: number | null;
  startedAt: number | null;
  endedAt: number | null;
  tokens: number | null;
  toolCalls: number | null;
  attempt: number;
  subagentId: string | null;
  toolCallId: string | null;
  branch: string | null;
};

export type Swarm = {
  id: string;
  source: SwarmSource;
  title: string;
  description: string | null;
  status: MemberStatus;
  startedAt: number;
  endedAt: number | null;
  tokens: number | null;
  phases: WorkflowPhase[];
  members: SwarmMember[];
  toolCallId: string | null;
};

const LIVE: ReadonlySet<MemberStatus> = new Set(["queued", "working", "asking", "blocked"]);
export const isLiveMember = (member: { status: MemberStatus }) => LIVE.has(member.status);
export const isSettledMember = (member: { status: MemberStatus }) =>
  member.status === "done" || member.status === "failed" || member.status === "stopped";

const SUBAGENT_STATUSES = {
  starting: "working",
  working: "working",
  blocked: "blocked",
  asking: "asking",
  done: "done",
  failed: "failed",
  cancelled: "stopped",
  closed: "done",
} satisfies Record<SubagentStatus, MemberStatus>;

const text = z.string().optional().catch(undefined);
const AgentInputSchema = z
  .object({
    _toolName: text,
    agent: text,
    description: text,
    prompt: text,
    subagent_type: text,
    subagentType: text,
  })
  .catch({});

const AGENT_TOOLS = new Set(["Agent", "Task"]);
const AGENT_TITLES = /^(?:Task: |invoke_subagent\b)/;

function isAgentCall(tool: ToolState) {
  if (AGENT_TOOLS.has(tool.toolName ?? "") || AGENT_TITLES.test(tool.title)) return true;
  if (
    !(tool.rawInput instanceof Object) ||
    (!("_toolName" in tool.rawInput) && tool.kind !== "think")
  ) {
    return false;
  }
  const input = AgentInputSchema.parse(tool.rawInput);
  if (input._toolName === "task") return true;
  return tool.kind === "think" && input.agent !== undefined && input.prompt !== undefined;
}

const isWake = (text: string) => text.startsWith(UPDATE_TAG) || text.startsWith(BACKGROUND_TAG);

function promptTitle(text: string) {
  const body = text.startsWith(PARENT_TAG)
    ? text.slice(PARENT_TAG.length).replace(/<\/parent-message>\s*$/, "")
    : text;
  return body.trim().split("\n")[0]?.trim() ?? "";
}

function toolStatus(tool: ToolState): MemberStatus {
  if (tool.status === "completed") return "done";
  if (tool.status === "failed") return "failed";
  return tool.status === "pending" ? "queued" : "working";
}

function lastTool(items: Item[]): ToolState | null {
  for (let i = items.length - 1; i >= 0; i -= 1) {
    const item = items[i];
    if (item?.kind !== "tool") continue;
    return lastTool(item.tool.children) ?? item.tool;
  }
  return null;
}

export function overallStatus(members: SwarmMember[], live: boolean): MemberStatus {
  if (members.some((m) => m.status === "blocked")) return "blocked";
  if (members.some((m) => m.status === "asking")) return "asking";
  if (live || members.some(isLiveMember)) return "working";
  if (members.length > 0 && members.every((m) => m.status === "failed")) return "failed";
  if (members.length > 0 && members.every((m) => m.status === "stopped")) return "stopped";
  return "done";
}

function bounds(members: SwarmMember[], fallback: number) {
  const starts = members.flatMap((m) => (m.startedAt === null ? [] : [m.startedAt]));
  const ends = members.flatMap((m) => (m.endedAt === null ? [] : [m.endedAt]));
  return {
    startedAt: starts.length > 0 ? Math.min(...starts) : fallback,
    endedAt: ends.length > 0 ? Math.max(...ends) : null,
  };
}

const sumTokens = (members: SwarmMember[]) =>
  members.some((m) => m.tokens !== null)
    ? members.reduce((sum, m) => sum + (m.tokens ?? 0), 0)
    : null;

export function workflowSwarm(
  tool: ToolState,
  run: WorkflowRun | undefined,
  agent: AgentIdentity | null,
): Swarm {
  const settled = run?.status
    ? run.status !== "running"
    : tool.status === "completed" || tool.status === "failed";
  const outcome = run?.status ?? (tool.status === "failed" ? "failed" : "completed");
  const finish: MemberStatus =
    outcome === "failed" ? "failed" : outcome === "stopped" ? "stopped" : "done";
  const members = (run?.members ?? []).map(
    (m): SwarmMember => ({
      key: m.key,
      label: m.label,
      agentId: agent?.id ?? null,
      agentName: agent?.name ?? "Agent",
      status: settled && m.state === "working" ? finish : m.state,
      activity: m.activity,
      phase: m.phase,
      startedAt: m.startedAt,
      endedAt: m.endedAt ?? (settled ? (run?.endedAt ?? tool.endedAt) : null),
      tokens: m.tokens,
      toolCalls: m.toolCalls,
      attempt: m.attempt,
      subagentId: null,
      toolCallId: null,
      branch: null,
    }),
  );
  const live = !settled;
  const status = overallStatus(members, live);
  return {
    id: `workflow:${tool.toolCallId}`,
    source: "workflow",
    title: run?.name ?? (tool.title.replace(/^Workflow:?\s*/, "") || "Workflow"),
    description: run?.description ?? run?.summary ?? null,
    status: settled && status === "working" ? finish : status,
    startedAt: Math.min(
      run?.startedAt ?? tool.startedAt,
      bounds(members, tool.startedAt).startedAt,
    ),
    endedAt: live
      ? null
      : (run?.endedAt ?? bounds(members, tool.startedAt).endedAt ?? tool.endedAt),
    tokens: run?.tokens ?? sumTokens(members),
    phases: run?.phases ?? [],
    members,
    toolCallId: tool.toolCallId,
  };
}

function agentMember(tool: ToolState): SwarmMember {
  const last = lastTool(tool.children);
  const input = AgentInputSchema.parse(tool.rawInput);
  return {
    key: tool.toolCallId,
    label: input.description ?? (tool.title.replace(AGENT_TITLES, "").trim() || tool.title),
    agentId: null,
    agentName: input.subagent_type ?? input.subagentType ?? input.agent ?? "Agent",
    status: toolStatus(tool),
    activity: last?.title ?? null,
    phase: null,
    startedAt: tool.startedAt,
    endedAt: tool.endedAt,
    tokens: null,
    toolCalls: null,
    attempt: 1,
    subagentId: null,
    toolCallId: tool.toolCallId,
    branch: null,
  };
}

function subagentMember(subagent: SubagentInfo, toolCallId: string | null): SwarmMember {
  return {
    key: subagent.id,
    label: subagent.title,
    agentId: subagent.agentId,
    agentName: subagent.agentName,
    status: SUBAGENT_STATUSES[subagent.status],
    activity: subagent.activity,
    phase: null,
    startedAt: subagent.startedAt,
    endedAt: subagent.endedAt,
    tokens: null,
    toolCalls: null,
    attempt: 1,
    subagentId: subagent.id,
    toolCallId,
    branch: subagent.branch,
  };
}

function groupSwarm(
  id: string,
  source: SwarmSource,
  title: string,
  members: SwarmMember[],
  agent: AgentIdentity | null,
): Swarm {
  const sorted = [...members].sort((a, b) => (a.startedAt ?? 0) - (b.startedAt ?? 0));
  const status = overallStatus(sorted, false);
  const { startedAt, endedAt } = bounds(sorted, 0);
  const kind = source === "agents" ? `${agent?.name ?? "Agent"} agents` : "subagents";
  return {
    id,
    source,
    title: title || `${sorted.length} ${kind}`,
    description: null,
    status,
    startedAt,
    endedAt: isLiveMember({ status }) ? null : endedAt,
    tokens: sumTokens(sorted),
    phases: [],
    members: sorted.map((m) => (m.agentId === null ? { ...m, agentId: agent?.id ?? null } : m)),
    toolCallId: null,
  };
}

type Turn = { id: string; title: string; agents: ToolState[]; spawns: [string, string][] };

export function deriveSwarms(
  items: Item[],
  subagents: SubagentInfo[],
  workflows: Record<string, WorkflowRun>,
  agent: AgentIdentity | null,
): Swarm[] {
  const swarms: Swarm[] = [];
  const turns: Turn[] = [];
  let turn: Turn = { id: "start", title: "", agents: [], spawns: [] };
  turns.push(turn);
  for (const item of items) {
    if (item.kind === "user" && !isWake(item.text)) {
      turn = { id: item.id, title: promptTitle(item.text), agents: [], spawns: [] };
      turns.push(turn);
    }
    if (item.kind !== "tool") continue;
    const { tool } = item;
    if (isWorkflowCall(tool)) swarms.push(workflowSwarm(tool, workflows[tool.toolCallId], agent));
    else if (isAgentCall(tool)) turn.agents.push(tool);
    else if (isSpawnCall(tool)) {
      const id = spawnedId(tool);
      if (id) turn.spawns.push([id, tool.toolCallId]);
    }
  }
  const byId = new Map(subagents.map((s) => [s.id, s]));
  const claimed = new Set<string>();
  for (const t of turns) {
    if (t.agents.length >= 2) {
      swarms.push(
        groupSwarm(`agents:${t.id}`, "agents", t.title, t.agents.map(agentMember), agent),
      );
    }
    const spawned = t.spawns.flatMap(([id, toolCallId]) => {
      const found = byId.get(id);
      if (!found) return [];
      claimed.add(id);
      return [subagentMember(found, toolCallId)];
    });
    if (spawned.length >= 2) {
      swarms.push(groupSwarm(`subagents:${t.id}`, "subagents", t.title, spawned, agent));
    }
  }
  const unclaimed = subagents.filter((s) => !claimed.has(s.id));
  if (unclaimed.length >= 2) {
    swarms.push(
      groupSwarm(
        "subagents:other",
        "subagents",
        "",
        unclaimed.map((s) => subagentMember(s, null)),
        agent,
      ),
    );
  }
  return swarms.sort((a, b) => b.startedAt - a.startedAt);
}

export const hasSwarms = (
  items: Item[],
  subagents: SubagentInfo[],
  workflows: Record<string, WorkflowRun>,
) => deriveSwarms(items, subagents, workflows, null).length > 0;
