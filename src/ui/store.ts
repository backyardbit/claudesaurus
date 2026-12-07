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
import {
  ClaudeCodeMetaSchema,
  TerminalMetaSchema,
  type ToolInput,
  ToolInputSchema,
  ToolOutputSchema,
  type ToolResponse,
} from "../shared/meta";
import type {
  AccountInfo,
  AgentChoice,
  AgentIdentity,
  AuthRequest,
  BackgroundCommand,
  Bridge,
  Drawing,
  MainMessage,
  PastSession,
  PromptImage,
  Question,
  QuestionAnswer,
  SessionInfo,
  SubagentInfo,
} from "../shared/protocol";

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
  | { kind: "error"; id: string; message: string };

export type TurnTime = { startedAt: number; endedAt: number | null; stopped: boolean };

export type PermissionRequest = {
  requestId: string;
  toolCall: ToolCallUpdate;
  options: PermissionOption[];
};

export type Draft = { text: string; images: PromptImage[] };

export type Usage = { used: number; size: number };

export type State = {
  phase: "connecting" | "auth" | "ready" | "failed";
  failure: string | null;
  agent: AgentIdentity | null;
  connectingDetail: string | null;
  auth: AuthRequest | null;
  session: SessionInfo | null;
  account: AccountInfo | null;
  configOptions: SessionConfigOption[];
  items: Item[];
  turns: Record<string, TurnTime>;
  running: boolean;
  turnStartedAt: number | null;
  queue: Draft[];
  switching: boolean;
  plan: PlanEntry[];
  permissions: PermissionRequest[];
  questions: Question[];
  suggestion: string | null;
  usage: Usage | null;
  commands: AvailableCommand[];
  pastSessions: PastSession[] | null;
  agents: AgentChoice[] | null;
  replaying: boolean;
  updateVersion: string | null;
  updateDismissed: boolean;
  draft: string | null;
  toast: string | null;
  celebration: Celebration | null;
  subagents: SubagentInfo[];
  background: BackgroundCommand[];
};

export type Celebration = { id: number; pr: number | null };

export const initialState: State = {
  phase: "connecting",
  failure: null,
  agent: null,
  connectingDetail: null,
  auth: null,
  session: null,
  account: null,
  configOptions: [],
  items: [],
  turns: {},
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
  replaying: false,
  updateVersion: null,
  updateDismissed: false,
  draft: null,
  toast: null,
  celebration: null,
  subagents: [],
  background: [],
};

let nextId = 0;
function localId(prefix: string) {
  nextId += 1;
  return `${prefix}-${nextId}`;
}

function blockText(block: ContentBlock) {
  if (block.type === "text") return block.text;
  if (block.type === "resource_link") return `[${block.title ?? block.name}](${block.uri})`;
  return "";
}

function closeThoughts(items: Item[], now: number) {
  const last = items.at(-1);
  if (last?.kind !== "thought" || last.endedAt !== null) return items;
  return [...items.slice(0, -1), { ...last, endedAt: now }];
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
  if (kind === "assistant" && last?.kind === "assistant" && last.messageId === messageId) {
    return [...items.slice(0, -1), { ...last, text: last.text + text }];
  }
  if (kind === "thought" && last?.kind === "thought" && last.endedAt === null) {
    return [...items.slice(0, -1), { ...last, text: last.text + text }];
  }
  const closed = closeThoughts(items, now);
  if (kind === "assistant") {
    return [...closed, { kind, id: localId("assistant"), messageId, text }];
  }
  return [...closed, { kind, id: localId("thought"), text, startedAt: now, endedAt: null, timed }];
}

function appendUserChunk(
  items: Item[],
  block: ContentBlock,
  messageId: string | null,
  now: number,
) {
  const image = block.type === "image" ? { data: block.data, mimeType: block.mimeType } : null;
  const text = blockText(block);
  const last = items.at(-1);
  if (last?.kind === "user" && last.messageId === messageId && messageId !== null) {
    const images = image ? [...last.images, image] : last.images;
    return [...items.slice(0, -1), { ...last, text: last.text + text, images }];
  }
  if (!image && !text.trim()) return items;
  const user: Item = {
    kind: "user",
    id: localId("user"),
    messageId,
    text: text.trimStart(),
    images: image ? [image] : [],
  };
  return [...closeThoughts(items, now), user];
}

function isSettled(status: ToolCallStatus) {
  return status === "completed" || status === "failed";
}

export function rootOf(items: Item[], toolCallId: string): string | null {
  for (const item of items) {
    if (item.kind !== "tool") continue;
    if (item.tool.toolCallId === toolCallId) return toolCallId;
    if (rootOf(item.tool.children, toolCallId)) return item.tool.toolCallId;
  }
  return null;
}

function mergeOutput(
  tool: ToolState,
  update: ToolCallUpdate,
  meta: ReturnType<typeof TerminalMetaSchema.parse>,
) {
  const raw = update.rawOutput == null ? null : ToolOutputSchema.parse(update.rawOutput);
  if (raw !== null) return raw;
  const printed = meta.terminal_output?.data ?? meta.terminal_output_delta?.data;
  return printed === undefined ? tool.output : (tool.output ?? "") + printed;
}

function mergeTool(tool: ToolState, update: ToolCallUpdate, now: number): ToolState {
  const meta = ClaudeCodeMetaSchema.parse(update._meta);
  const terminalMeta = TerminalMetaSchema.parse(update._meta);
  const status = terminalMeta.terminal_exit?.exit_code ? "failed" : (update.status ?? tool.status);
  const rawInput = update.rawInput ?? tool.rawInput;
  return {
    ...tool,
    title: update.title ?? tool.title,
    toolName: meta.toolName ?? update.name ?? tool.toolName,
    kind: update.kind ?? tool.kind,
    status,
    content: update.content ?? tool.content,
    locations: update.locations ?? tool.locations,
    rawInput,
    input: ToolInputSchema.parse(rawInput),
    output: mergeOutput(tool, update, terminalMeta),
    response: meta.toolResponse ?? tool.response,
    endedAt: tool.endedAt ?? (isSettled(status) ? now : null),
  };
}

function newTool(update: ToolCallUpdate, { now, timed }: Moment): ToolState {
  const blank: ToolState = {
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
  };
  return mergeTool(blank, update, now);
}

function mapTool(
  items: Item[],
  toolCallId: string,
  change: (tool: ToolState) => ToolState,
): Item[] {
  let changed = false;
  const next = items.map((item) => {
    if (item.kind !== "tool") return item;
    if (item.tool.toolCallId === toolCallId) {
      changed = true;
      return { ...item, tool: change(item.tool) };
    }
    const children = mapTool(item.tool.children, toolCallId, change);
    if (children === item.tool.children) return item;
    changed = true;
    return { ...item, tool: { ...item.tool, children } };
  });
  return changed ? next : items;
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
      const merged = mapTool(items, update.toolCallId, (tool) => mergeTool(tool, update, now));
      if (merged !== items) return merged;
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
      return upsertCompaction(items, update.compactionId, now, (compaction) => ({
        ...compaction,
        status: update.status,
        summary: update.summary ? update.summary.map(blockText).join("") : compaction.summary,
        error: update.error ?? compaction.error,
      }));
    case "compaction_summary_chunk":
      return upsertCompaction(items, update.compactionId, now, (compaction) => ({
        ...compaction,
        summary: compaction.summary + blockText(update.content),
      }));
    default:
      return items;
  }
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
  const started: Compaction = {
    kind: "compaction",
    id,
    status: "in_progress",
    summary: "",
    error: null,
  };
  return [...closeThoughts(items, now), change(started)];
}

function suggestionText(
  update: Extract<SessionUpdate, { sessionUpdate: "prompt_suggestions_update" }>,
) {
  const text = (update.suggestions[0]?.prompt ?? []).map(blockText).join("").trim();
  return text === "" ? null : text;
}

function applyItems(items: Item[], update: SessionUpdate, moment: Moment): Item[] {
  if (update.sessionUpdate === "tool_call" || update.sessionUpdate === "tool_call_update") {
    const merged = mapTool(items, update.toolCallId, (tool) => mergeTool(tool, update, moment.now));
    if (merged !== items) return merged;
  }
  const parent = ClaudeCodeMetaSchema.parse(update._meta).parentToolUseId;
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
  return items.map((item) => {
    if (item.kind === "thought" && item.endedAt === null) return { ...item, endedAt: now };
    if (item.kind !== "tool") return item;
    const { tool } = item;
    const children = settleTools(tool.children, now, background);
    if (isSettled(tool.status) || background.has(tool.toolCallId)) {
      return { ...item, tool: { ...tool, children } };
    }
    return { ...item, tool: { ...tool, children, status: "failed", endedAt: now } };
  });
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
    case "prompt_suggestions_update":
      return { ...state, suggestion: suggestionText(update) };
    case "usage_update":
      return {
        ...state,
        usage: { used: update.used, size: update.size },
      };
    default: {
      const items = applyItems(state.items, update, { now, timed: !state.replaying });
      return items === state.items ? state : { ...state, items };
    }
  }
}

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
        agent: message.agent,
        connectingDetail: message.detail,
        queue: state.queue,
        switching: false,
        toast: state.toast,
        updateVersion: state.updateVersion,
        updateDismissed: state.updateDismissed,
      };
    case "auth":
      return { ...state, phase: "auth", auth: message.auth };
    case "agents":
      return { ...state, agents: message.agents };
    case "session":
      return {
        ...initialState,
        phase: "ready",
        agent: message.session.agent,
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
    case "updateReady":
      if (message.version === state.updateVersion) return state;
      return { ...state, updateVersion: message.version, updateDismissed: false };
    case "draft":
      return { ...state, draft: message.text };
    case "toast":
      return state;
    case "celebrate":
      return { ...state, celebration: { id: now, pr: message.pr } };
    case "subagents":
      return { ...state, subagents: message.subagents };
    case "background":
      return { ...state, background: message.commands };
    case "backgroundTask":
    case "backgroundTaskEnded":
    case "selfTurnEnded":
      return state;
    case "sessions":
      return { ...state, pastSessions: message.sessions };
    case "account":
      return { ...state, account: message.account };
    case "configOptions":
      return { ...state, configOptions: message.configOptions };
    case "userMessage": {
      const id = localId("user");
      return {
        ...state,
        turns: {
          ...endTurn(state, now, false),
          [id]: { startedAt: now, endedAt: null, stopped: false },
        },
        items: [
          ...closeThoughts(state.items, now),
          { kind: "user", id, messageId: null, text: message.text, images: message.images },
        ],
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
      return {
        ...state,
        permissions: state.permissions.filter((request) => request !== closed),
        items: mapTool(state.items, closed.toolCall.toolCallId, (tool) =>
          tool.endedAt === null ? { ...tool, startedAt: now } : tool,
        ),
      };
    }
    case "question":
      return { ...state, questions: [...state.questions, message.question] };
    case "questionClosed": {
      const questions = state.questions.filter(
        (question) => question.requestId !== message.requestId,
      );
      return questions.length === state.questions.length ? state : { ...state, questions };
    }
    case "turnStarted":
      if (message.sessionId !== state.session?.sessionId) return state;
      return {
        ...state,
        running: true,
        turnStartedAt: state.running ? state.turnStartedAt : now,
        suggestion: null,
      };
    case "turnEnded":
      if (message.sessionId !== state.session?.sessionId) return state;
      return {
        ...state,
        running: false,
        turnStartedAt: null,
        turns: endTurn(state, now, message.stopReason === "cancelled"),
        items: settleTools(
          state.items,
          now,
          new Set(state.background.map((command) => command.id)),
        ),
      };
    case "error":
      if (message.fatal) {
        return {
          ...state,
          phase: "failed",
          failure: message.message,
          running: false,
          turnStartedAt: null,
          switching: false,
        };
      }
      return {
        ...state,
        switching: false,
        items: [
          ...closeThoughts(state.items, now),
          { kind: "error", id: localId("error"), message: message.message },
        ],
      };
  }
}

const NOTIFY_INTERVAL_MS = 80;

export function createStore(bridge: Bridge) {
  let state = initialState;
  let notifyTimer: number | null = null;
  let toastTimer: number | null = null;
  const listeners = new Set<() => void>();
  let afterTurn: Draft | null = null;

  function notify() {
    notifyTimer = null;
    for (const listener of listeners) listener();
  }

  function set(next: State) {
    if (next === state) return;
    state = next;
    if (notifyTimer === null) notifyTimer = window.setTimeout(notify, NOTIFY_INTERVAL_MS);
  }

  function sendDraft(draft: Draft) {
    bridge.send({ type: "prompt", text: draft.text, images: draft.images });
  }

  bridge.subscribe((message) => {
    if (message.type === "toast") {
      showToast(message.text);
      return;
    }
    const before = state;
    set(reduce(state, message, Date.now()));
    if (message.type === "session") afterTurn = null;
    if (message.type === "turnEnded" && before.running && !state.running && afterTurn) {
      const draft = afterTurn;
      afterTurn = null;
      if (!state.switching) sendDraft(draft);
      return;
    }
    if (
      message.type !== "turnEnded" ||
      message.stopReason === "cancelled" ||
      !before.running ||
      state.running ||
      state.switching
    ) {
      return;
    }
    const [next, ...rest] = state.queue;
    if (!next) return;
    set({ ...state, queue: rest });
    sendDraft(next);
  });
  bridge.send({ type: "ready" });

  function showToast(toast: string) {
    set({ ...state, toast });
    if (toastTimer) window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(() => set({ ...state, toast: null }), 1800);
  }

  function switchAway() {
    if (state.running) bridge.send({ type: "cancel" });
    set({ ...state, switching: true });
  }

  function sendNow(draft: Draft) {
    if (state.switching) set({ ...state, queue: [...state.queue, draft] });
    else if (!state.running) sendDraft(draft);
    else if (state.session?.features.steer) {
      bridge.send({ type: "steer", text: draft.text, images: draft.images });
    } else {
      set({ ...state, queue: [draft, ...state.queue] });
      showToast(`${state.agent?.name ?? "The agent"} takes it after this turn`);
    }
  }

  const actions = {
    send(draft: Draft, { now = false } = {}) {
      if (state.phase !== "ready") return;
      if ((state.running || state.switching) && !now) {
        set({ ...state, queue: [...state.queue, draft] });
      } else sendNow(draft);
    },
    unqueue(index: number) {
      set({ ...state, queue: state.queue.filter((_, position) => position !== index) });
    },
    sendQueuedNow(index: number) {
      const draft = state.queue[index];
      if (!draft || state.switching) return;
      if (state.running && !state.session?.features.steer) {
        set({
          ...state,
          queue: [draft, ...state.queue.filter((_, position) => position !== index)],
        });
        showToast(`${state.agent?.name ?? "The agent"} takes it after this turn`);
        return;
      }
      set({ ...state, queue: state.queue.filter((_, position) => position !== index) });
      sendNow(draft);
    },
    cancel() {
      if (state.running) bridge.send({ type: "cancel" });
    },
    answerPermission(requestId: string, optionId: string | null, feedback = "") {
      if (feedback.trim() !== "") afterTurn = { text: feedback.trim(), images: [] };
      bridge.send({ type: "permission", requestId, optionId });
    },
    answerQuestion(requestId: string, answer: QuestionAnswer) {
      bridge.send({ type: "answer", requestId, answer });
    },
    setConfig(configId: string, value: string | boolean) {
      bridge.send({ type: "setConfig", configId, value });
    },
    setDrawing(drawing: Drawing) {
      bridge.send({ type: "setDrawing", drawing });
      showToast(drawing === "patches" ? "Drawing changed areas only" : "Drawing in tiles");
    },
    newSession() {
      switchAway();
      bridge.send({ type: "newSession" });
    },
    listSessions() {
      set({ ...state, pastSessions: null });
      bridge.send({ type: "listSessions" });
    },
    resume(sessionId: string) {
      switchAway();
      bridge.send({ type: "resume", sessionId });
    },
    listAgents() {
      set({ ...state, agents: null });
      bridge.send({ type: "listAgents" });
    },
    switchAgent(agentId: string) {
      switchAway();
      bridge.send({ type: "switchAgent", agentId });
    },
    authenticate(methodId: string) {
      bridge.send({ type: "authenticate", methodId });
    },
    retryAuth() {
      bridge.send({ type: "retryAuth" });
    },
    copy(text: string, label = "Copied") {
      bridge.send({ type: "copy", text });
      showToast(label);
    },
    focusSubagent(id: string) {
      bridge.send({ type: "focusSubagent", id });
    },
    openLink(url: string) {
      bridge.send({ type: "openLink", url });
    },
    takeDraft() {
      const { draft } = state;
      if (draft !== null) set({ ...state, draft: null });
      return draft;
    },
    restart() {
      if (state.running) bridge.send({ type: "cancel" });
      bridge.send({ type: "restart" });
    },
    dismissUpdate() {
      set({ ...state, updateDismissed: true });
    },
    endCelebration() {
      set({ ...state, celebration: null });
    },
    quit() {
      bridge.send({ type: "quit" });
    },
  };

  return {
    actions,
    getState: () => state,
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

function currentStore() {
  if (!store) throw new Error("The store is used before it is installed.");
  return store;
}

export function useAppState<Selected>(select: (state: State) => Selected) {
  const active = currentStore();
  return useSyncExternalStore(active.subscribe, () => select(active.getState()));
}

export function useActions() {
  return currentStore().actions;
}
