import type {
  AvailableCommand,
  ContentBlock,
  PermissionOption,
  PlanEntry,
  SessionConfigOption,
  ToolCallContent,
  ToolCallLocation,
  ToolCallStatus,
  ToolCallUpdate,
  ToolKind,
} from "@agentclientprotocol/sdk";
import type { SessionUpdate } from "@agentclientprotocol/sdk/unstable";
import { useSyncExternalStore } from "react";
import { z } from "zod";
import {
  ClaudeCodeMetaSchema,
  TerminalMetaSchema,
  type ToolInput,
  ToolInputSchema,
  ToolOutputSchema,
  type ToolResponse,
} from "../shared/meta";
import { type PullRequestRef, parsePullRequestUrl } from "../shared/pr";
import type { PrTabState } from "../shared/prFrame";
import type { ProjectChoice } from "../shared/projectIcons";
import type {
  AccountInfo,
  AgentChoice,
  AgentIdentity,
  AuthRequest,
  BackgroundCommand,
  BashResult,
  Bridge,
  ConnectorState,
  Draft,
  Drawing,
  MainMessage,
  ModelChoice,
  PastSession,
  PromptImage,
  Question,
  QuestionAnswer,
  SessionInfo,
  SubagentInfo,
  UiMessage,
} from "../shared/protocol";
import { loadProjectIconFont } from "./components/ProjectLogo";
import { canFork, handoffText, stripHandoff } from "./fork";
import { hasSwarms } from "./swarms";
import { advanceWorkflow, applyReport, isWorkflowCall, type WorkflowRun } from "./workflow";

export type ToolState = {
  toolCallId: string;
  title: string;
  toolName: string | null;
  kind: ToolKind;
  status: ToolCallStatus;
  content: ToolCallContent[];
  locations: ToolCallLocation[];
  rawInput: unknown;
  input: ToolInput;
  output: string | null;
  response: ToolResponse | null;
  startedAt: number;
  endedAt: number | null;
  timed: boolean;
  children: Item[];
};

type Moment = { now: number; timed: boolean };

export type Item =
  | { kind: "bash"; id: string; command: string; result: BashResult | null }
  | { kind: "user"; id: string; messageId: string | null; text: string; images: PromptImage[] }
  | { kind: "assistant"; id: string; messageId: string | null; text: string }
  | {
      kind: "thought";
      id: string;
      text: string;
      startedAt: number;
      endedAt: number | null;
      timed: boolean;
    }
  | { kind: "tool"; id: string; tool: ToolState }
  | { kind: "notice"; id: string; severity: string; title: string; description: string | null }
  | { kind: "compaction"; id: string; status: string; summary: string; error: string | null }
  | { kind: "fork"; id: string; from: string }
  | { kind: "error"; id: string; message: string };

export type TurnTime = { startedAt: number; endedAt: number | null; stopped: boolean };

export type PermissionRequest = {
  requestId: string;
  toolCall: ToolCallUpdate;
  options: PermissionOption[];
};

export type Celebration = { id: number; pr: number | null };
export type SidePanelTab = "activity" | "swarms" | "pr";
export const prKey = (ref: PullRequestRef) => `${ref.repository}#${ref.number}`;

export type State = {
  today: import("../shared/spending").Spending | null;
  report: import("../shared/spending").Spending | null;
  limits: import("../shared/limits").UsageLimitsReport | null;
  showUsage: boolean;
  phase: "connecting" | "auth" | "ready" | "failed";
  failure: string | null;
  agent: AgentIdentity | null;
  connectingDetail: string | null;
  auth: AuthRequest | null;
  session: SessionInfo | null;
  signedOut: boolean;
  account: AccountInfo | null;
  catalog: ModelChoice[];
  favorites: string[];
  loadingModels: boolean;
  pendingModel: ModelChoice | null;
  routing: boolean;
  configOptions: SessionConfigOption[];
  items: Item[];
  swarmItems: Item[];
  turns: Record<string, TurnTime>;
  bashRunning: boolean;
  running: boolean;
  turnStartedAt: number | null;
  queue: Draft[];
  switching: boolean;
  plan: PlanEntry[];
  permissions: PermissionRequest[];
  questions: Question[];
  suggestion: string | null;
  usage: { used: number; size: number } | null;
  commands: AvailableCommand[];
  pastSessions: PastSession[] | null;
  agents: AgentChoice[] | null;
  connectors: ConnectorState;
  projects: ProjectChoice[] | null;
  projectsProblem: string | null;
  replaying: boolean;
  updateVersion: string | null;
  updateDismissed: boolean;
  draft: string | null;
  toast: string | null;
  celebration: Celebration | null;
  subagents: SubagentInfo[];
  background: BackgroundCommand[];
  workflows: Record<string, WorkflowRun>;
  swarm: string | null;
  openPrs: PullRequestRef[];
  openPr: PullRequestRef | null;
  prStates: Record<string, PrTabState>;
  sidePanelOpen: boolean;
  sidePanelTab: SidePanelTab;
};

export const initialState: State = {
  today: null,
  report: null,
  limits: null,
  showUsage: false,
  phase: "connecting",
  failure: null,
  agent: null,
  connectingDetail: null,
  auth: null,
  session: null,
  signedOut: false,
  account: null,
  catalog: [],
  favorites: [],
  loadingModels: false,
  pendingModel: null,
  routing: false,
  configOptions: [],
  items: [],
  swarmItems: [],
  turns: {},
  bashRunning: false,
  running: false,
  turnStartedAt: null,
  queue: [],
  switching: false,
  plan: [],
  permissions: [],
  questions: [],
  suggestion: null,
  usage: null,
  commands: [],
  pastSessions: null,
  agents: null,
  connectors: { connectors: [], checking: false, problem: null },
  projects: null,
  projectsProblem: null,
  replaying: false,
  updateVersion: null,
  updateDismissed: false,
  draft: null,
  toast: null,
  celebration: null,
  subagents: [],
  background: [],
  workflows: {},
  swarm: null,
  openPrs: [],
  openPr: null,
  prStates: {},
  sidePanelOpen: false,
  sidePanelTab: "activity",
};

let nextId = 0;
const localId = (prefix: string) => `${prefix}-${++nextId}`;
const isSettled = (status: ToolCallStatus) => status === "completed" || status === "failed";

function blockText(block: ContentBlock) {
  if (block.type === "text") return block.text;
  return block.type === "resource_link" ? `[${block.title ?? block.name}](${block.uri})` : "";
}

function closeThoughts(items: Item[], now: number) {
  const last = items.at(-1);
  return last?.kind === "thought" && last.endedAt === null
    ? items.with(-1, { ...last, endedAt: now })
    : items;
}

function appendText(
  items: Item[],
  kind: "assistant" | "thought",
  text: string,
  messageId: string | null,
  { now, timed }: Moment,
) {
  if (!text) return items;
  const last = items.at(-1);
  if (
    (kind === "assistant" && last?.kind === "assistant" && last.messageId === messageId) ||
    (kind === "thought" && last?.kind === "thought" && last.endedAt === null)
  ) {
    return items.with(-1, { ...last, text: last.text + text });
  }
  const closed = closeThoughts(items, now);
  return [
    ...closed,
    kind === "assistant"
      ? { kind, id: localId("assistant"), messageId, text }
      : { kind, id: localId("thought"), text, startedAt: now, endedAt: null, timed },
  ];
}

const BashHistory = z.array(
  z.object({ command: z.string(), status: z.string(), output: z.string() }),
);

function readBashHistory(text: string) {
  const match =
    /<local-bash>\nThe user ran these Bash commands locally\.[^\n]*\n([^\n]+)\n<\/local-bash>\s*/.exec(
      text,
    );
  if (!match?.[1]) return { text, results: [] };
  try {
    const results = BashHistory.parse(JSON.parse(match[1]));
    return { text: text.replace(match[0], ""), results };
  } catch {
    return { text, results: [] };
  }
}

function appendUserChunk(
  items: Item[],
  block: ContentBlock,
  messageId: string | null,
  now: number,
) {
  const image = block.type === "image" ? { data: block.data, mimeType: block.mimeType } : null;
  const last = items.at(-1);
  const previous =
    last?.kind === "user" && last.messageId === messageId && messageId !== null ? last : null;
  const history = readBashHistory((previous?.text ?? "") + blockText(block));
  const text = stripHandoff(history.text);
  const commands: Item[] = history.results.map((result) => ({
    kind: "bash",
    id: localId("bash"),
    command: result.command,
    result,
  }));
  if (previous) {
    const user = {
      ...previous,
      text,
      images: image ? [...previous.images, image] : previous.images,
    };
    return [...items.slice(0, -1), ...commands, user];
  }
  if (!image && !text.trim()) return commands.length ? [...items, ...commands] : items;
  return [
    ...closeThoughts(items, now),
    ...commands,
    {
      kind: "user" as const,
      id: localId("user"),
      messageId,
      text: text.trimStart(),
      images: image ? [image] : [],
    },
  ];
}

export function rootOf(items: Item[], toolCallId: string): string | null {
  for (const item of items) {
    if (item.kind !== "tool") continue;
    if (item.tool.toolCallId === toolCallId) return toolCallId;
    if (rootOf(item.tool.children, toolCallId)) return item.tool.toolCallId;
  }
  return null;
}

function parseClaudeMeta(meta: SessionUpdate["_meta"]) {
  return meta instanceof Object && "claudeCode" in meta ? ClaudeCodeMetaSchema.parse(meta) : {};
}

function parseTerminalMeta(meta: ToolCallUpdate["_meta"]) {
  return meta instanceof Object &&
    ("terminal_info" in meta ||
      "terminal_output" in meta ||
      "terminal_output_delta" in meta ||
      "terminal_exit" in meta)
    ? TerminalMetaSchema.parse(meta)
    : {};
}

function mergeTool(tool: ToolState, update: ToolCallUpdate, now: number): ToolState {
  const meta = parseClaudeMeta(update._meta);
  const term = parseTerminalMeta(update._meta);
  const status = term.terminal_exit?.exit_code ? "failed" : (update.status ?? tool.status);
  const rawInput = update.rawInput ?? tool.rawInput;
  const raw = update.rawOutput == null ? null : ToolOutputSchema.parse(update.rawOutput);
  const printed = term.terminal_output?.data ?? term.terminal_output_delta?.data;
  const output = raw ?? (printed === undefined ? tool.output : (tool.output ?? "") + printed);
  return {
    ...tool,
    title: update.title ?? tool.title,
    toolName: meta.toolName ?? update.name ?? tool.toolName,
    kind: update.kind ?? tool.kind,
    status,
    content: update.content ?? tool.content,
    locations: update.locations ?? tool.locations,
    rawInput,
    input: update.rawInput === undefined ? tool.input : ToolInputSchema.parse(rawInput),
    output,
    response: meta.toolResponse ?? tool.response,
    endedAt: tool.endedAt ?? (isSettled(status) ? now : null),
  };
}

function newTool(update: ToolCallUpdate, { now, timed }: Moment): ToolState {
  return mergeTool(
    {
      toolCallId: update.toolCallId,
      title: "",
      toolName: null,
      kind: "other",
      status: "pending",
      content: [],
      locations: [],
      rawInput: undefined,
      input: {},
      output: null,
      response: null,
      startedAt: now,
      endedAt: null,
      timed,
      children: [],
    },
    update,
    now,
  );
}

function updateItems(items: Item[], update: (item: Item) => Item) {
  let result = items;
  items.forEach((item, index) => {
    const next = update(item);
    if (next === item) return;
    if (result === items) result = items.slice();
    result[index] = next;
  });
  return result;
}

function mapTool(
  items: Item[],
  toolCallId: string,
  change: (tool: ToolState) => ToolState,
): Item[] {
  for (let i = items.length - 1; i >= 0; i -= 1) {
    const item = items[i];
    if (item?.kind !== "tool") continue;
    if (item.tool.toolCallId === toolCallId) {
      return items.with(i, { ...item, tool: change(item.tool) });
    }
    const children = mapTool(item.tool.children, toolCallId, change);
    if (children !== item.tool.children) {
      return items.with(i, { ...item, tool: { ...item.tool, children } });
    }
  }
  return items;
}

type Compaction = Extract<Item, { kind: "compaction" }>;

function upsertCompaction(
  items: Item[],
  id: string,
  now: number,
  change: (compaction: Compaction) => Compaction,
): Item[] {
  const index = items.findIndex((item) => item.kind === "compaction" && item.id === id);
  const found = items[index];
  if (found?.kind === "compaction") return items.with(index, change(found));
  return [
    ...closeThoughts(items, now),
    change({ kind: "compaction", id, status: "in_progress", summary: "", error: null }),
  ];
}

function applyToList(items: Item[], update: SessionUpdate, moment: Moment): Item[] {
  const { now } = moment;
  switch (update.sessionUpdate) {
    case "user_message_chunk":
      return appendUserChunk(items, update.content, update.messageId ?? null, now);
    case "agent_message_chunk":
      return appendText(
        items,
        "assistant",
        blockText(update.content),
        update.messageId ?? null,
        moment,
      );
    case "agent_thought_chunk":
      return appendText(items, "thought", blockText(update.content), null, moment);
    case "tool_call":
    case "tool_call_update": {
      const tool = newTool(update, moment);
      return [...closeThoughts(items, now), { kind: "tool", id: tool.toolCallId, tool }];
    }
    case "notice":
      return [
        ...closeThoughts(items, now),
        {
          kind: "notice",
          id: localId("notice"),
          severity: update.severity,
          title: update.title,
          description: update.description ?? null,
        },
      ];
    case "compaction_update":
      return upsertCompaction(items, update.compactionId, now, (c) => ({
        ...c,
        status: update.status,
        summary: update.summary ? update.summary.map(blockText).join("") : c.summary,
        error: update.error ?? c.error,
      }));
    case "compaction_summary_chunk":
      return upsertCompaction(items, update.compactionId, now, (c) => ({
        ...c,
        summary: c.summary + blockText(update.content),
      }));
    default:
      return items;
  }
}

function applyItems(items: Item[], update: SessionUpdate, moment: Moment): Item[] {
  if (update.sessionUpdate === "tool_call" || update.sessionUpdate === "tool_call_update") {
    const merged = mapTool(items, update.toolCallId, (tool) => mergeTool(tool, update, moment.now));
    if (merged !== items) return merged;
  }
  const parent = parseClaudeMeta(update._meta).parentToolUseId;
  if (parent) {
    const nested = mapTool(items, parent, (tool) => ({
      ...tool,
      children: applyToList(tool.children, update, moment),
    }));
    if (nested !== items) return nested;
  }
  return applyToList(items, update, moment);
}

function settleTools(items: Item[], now: number, background: ReadonlySet<string>): Item[] {
  return updateItems(items, (item) => {
    if (item.kind === "thought" && item.endedAt === null) return { ...item, endedAt: now };
    if (item.kind !== "tool") return item;
    const { tool } = item;
    const children = settleTools(tool.children, now, background);
    if (isSettled(tool.status) || background.has(tool.toolCallId) || isWorkflowCall(tool)) {
      return children === tool.children ? item : { ...item, tool: { ...tool, children } };
    }
    return { ...item, tool: { ...tool, children, status: "failed", endedAt: now } };
  });
}

function findTool(items: Item[], toolCallId: string): ToolState | null {
  for (let i = items.length - 1; i >= 0; i -= 1) {
    const item = items[i];
    if (item?.kind !== "tool") continue;
    if (item.tool.toolCallId === toolCallId) return item.tool;
    const nested = findTool(item.tool.children, toolCallId);
    if (nested) return nested;
  }
  return null;
}

function trackWorkflow(state: State, toolCallId: string, now: number): State {
  const tool = findTool(state.items, toolCallId);
  if (!tool || !isWorkflowCall(tool)) return state;
  const run = advanceWorkflow(state.workflows[toolCallId], tool, now);
  return { ...state, workflows: { ...state.workflows, [toolCallId]: run } };
}

function applyUpdate(state: State, update: SessionUpdate, now: number): State {
  switch (update.sessionUpdate) {
    case "plan":
      return { ...state, plan: update.entries };
    case "plan_update":
      return update.plan.type === "items" ? { ...state, plan: update.plan.entries } : state;
    case "plan_removed":
      return { ...state, plan: [] };
    case "available_commands_update":
      return { ...state, commands: update.availableCommands };
    case "config_option_update":
      return { ...state, configOptions: update.configOptions };
    case "current_mode_update":
      return {
        ...state,
        configOptions: state.configOptions.map((option) =>
          option.category === "mode" && option.type === "select"
            ? { ...option, currentValue: update.currentModeId }
            : option,
        ),
      };
    case "prompt_suggestions_update": {
      const text = (update.suggestions[0]?.prompt ?? []).map(blockText).join("").trim();
      return { ...state, suggestion: text || null };
    }
    case "usage_update":
      return { ...state, usage: { used: update.used, size: update.size } };
    default: {
      const items = applyItems(state.items, update, { now, timed: !state.replaying });
      if (items === state.items) return state;
      const affectsSwarms =
        update.sessionUpdate === "user_message_chunk" ||
        update.sessionUpdate === "tool_call" ||
        update.sessionUpdate === "tool_call_update" ||
        parseClaudeMeta(update._meta).parentToolUseId !== undefined;
      const next = { ...state, items, swarmItems: affectsSwarms ? items : state.swarmItems };
      return update.sessionUpdate === "tool_call" || update.sessionUpdate === "tool_call_update"
        ? trackWorkflow(next, update.toolCallId, now)
        : next;
    }
  }
}

function inheritedItems(messages: MainMessage[], from: string, now: number): Item[] {
  let items: Item[] = [];
  for (const message of messages) {
    if (message.type === "userMessage") {
      const { text, images } = message;
      items = [
        ...closeThoughts(items, now),
        { kind: "user", id: localId("user"), messageId: null, text, images },
      ];
    } else if (message.type === "bash" && message.result) {
      items.push({
        kind: "bash",
        id: message.id,
        command: message.command,
        result: message.result,
      });
    } else if (message.type === "update") {
      items = applyItems(items, message.update, { now, timed: false });
    } else if (message.type === "inherited") {
      items = [...items, ...inheritedItems(message.messages, message.from.name, now)];
    }
  }
  return [...settleTools(items, now, new Set()), { kind: "fork", id: localId("fork"), from }];
}

const TAB_ORDER: SidePanelTab[] = ["activity", "swarms", "pr"];

export function availableTabs(state: State) {
  return {
    activity: state.subagents.length > 0 || state.background.some((c) => c.endedAt === null),
    swarms: hasSwarms(state.swarmItems, state.subagents, state.workflows),
    pr: state.openPrs.length > 0,
  } satisfies Record<SidePanelTab, boolean>;
}

const hasPanelContent = (state: State) => Object.values(availableTabs(state)).some(Boolean);

function endTurn(state: State, now: number, stopped: boolean) {
  const prompt = state.items.findLast((item) => item.kind === "user");
  const turn = prompt && state.turns[prompt.id];
  if (!prompt || !turn || turn.endedAt !== null) return state.turns;
  return { ...state.turns, [prompt.id]: { ...turn, endedAt: now, stopped } };
}

export function reduce(state: State, message: MainMessage, now: number): State {
  switch (message.type) {
    case "connecting":
      return {
        ...(state.phase === "connecting" && state.agent?.id === message.agent.id
          ? state
          : initialState),
        phase: "connecting",
        favorites: state.favorites,
        routing: state.routing,
        today: state.today,
        report: state.report,
        limits: state.limits,
        showUsage: state.showUsage,
        connectors: state.connectors,
        agent: message.agent,
        connectingDetail: message.detail,
        queue: state.queue,
        switching: false,
        toast: state.toast,
        updateVersion: state.updateVersion,
        updateDismissed: state.updateDismissed,
      };
    case "catalog":
      return { ...state, catalog: message.models, loadingModels: message.loading };
    case "favorites":
      return { ...state, favorites: message.keys };
    case "modelFailed":
      return {
        ...state,
        routing: false,
        pendingModel: null,
        queue: [{ ...message.draft, recovered: true }, ...state.queue],
      };
    case "auth":
      return { ...state, phase: "auth", auth: message.auth };
    case "agents":
      return { ...state, agents: message.agents };
    case "connectors":
      return { ...state, connectors: message.state };
    case "spending":
      return message.report.days === 0
        ? { ...state, today: message.report }
        : { ...state, report: message.report };
    case "limits":
      return { ...state, limits: message.report };
    case "projects":
      loadProjectIconFont(message.iconFont);
      return { ...state, projects: message.projects ?? [], projectsProblem: message.problem };
    case "session":
      return {
        ...initialState,
        phase: "ready",
        favorites: state.favorites,
        routing: state.routing,
        today: state.today,
        report: state.report,
        limits: state.limits,
        showUsage: state.showUsage,
        connectors: state.connectors,
        agent: message.session.agent,
        signedOut: state.signedOut,
        account: state.account,
        session: message.session,
        configOptions: message.session.configOptions,
        commands: state.commands,
        updateVersion: state.updateVersion,
        updateDismissed: state.updateDismissed,
        draft: state.draft,
        queue: state.queue,
        replaying: message.session.loadingHistory,
      };
    case "historyLoaded":
      return { ...state, replaying: false };
    case "inherited": {
      const items = [...state.items, ...inheritedItems(message.messages, message.from.name, now)];
      return { ...state, items, swarmItems: items };
    }
    case "updateReady":
      return message.version === state.updateVersion
        ? state
        : { ...state, updateVersion: message.version, updateDismissed: false };
    case "restoreDrafts":
      return { ...state, queue: message.queue.map((draft) => ({ ...draft, recovered: true })) };
    case "draft":
      return { ...state, draft: message.text };
    case "celebrate":
      return { ...state, celebration: { id: now, pr: message.pr } };
    case "subagents": {
      const next = { ...state, subagents: message.subagents };
      return { ...next, sidePanelOpen: hasPanelContent(next) && state.sidePanelOpen };
    }
    case "background": {
      const next = { ...state, background: message.commands };
      return { ...next, sidePanelOpen: hasPanelContent(next) && state.sidePanelOpen };
    }
    case "sessions":
      return { ...state, pastSessions: message.sessions };
    case "signedOut":
      return {
        ...state,
        signedOut: true,
        account: null,
        pendingModel: state.pendingModel?.agent.id === state.agent?.id ? null : state.pendingModel,
      };
    case "account":
      return { ...state, signedOut: false, account: message.account };
    case "configOptions":
      return { ...state, configOptions: message.configOptions };
    case "bash": {
      const item: Item = {
        kind: "bash",
        id: message.id,
        command: message.command,
        result: message.result,
      };
      const items = message.result
        ? state.items.map((old) => (old.id === item.id ? item : old))
        : [...state.items, item];
      return { ...state, items, swarmItems: items, bashRunning: !message.result };
    }
    case "userMessage": {
      const id = localId("user");
      const items: Item[] = [
        ...closeThoughts(state.items, now),
        { kind: "user", id, messageId: null, text: message.text, images: message.images },
      ];
      return {
        ...state,
        pendingModel: null,
        routing: false,
        turns: {
          ...endTurn(state, now, false),
          [id]: { startedAt: now, endedAt: null, stopped: false },
        },
        items,
        swarmItems: items,
      };
    }
    case "update":
      return applyUpdate(state, message.update, now);
    case "permissionRequest":
      return {
        ...state,
        permissions: [
          ...state.permissions,
          { requestId: message.requestId, toolCall: message.toolCall, options: message.options },
        ],
      };
    case "permissionClosed": {
      const closed = state.permissions.find((request) => request.requestId === message.requestId);
      if (!closed) return state;
      const items = mapTool(state.items, closed.toolCall.toolCallId, (tool) =>
        tool.endedAt === null ? { ...tool, startedAt: now } : tool,
      );
      return {
        ...state,
        permissions: state.permissions.filter((request) => request !== closed),
        items,
        swarmItems: items === state.items ? state.swarmItems : items,
      };
    }
    case "question":
      return { ...state, questions: [...state.questions, message.question] };
    case "questionClosed": {
      const questions = state.questions.filter((q) => q.requestId !== message.requestId);
      return questions.length === state.questions.length ? state : { ...state, questions };
    }
    case "turnStarted":
      return message.sessionId !== state.session?.sessionId
        ? state
        : {
            ...state,
            running: true,
            turnStartedAt: state.running ? state.turnStartedAt : now,
            suggestion: null,
          };
    case "turnEnded": {
      if (message.sessionId !== state.session?.sessionId) return state;
      const items = settleTools(state.items, now, new Set(state.background.map((c) => c.id)));
      return {
        ...state,
        running: false,
        turnStartedAt: null,
        turns: endTurn(state, now, message.stopReason === "cancelled"),
        items,
        swarmItems: items === state.items ? state.swarmItems : items,
      };
    }
    case "error":
      return message.fatal
        ? {
            ...state,
            phase: "failed",
            failure: message.message,
            running: false,
            turnStartedAt: null,
            switching: false,
          }
        : {
            ...state,
            switching: false,
            items: [
              ...closeThoughts(state.items, now),
              { kind: "error", id: localId("error"), message: message.message },
            ],
          };
    case "workflowRun":
      return {
        ...state,
        workflows: {
          ...state.workflows,
          [message.toolCallId]: applyReport(state.workflows[message.toolCallId], message.report),
        },
      };
    case "toast":
    case "backgroundTask":
    case "backgroundTaskEnded":
    case "selfTurnEnded":
      return state;
  }
}

const NOTIFY_INTERVAL_MS = 80;

function recoveryNotice(queue: Draft[]) {
  return queue.some((draft) => draft.unconfirmed)
    ? "Delivery uncertain. Check the conversation before resending."
    : queue.length
      ? "Restored drafts. Choose Send now to send each one."
      : "Reconnected";
}

export function createStore(bridge: Bridge, backup?: (drafts: Draft[]) => void) {
  let inFlight: Draft[] = [];
  let state = initialState;
  let parked: State | null = null;
  let notifyTimer: number | null = null;
  let toastTimer: number | null = null;
  const listeners = new Set<() => void>();
  let afterTurn: Draft | null = null;

  const saveDrafts = () => backup?.([...inFlight, ...state.queue]);
  const send = (message: UiMessage) => {
    if (backup && (message.type === "prompt" || message.type === "steer")) {
      inFlight.push({ text: message.text, images: message.images, unconfirmed: true });
      saveDrafts();
    }
    bridge.send(message);
  };
  const sendDraft = (draft: Draft) =>
    send({ type: "prompt", text: draft.text, images: draft.images });

  const notify = () => {
    if (notifyTimer !== null) window.clearTimeout(notifyTimer);
    notifyTimer = null;
    for (const listener of listeners) listener();
  };
  const set = (next: State, immediate = false) => {
    if (next === state) return;
    const changed = state.queue !== next.queue;
    state = next;
    if (changed) saveDrafts();
    if (parked) return;
    if (immediate) return notify();
    if (notifyTimer === null) {
      notifyTimer = window.setTimeout(notify, NOTIFY_INTERVAL_MS);
    }
  };
  const patch = (p: Partial<State>) => set({ ...state, ...p }, true);

  function showToast(toast: string) {
    patch({ toast });
    if (toastTimer) window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(() => patch({ toast: null }), 1800);
  }

  function switchTo(message: UiMessage) {
    if (state.running) send({ type: "cancel" });
    patch({ switching: true });
    send(message);
  }

  function sendNow(draft: Draft, queue = state.queue) {
    if (state.routing) return;
    if (state.switching) patch({ queue: [...queue, draft] });
    else if (state.pendingModel && !state.running) {
      const model = state.pendingModel;
      patch({ queue, routing: true });
      send({ type: "prompt", model, text: draft.text, images: draft.images });
    } else if (!state.running) {
      patch({ queue });
      sendDraft(draft);
    } else if (state.session?.features.steer) {
      patch({ queue });
      send({ type: "steer", text: draft.text, images: draft.images });
    } else {
      patch({ queue: [draft, ...queue] });
      showToast(`${state.agent?.name ?? "The agent"} takes it after this turn`);
    }
  }

  bridge.subscribe((message) => {
    if (message.type === "modelFailed") {
      inFlight.shift();
      showToast("Model unavailable. Your message is saved in the queue.");
    }
    if (message.type === "restoreDrafts") showToast(recoveryNotice(message.queue));
    if (message.type === "toast") return showToast(message.text);
    const first = inFlight[0];
    if (
      first &&
      message.type === "userMessage" &&
      message.text === first.text &&
      message.images.length === first.images.length &&
      message.images.every(
        (image, index) =>
          image.data === first.images[index]?.data &&
          image.mimeType === first.images[index]?.mimeType,
      )
    ) {
      inFlight.shift();
      saveDrafts();
    }
    const before = state;
    set(reduce(state, message, Date.now()));
    if (message.type === "session") afterTurn = null;
    if (message.type !== "turnEnded" || !before.running || state.running) return;
    if (afterTurn) {
      const draft = afterTurn;
      afterTurn = null;
      if (!state.switching) sendDraft(draft);
      return;
    }
    if (message.stopReason === "cancelled" || state.switching) return;
    const [next, ...rest] = state.queue;
    if (!next || next.recovered) return;
    patch({ queue: rest });
    sendDraft(next);
  });
  send({ type: "ready" });

  const actions = {
    runBash: (command: string) => send({ type: "runBash", command }),
    cancelBash: () => send({ type: "cancelBash" }),
    send(draft: Draft, { now = false } = {}) {
      if (state.routing) return;
      if (state.pendingModel && !state.running && !state.switching) return sendNow(draft);
      if (state.phase !== "ready") return;
      if ((state.running || state.switching) && !now) patch({ queue: [...state.queue, draft] });
      else sendNow(draft);
    },
    unqueue: (index: number) => patch({ queue: state.queue.filter((_, i) => i !== index) }),
    sendQueuedNow(index: number) {
      const draft = state.queue[index];
      if (draft && !state.switching && (state.phase === "ready" || state.pendingModel))
        sendNow(
          { text: draft.text, images: draft.images },
          state.queue.filter((_, i) => i !== index),
        );
    },
    cancel: () => {
      if (state.running) send({ type: "cancel" });
    },
    answerPermission(requestId: string, optionId: string | null, feedback = "") {
      if (feedback.trim()) afterTurn = { text: feedback.trim(), images: [] };
      send({ type: "permission", requestId, optionId });
    },
    answerQuestion: (requestId: string, answer: QuestionAnswer) =>
      send({ type: "answer", requestId, answer }),
    setConfig: (configId: string, value: string | boolean) =>
      send({ type: "setConfig", configId, value }),

    setDrawing(drawing: Drawing) {
      send({ type: "setDrawing", drawing });
      showToast(drawing === "patches" ? "Drawing changed areas only" : "Drawing in tiles");
    },
    newSession: () => switchTo({ type: "newSession" }),
    listSessions() {
      patch({ pastSessions: null });
      send({ type: "listSessions" });
    },
    resume: (sessionId: string) => switchTo({ type: "resume", sessionId }),
    loadSpending(range: import("../shared/spending").RequestRange) {
      send({ type: "loadSpending", range });
    },
    loadLimits(force?: boolean) {
      send({ type: "loadLimits", force });
    },
    setUsageOpen(showUsage: boolean) {
      patch({ showUsage });
    },
    listProjects() {
      patch({ projects: null, projectsProblem: null });
      send({ type: "listProjects" });
    },
    openProject: (projectId: string) => send({ type: "openProject", projectId }),
    checkConnectors: () => send({ type: "checkConnectors" }),
    updateConnector: (agentId: string) => send({ type: "updateConnector", agentId }),
    listAgents() {
      patch({ agents: null });
      send({ type: "listAgents" });
    },
    listModels: () => send({ type: "listModels" }),
    favorite: (key: string, enabled: boolean) => send({ type: "favorite", key, enabled }),
    pickModel: (pendingModel: ModelChoice | null) => patch({ pendingModel }),
    fork(agentId: string) {
      if (!canFork(state.items)) return showToast("Nothing to fork yet");
      const handoff = handoffText(state.items, state.agent?.name ?? "the agent");
      send({ type: "fork", agentId, handoff });
    },
    authenticate: (methodId: string) => send({ type: "authenticate", methodId }),
    retryAuth: () => send({ type: "retryAuth" }),
    copy(text: string, label = "Copied") {
      send({ type: "copy", text });
      showToast(label);
    },
    focusSubagent: (id: string) => send({ type: "focusSubagent", id }),
    openLink(url: string) {
      const pr = parsePullRequestUrl(url);
      if (pr) {
        const key = prKey(pr);
        const exists = state.openPrs.some((existing) => prKey(existing) === key);
        patch({
          openPrs: exists ? state.openPrs : [...state.openPrs, pr],
          openPr: pr,
          sidePanelOpen: true,
          sidePanelTab: "pr",
        });
        return;
      }
      send({ type: "openLink", url });
    },
    openSidePanel(tab?: SidePanelTab) {
      const available = availableTabs(state);
      const nextTab =
        tab && available[tab]
          ? tab
          : available[state.sidePanelTab]
            ? state.sidePanelTab
            : TAB_ORDER.find((t) => available[t]);
      if (!nextTab) return;
      patch({
        sidePanelOpen: true,
        sidePanelTab: nextTab,
        openPr: nextTab === "pr" ? (state.openPr ?? state.openPrs[0] ?? null) : state.openPr,
      });
    },
    closeSidePanel: () => patch({ sidePanelOpen: false }),
    toggleSidePanel() {
      if (state.sidePanelOpen) patch({ sidePanelOpen: false });
      else actions.openSidePanel();
    },
    setSidePanelTab(tab: SidePanelTab) {
      if (!availableTabs(state)[tab]) return;
      patch({
        sidePanelTab: tab,
        openPr: tab === "pr" ? (state.openPr ?? state.openPrs[0] ?? null) : state.openPr,
      });
    },
    selectSwarm: (id: string) => patch({ swarm: id, sidePanelOpen: true, sidePanelTab: "swarms" }),
    selectPr(key: string) {
      const found = state.openPrs.find((ref) => prKey(ref) === key);
      if (!found) return;
      patch({ openPr: found, sidePanelTab: "pr", sidePanelOpen: true });
    },
    setPrState(ref: PullRequestRef, prState: PrTabState) {
      const key = prKey(ref);
      if (state.prStates[key] === prState) return;
      patch({ prStates: { ...state.prStates, [key]: prState } });
    },
    closePr(key?: string) {
      const targetKey = key ?? (state.openPr ? prKey(state.openPr) : null);
      if (!targetKey) return;
      const index = state.openPrs.findIndex((ref) => prKey(ref) === targetKey);
      if (index === -1) return;
      const openPrs = state.openPrs.filter((_, i) => i !== index);
      const { [targetKey]: _removed, ...prStates } = state.prStates;
      const closedActive = state.openPr !== null && prKey(state.openPr) === targetKey;
      const nextPr = closedActive ? (openPrs[index] ?? openPrs[index - 1] ?? null) : state.openPr;
      const available = availableTabs({ ...state, openPrs });
      const fallback = TAB_ORDER.find((t) => available[t]) ?? "activity";
      patch({
        openPrs,
        openPr: nextPr,
        prStates,
        sidePanelTab: nextPr ? state.sidePanelTab : fallback,
        sidePanelOpen: hasPanelContent({ ...state, openPrs }) && state.sidePanelOpen,
      });
    },
    takeDraft() {
      const { draft } = state;
      if (draft !== null) patch({ draft: null });
      return draft;
    },
    restart() {
      if (state.running) return showToast("Wait for the current turn to finish before restarting.");
      send({ type: "restart" });
    },
    dismissUpdate: () => patch({ updateDismissed: true }),
    endCelebration: () => patch({ celebration: null }),
    quit: () => send({ type: "quit" }),
  };

  return {
    actions,
    recover(messages: readonly MainMessage[], queue: Draft[] = [...inFlight, ...state.queue]) {
      inFlight = [];
      const now = Date.now();
      const snapshot = messages.reduce((s, message) => reduce(s, message, now), {
        ...initialState,
        updateVersion: state.updateVersion,
        updateDismissed: state.updateDismissed,
      });
      afterTurn = null;
      const same = state.session?.sessionId === snapshot.session?.sessionId;
      const restored = {
        ...snapshot,
        queue: queue.map((draft) => ({ ...draft, recovered: true })),
      };
      if (same && state.session) {
        if (snapshot.running && state.turnStartedAt !== null)
          restored.turnStartedAt = state.turnStartedAt;
        restored.openPrs = state.openPrs;
        restored.openPr = state.openPr;
        restored.prStates = state.prStates;
        restored.sidePanelOpen = state.sidePanelOpen;
        restored.sidePanelTab = state.sidePanelTab;
      }
      set(restored);
      showToast(recoveryNotice(queue));
    },
    getState: () => state,
    view: () => parked ?? state,
    park(hidden: boolean) {
      if (hidden === (parked !== null)) return;
      parked = hidden ? state : null;
      if (!hidden) notify();
    },
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
}

export type Store = ReturnType<typeof createStore>;

let store: Store | null = null;
export function installStore(created: Store) {
  store = created;
}

const currentStore = () => {
  if (!store) throw new Error("The store is used before it is installed.");
  return store;
};

export function useAppState<Selected>(select: (state: State) => Selected) {
  const active = currentStore();
  return useSyncExternalStore(active.subscribe, () => select(active.view()));
}

export const useActions = () => currentStore().actions;
