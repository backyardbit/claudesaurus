import type { SessionUpdate, ToolCallStatus } from "@agentclientprotocol/sdk";
import { expect, test, vi } from "vitest";
import type { Bridge, MainMessage, PromptImage, UiMessage } from "../shared/protocol";
import { foldedItems, loosePermissions, splitTurns } from "./components/Timeline";
import {
  createStore,
  type Item,
  initialState,
  type PermissionRequest,
  reduce,
  type State,
} from "./store";

function seeded(seed: number) {
  let state = seed;
  return (below: number) => {
    state = (state * 1103515245 + 12345) % 2147483648;
    return Math.floor((state / 2147483648) * below);
  };
}

type Pick = ReturnType<typeof seeded>;

const STATUSES: ToolCallStatus[] = ["pending", "in_progress", "completed", "failed"];

function session(steer: boolean): MainMessage {
  return {
    type: "session",
    session: {
      sessionId: "s",
      cwd: "/w",
      agent: { id: "claude-acp", name: "Claude" },
      agentVersion: "1",
      features: { resume: true, steer, systemPrompt: true, embeddedContext: true },
      configOptions: [],
      loadingHistory: false,
    },
  };
}

function update(sessionUpdate: SessionUpdate, parent: string | null): MainMessage {
  if (parent === null) return { type: "update", update: sessionUpdate };
  return {
    type: "update",
    update: { ...sessionUpdate, _meta: { claudeCode: { parentToolUseId: parent } } },
  };
}

function toolCall(id: string, status: ToolCallStatus | null, parent: string | null) {
  const call: SessionUpdate = { sessionUpdate: "tool_call", toolCallId: id, title: id };
  return update(status === null ? call : { ...call, status }, parent);
}

function thought(parent: string | null) {
  return update(
    { sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "hm" } },
    parent,
  );
}

const userMessage: MainMessage = { type: "userMessage", text: "go", images: [] };
const turnStarted: MainMessage = { type: "turnStarted", sessionId: "s" };
const turnEnded: MainMessage = { type: "turnEnded", sessionId: "s", stopReason: "end_turn" };
const failure: MainMessage = { type: "error", fatal: false, message: "boom" };

function randomMessage(pick: Pick): MainMessage {
  const parent = pick(3) === 0 ? `t${pick(4)}` : null;
  const kind = pick(10);
  if (kind === 0) return userMessage;
  if (kind === 9) return turnStarted;
  if (kind === 1) {
    return update(
      {
        sessionUpdate: "agent_message_chunk",
        messageId: `m${pick(2)}`,
        content: { type: "text", text: pick(5) === 0 ? "" : "a" },
      },
      parent,
    );
  }
  if (kind === 2) return thought(parent);
  if (kind === 3 || kind === 4) {
    const status = pick(5) === 0 ? null : (STATUSES[pick(STATUSES.length)] ?? null);
    return toolCall(`t${pick(4)}`, status, parent);
  }
  if (kind === 5) {
    return update({ sessionUpdate: "notice", severity: "info", title: "note" }, parent);
  }
  if (kind === 6) {
    return update(
      {
        sessionUpdate: "user_message_chunk",
        messageId: pick(2) === 0 ? null : `u${pick(2)}`,
        content: { type: "text", text: pick(3) === 0 ? " " : "hi" },
      },
      parent,
    );
  }
  if (kind === 7) return turnEnded;
  return failure;
}

function play(messages: MainMessage[], from: State = reduce(initialState, session(true), 0)) {
  return messages.reduce((state, message, index) => reduce(state, message, 1000 + index), from);
}

function traces() {
  return Array.from({ length: 300 }, (_, seed) => {
    const pick = seeded(seed + 1);
    return Array.from({ length: 1 + pick(40) }, () => randomMessage(pick));
  });
}

function everyItem(items: Item[]): Item[] {
  return items.flatMap((item) =>
    item.kind === "tool" ? [item, ...everyItem(item.tool.children)] : [item],
  );
}

function openThoughts(items: Item[]) {
  return everyItem(items).filter((item) => item.kind === "thought" && item.endedAt === null).length;
}

function toolIds(items: Item[]) {
  return everyItem(items).flatMap((item) => (item.kind === "tool" ? [item.tool.toolCallId] : []));
}

function permission(toolCallId: string): PermissionRequest {
  return { requestId: `p-${toolCallId}`, toolCall: { toolCallId }, options: [] };
}

function promptDrawn(items: Item[], request: PermissionRequest) {
  const under = toolIds(items).filter((id) => id === request.toolCall.toolCallId).length;
  return under + loosePermissions(items, [request]).length;
}

test("Items.turnEnded_settles_every_call: a turn's end leaves no call running and no thought open, at any depth", () => {
  for (const trace of traces()) {
    const items = play([...trace, turnStarted, turnEnded]).items;
    expect(openThoughts(items)).toBe(0);
    for (const item of everyItem(items)) {
      if (item.kind === "tool") expect(["completed", "failed"]).toContain(item.tool.status);
    }
  }
});

test("Items.onlyLastOpen_preserved: only the last top-level item can be an open thought", () => {
  for (const trace of traces()) {
    const before = play(trace).items.slice(0, -1);
    expect(before.filter((item) => item.kind === "thought" && item.endedAt === null)).toEqual([]);
  }
});

test("Items: a prompt that fails while thinking ends its thought", () => {
  const items = play([
    userMessage,
    turnStarted,
    thought(null),
    failure,
    { type: "turnEnded", sessionId: "s", stopReason: "error" },
  ]).items;
  expect(openThoughts(items)).toBe(0);
});

test("Items.turnEnded_closes_every_thought: a turn's end closes a subagent's thought", () => {
  const items = play([
    userMessage,
    turnStarted,
    toolCall("t1", null, null),
    thought("t1"),
    turnEnded,
  ]).items;
  expect(openThoughts(items)).toBe(0);
});

test("Items.ids_stay_unique: call ids are unique keys, whatever order calls arrive in", () => {
  for (const trace of traces()) {
    const ids = toolIds(play(trace).items);
    expect(new Set(ids).size).toBe(ids.length);
  }
});

test("Items.ids_stay_unique: a subagent's call that comes before its parent keeps one card", () => {
  const ids = toolIds(
    play([
      toolCall("t8", null, "t7"),
      toolCall("t7", null, null),
      toolCall("t8", "completed", "t7"),
      toolCall("t7", null, "t7"),
    ]).items,
  );
  expect(ids.toSorted()).toEqual(["t7", "t8"]);
});

test("Items.fold_keeps_prompts: folding finished turns still draws every prompt once", () => {
  for (const trace of traces()) {
    const items = play(trace).items;
    for (const id of ["t0", "t1", "t2", "t3", "t9"]) {
      const request = permission(id);
      const shown = splitTurns(items).flatMap((turn) => {
        const folded = foldedItems(turn, [request], new Set());
        return turn.filter((item) => !folded.has(item.id));
      });
      const under = toolIds(shown).filter((shownId) => shownId === id).length;
      expect(under + loosePermissions(items, [request]).length).toBe(1);
    }
  }
});

test("Items.each_prompt_drawn_once: every prompt is drawn once", () => {
  for (const trace of traces()) {
    const items = play(trace).items;
    for (const id of ["t0", "t1", "t2", "t3", "t9"]) {
      expect(promptDrawn(items, permission(id))).toBe(1);
    }
  }
});

test("Session: turn messages of another session are ignored", () => {
  const state = play([
    turnStarted,
    { type: "turnEnded", sessionId: "old", stopReason: "cancelled" },
  ]);
  expect(state.running).toBe(true);
  expect(play([{ type: "turnStarted", sessionId: "old" }]).running).toBe(false);
});

test("Session.page_lists_pending: the page lists exactly the prompts main waits on", () => {
  for (let seed = 1; seed <= 300; seed += 1) {
    const pick = seeded(seed);
    let pending: string[] = [];
    let state = reduce(initialState, session(true), 0);
    let next = 0;
    for (let step = 0; step < 40; step += 1) {
      const op = pick(4);
      let emitted: MainMessage[] = [];
      if (op === 0) {
        next += 1;
        const requestId = `r${next}`;
        pending = [...pending, requestId];
        emitted = [
          { type: "permissionRequest", requestId, toolCall: { toolCallId: "t" }, options: [] },
        ];
      } else if (op === 1) {
        const requestId = `r${1 + pick(next + 1)}`;
        if (pending.includes(requestId)) {
          pending = pending.filter((id) => id !== requestId);
          emitted = [{ type: "permissionClosed", requestId }];
        }
      } else {
        emitted = pending.map((requestId) => ({ type: "permissionClosed", requestId }));
        pending = [];
        if (op === 3) emitted.push(session(true));
      }
      state = emitted.reduce((current, message) => reduce(current, message, step), state);
      expect(state.permissions.map((request) => request.requestId)).toEqual(pending);
    }
  }
});

type Draft = { text: string; images: PromptImage[] };

function fakeBridge() {
  const sent: UiMessage[] = [];
  let listener: (message: MainMessage) => void = () => {};
  const bridge: Bridge = {
    send: (message) => sent.push(message),
    subscribe(next) {
      listener = next;
      return () => {};
    },
  };
  return { bridge, sent, deliver: (message: MainMessage) => listener(message) };
}

function withStore(steer: boolean) {
  vi.useFakeTimers();
  vi.stubGlobal("window", globalThis);
  const { bridge, sent, deliver } = fakeBridge();
  const store = createStore(bridge);
  deliver(session(steer));
  return { store, sent, deliver };
}

function sentDrafts(sent: UiMessage[]) {
  return sent.flatMap((message) =>
    message.type === "prompt" || message.type === "steer" ? [message.text] : [],
  );
}

function sorted(texts: string[]) {
  return texts.toSorted((a, b) => a.localeCompare(b));
}

test("Session.drafts_conserved: every draft sent is queued, sent once, or removed by the user", () => {
  for (let seed = 1; seed <= 200; seed += 1) {
    const pick = seeded(seed);
    const steer = pick(2) === 0;
    const { store, sent, deliver } = withStore(steer);
    const submitted: string[] = [];
    const removed: string[] = [];
    for (let step = 0; step < 30; step += 1) {
      const op = pick(7);
      const queue = store.getState().queue;
      if (op === 0) {
        const draft: Draft = { text: `d${step}`, images: [] };
        submitted.push(draft.text);
        store.actions.send(draft, { now: pick(3) === 0 });
      } else if (op === 1 && queue.length > 0) {
        const index = pick(queue.length);
        const draft = queue[index];
        if (draft) removed.push(draft.text);
        store.actions.unqueue(index);
      } else if (op === 2 && queue.length > 0) {
        store.actions.sendQueuedNow(pick(queue.length));
      } else if (op === 3) {
        deliver(turnStarted);
      } else if (op === 4) {
        deliver(
          pick(2) === 0
            ? turnEnded
            : { type: "turnEnded", sessionId: "s", stopReason: "cancelled" },
        );
      } else if (op === 5) {
        store.actions.newSession();
      } else {
        deliver(session(steer));
      }
      const accounted = [
        ...store.getState().queue.map((draft) => draft.text),
        ...sentDrafts(sent),
        ...removed,
      ];
      expect(sorted(accounted)).toEqual(sorted(submitted));
    }
    vi.useRealTimers();
  }
});

test("Session: a new session keeps the drafts queued behind the turn", () => {
  const { store, deliver } = withStore(false);
  deliver(turnStarted);
  store.actions.send({ text: "queued", images: [] });
  deliver(session(false));
  vi.useRealTimers();
  expect(store.getState().queue.map((draft) => draft.text)).toEqual(["queued"]);
});

test("Session.no_send_while_switching: no draft is sent between /new and its session", () => {
  for (let seed = 1; seed <= 200; seed += 1) {
    const pick = seeded(seed);
    const { store, sent, deliver } = withStore(pick(2) === 0);
    deliver(turnStarted);
    store.actions.send({ text: "queued", images: [] });
    store.actions.newSession();
    const asked = sent.length;
    for (let step = 0; step < 10; step += 1) {
      const op = pick(4);
      if (op === 0) store.actions.send({ text: `d${step}`, images: [] }, { now: pick(2) === 0 });
      else if (op === 1) store.actions.sendQueuedNow(0);
      else if (op === 2) deliver(turnEnded);
      else deliver(turnStarted);
    }
    expect(sentDrafts(sent.slice(asked))).toEqual([]);
    deliver(session(false));
    vi.useRealTimers();
    expect(store.getState().queue.map((draft) => draft.text)).toContain("queued");
  }
});

test("Session.no_send_on_cancel: stopping a turn leaves queued drafts in the queue", () => {
  const { store, sent, deliver } = withStore(false);
  deliver(turnStarted);
  store.actions.send({ text: "queued", images: [] });
  const beforeCancel = sent.length;
  store.actions.cancel();
  deliver({ type: "turnEnded", sessionId: "s", stopReason: "cancelled" });
  expect(sentDrafts(sent.slice(beforeCancel))).toEqual([]);
  expect(store.getState().running).toBe(false);
  expect(store.getState().queue.map((draft) => draft.text)).toEqual(["queued"]);
  store.actions.sendQueuedNow(0);
  vi.useRealTimers();
  expect(sentDrafts(sent.slice(beforeCancel))).toEqual(["queued"]);
  expect(store.getState().queue).toEqual([]);
});

test("Session: feedback on a rejected plan is sent once the stopped turn ends, ahead of the queue", () => {
  const { store, sent, deliver } = withStore(false);
  deliver(turnStarted);
  store.actions.send({ text: "queued", images: [] });
  const before = sent.length;
  store.actions.answerPermission("r1", "reject", "  Use SQLite instead  ");
  expect(sent.at(-1)).toEqual({ type: "permission", requestId: "r1", optionId: "reject" });
  deliver({ type: "turnEnded", sessionId: "s", stopReason: "cancelled" });
  vi.useRealTimers();
  expect(sentDrafts(sent.slice(before))).toEqual(["Use SQLite instead"]);
  expect(store.getState().queue.map((draft) => draft.text)).toEqual(["queued"]);
});

test("Replaying history holds drafts until the user sends them, including after a second disconnect", () => {
  const { store, sent, deliver } = withStore(false);
  try {
    const draft = { text: "review first", images: [{ mimeType: "image/png", data: "AQ==" }] };
    deliver(turnStarted);
    store.actions.send(draft);
    const history = [session(false), userMessage, turnStarted, turnEnded, turnStarted];
    store.recover(history);
    store.recover(history);
    deliver(turnEnded);
    expect(sentDrafts(sent)).toEqual([]);
    expect(store.getState().queue).toEqual([{ ...draft, recovered: true }]);
    store.actions.sendQueuedNow(0);
    store.actions.sendQueuedNow(0);
    expect(sentDrafts(sent)).toEqual([draft.text]);
    expect(sent.at(-1)).toEqual({ type: "prompt", ...draft });
    expect(store.getState().queue).toEqual([]);
  } finally {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});

test("A hidden PixelGUI page keeps the timeline still while the live chat receives updates", () => {
  const { store, deliver } = withStore(false);
  try {
    const before = store.view();
    store.park(true);
    deliver(userMessage);
    deliver(turnStarted);
    expect(store.view()).toBe(before);
    expect(store.getState().running).toBe(true);
    store.park(false);
    expect(store.view()).toBe(store.getState());
    expect(store.view().items).toHaveLength(1);
  } finally {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});

test("An interrupted prompt stays available for review until its host echo arrives", () => {
  vi.useFakeTimers();
  vi.stubGlobal("window", globalThis);
  try {
    const { bridge, sent, deliver } = fakeBridge();
    const backup = vi.fn();
    const store = createStore(bridge, backup);
    deliver(session(false));
    const draft = { text: "check first", images: [{ mimeType: "image/png", data: "abc" }] };
    store.actions.send(draft);
    deliver({ type: "userMessage", text: draft.text, images: [] });
    expect(backup).toHaveBeenLastCalledWith([{ ...draft, unconfirmed: true }]);
    store.recover([session(false), turnStarted, turnEnded]);
    deliver(turnStarted);
    deliver(turnEnded);
    expect(sentDrafts(sent)).toEqual([draft.text]);
    expect(store.getState().queue).toEqual([{ ...draft, unconfirmed: true, recovered: true }]);
    store.actions.sendQueuedNow(0);
    deliver({ type: "userMessage", ...draft });
    expect(backup).toHaveBeenLastCalledWith([]);
    store.recover([session(false)]);
    expect(store.getState().queue).toEqual([]);
  } finally {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});

test("Update notices survive host recovery and stay dismissed until a newer release", () => {
  const { store, deliver } = withStore(false);
  try {
    deliver({ type: "updateReady", version: "0.18.0" });
    store.recover([session(false)]);
    expect(store.getState()).toMatchObject({ updateVersion: "0.18.0", updateDismissed: false });
    store.actions.dismissUpdate();
    store.recover([session(false)]);
    expect(store.getState().updateDismissed).toBe(true);
    store.recover([session(false), { type: "updateReady", version: "0.18.1" }]);
    expect(store.getState()).toMatchObject({ updateVersion: "0.18.1", updateDismissed: false });
  } finally {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});

test("Restart leaves an active turn alone and reloads when idle", () => {
  const { store, sent, deliver } = withStore(false);
  try {
    deliver(turnStarted);
    const before = sent.length;
    store.actions.restart();
    expect(sent.slice(before)).toEqual([]);
    deliver(turnEnded);
    store.actions.restart();
    expect(sent.at(-1)).toEqual({ type: "restart" });
  } finally {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});

test("PixelGUI replay restores queued drafts for review without automatic delivery", () => {
  const { store, deliver, sent } = withStore(false);
  try {
    deliver(turnStarted);
    const draft = { text: "hold me", images: [], unconfirmed: true };
    deliver({ type: "restoreDrafts", queue: [draft] });
    deliver(turnEnded);
    expect(sentDrafts(sent)).toEqual([]);
    expect(store.getState().queue).toEqual([{ ...draft, recovered: true }]);
    expect(store.getState().toast).toContain("Delivery uncertain");
    store.actions.sendQueuedNow(0);
    expect(sentDrafts(sent)).toEqual(["hold me"]);
  } finally {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});

test("local actions flush pending updates immediately without a second notification", () => {
  const { store, deliver } = withStore(true);
  try {
    const changed = vi.fn();
    store.subscribe(changed);
    deliver(turnStarted);
    expect(changed).not.toHaveBeenCalled();
    store.actions.dismissUpdate();
    expect(changed).toHaveBeenCalledTimes(1);
    vi.advanceTimersByTime(100);
    expect(changed).toHaveBeenCalledTimes(1);
  } finally {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});

test("Only the first send commits a model pick and failed switches preserve images for retry", () => {
  const { store, sent, deliver } = withStore(false);
  try {
    const model = {
      agent: { id: "codex-acp", name: "Codex" },
      name: "GPT",
      value: "gpt",
      description: null,
    };
    const draft = { text: "look", images: [{ mimeType: "image/png", data: "abc" }] };
    store.actions.pickModel({ ...model, value: "other" });
    store.actions.pickModel(model);
    expect(sent).toEqual([{ type: "ready" }]);
    store.actions.send(draft);
    expect(sent.at(-1)).toEqual({ type: "prompt", model, ...draft });
    deliver({ type: "connecting", agent: model.agent, detail: null });
    deliver(session(false));
    expect(store.getState().routing).toBe(true);
    deliver({ type: "modelFailed", draft });
    expect(store.getState().queue).toEqual([{ ...draft, recovered: true }]);
    store.actions.pickModel(model);
    store.actions.sendQueuedNow(0);
    expect(sent.at(-1)).toEqual({ type: "prompt", model, ...draft });
    deliver({ type: "userMessage", ...draft });
    expect(store.getState().routing).toBe(false);
    expect(store.getState().pendingModel).toBeNull();
    expect(store.getState().queue).toEqual([]);
  } finally {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  }
});
