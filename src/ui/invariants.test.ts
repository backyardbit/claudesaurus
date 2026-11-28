import type { SessionUpdate, ToolCallStatus } from "@agentclientprotocol/sdk";
import { expect, test, vi } from "vitest";
import type { Bridge, MainMessage, PromptImage, UiMessage } from "../shared/protocol";
import { loosePermissions, zenItems } from "./components/Timeline";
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
const turnEnded: MainMessage = { type: "turnEnded", stopReason: "end_turn" };
const failure: MainMessage = { type: "error", fatal: false, message: "boom" };

function randomMessage(pick: Pick, errors: boolean, nestedCalls: boolean): MainMessage {
  const parent = pick(3) === 0 ? `t${pick(4)}` : null;
  const kind = pick(errors ? 9 : 8);
  if (kind === 0) return userMessage;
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
    return toolCall(`t${pick(4)}`, status, nestedCalls ? parent : null);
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

function traces(errors: boolean, nestedCalls: boolean) {
  return Array.from({ length: 300 }, (_, seed) => {
    const pick = seeded(seed + 1);
    return Array.from({ length: 1 + pick(40) }, () => randomMessage(pick, errors, nestedCalls));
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

test("Items.turnEnded_settles_every_call: a turn's end leaves no call running, at any depth", () => {
  for (const trace of traces(true, true)) {
    const items = play([...trace, turnEnded]).items;
    for (const item of everyItem(items)) {
      if (item.kind === "tool") expect(["completed", "failed"]).toContain(item.tool.status);
    }
  }
});

test("Items.onlyLastOpen_preserved: without errors, only the last top-level item can be an open thought", () => {
  for (const trace of traces(false, true)) {
    const items = play(trace).items;
    const before = items.slice(0, -1);
    expect(before.filter((item) => item.kind === "thought" && item.endedAt === null)).toEqual([]);
    expect(
      play([...trace, turnEnded]).items.some(
        (item) => item.kind === "thought" && item.endedAt === null,
      ),
    ).toBe(false);
  }
});

test.fails("Items.failed_prompt_leaves_thinking: a prompt that fails while thinking still ends its thought", () => {
  const items = play([
    userMessage,
    thought(null),
    failure,
    { type: "turnEnded", stopReason: "error" },
  ]).items;
  expect(openThoughts(items)).toBe(0);
});

test.fails("Items.nested_thought_outlives_turn: a turn's end closes a subagent's thought", () => {
  const items = play([userMessage, toolCall("t1", null, null), thought("t1"), turnEnded]).items;
  expect(openThoughts(items)).toBe(0);
});

test("Items.ids_stay_unique: without calls nested under a parent, call ids are unique keys", () => {
  for (const trace of traces(true, false)) {
    const ids = toolIds(play(trace).items);
    expect(new Set(ids).size).toBe(ids.length);
  }
});

test.fails("Items.nested_call_duplicates_id: a subagent's call that comes before its parent keeps one card", () => {
  const ids = toolIds(
    play([
      toolCall("t8", null, "t7"),
      toolCall("t7", null, null),
      toolCall("t8", "completed", "t7"),
    ]).items,
  );
  expect(new Set(ids).size).toBe(ids.length);
});

test("Items.zen_draws_each_prompt_once: in zen mode every prompt is drawn at the bottom", () => {
  for (const trace of traces(true, true)) {
    const items = zenItems(play(trace).items);
    for (const id of ["t0", "t1", "t2", "t3", "t9"]) {
      expect(promptDrawn(items, permission(id))).toBe(1);
    }
  }
});

test("Items.unique_ids_draw_each_prompt_once: with unique ids, every prompt is drawn once", () => {
  for (const trace of traces(true, false)) {
    const items = play(trace).items;
    for (const id of ["t0", "t1", "t2", "t3", "t9"]) {
      expect(promptDrawn(items, permission(id))).toBe(1);
    }
  }
});

test.fails("Items.duplicate_id_draws_prompt_twice: a prompt is drawn once even after a nested call arrives early", () => {
  const items = play([
    toolCall("t8", null, "t7"),
    toolCall("t7", null, null),
    toolCall("t8", "completed", "t7"),
  ]).items;
  expect(promptDrawn(items, permission("t8"))).toBe(1);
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
    const { store, sent, deliver } = withStore(pick(2) === 0);
    const submitted: string[] = [];
    const removed: string[] = [];
    for (let step = 0; step < 30; step += 1) {
      const op = pick(5);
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
        deliver(userMessage);
      } else {
        deliver(turnEnded);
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

test.fails("Session.session_drops_queue: a new session keeps or sends the drafts queued behind the turn", () => {
  const { store, sent, deliver } = withStore(false);
  deliver(userMessage);
  store.actions.send({ text: "queued", images: [] });
  deliver(session(false));
  const accounted = [...store.getState().queue.map((draft) => draft.text), ...sentDrafts(sent)];
  vi.useRealTimers();
  expect(accounted).toContain("queued");
});

test.fails("Session.queued_draft_runs_in_abandoned_session: no draft is sent between /new and its session", () => {
  const { store, sent, deliver } = withStore(false);
  deliver(userMessage);
  store.actions.send({ text: "queued", images: [] });
  store.actions.newSession();
  deliver(turnEnded);
  const asked = sent.findIndex((message) => message.type === "newSession");
  vi.useRealTimers();
  expect(sentDrafts(sent.slice(asked))).toEqual([]);
});
