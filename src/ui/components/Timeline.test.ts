import type { SessionUpdate } from "@agentclientprotocol/sdk";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import type { MainMessage } from "../../shared/protocol";
import { createStore, initialState, installStore, reduce } from "../store";
import { foldedItems, ItemList, loosePermissions, splitTurns, workedLabel } from "./Timeline";

function update(sessionUpdate: SessionUpdate): MainMessage {
  return { type: "update", update: sessionUpdate };
}

function said(value: string, messageId: string): MainMessage {
  return update({
    sessionUpdate: "agent_message_chunk",
    content: { type: "text", text: value },
    messageId,
  });
}

const turn = [
  { type: "userMessage", text: "Look around", images: [] },
  update({ sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "hmm" } }),
  said("Let me look.", "a"),
  update({ sessionUpdate: "tool_call", toolCallId: "agent", title: "Explore" }),
  update({
    sessionUpdate: "tool_call",
    toolCallId: "inner",
    title: "Read a.ts",
    _meta: { claudeCode: { parentToolUseId: "agent" } },
  }),
  said("Found it.", "b"),
  { type: "error", fatal: false, message: "Could not change model" },
  {
    type: "permissionRequest",
    requestId: "p",
    toolCall: { toolCallId: "inner" },
    options: [{ optionId: "allow", name: "Allow", kind: "allow_once" }],
  },
] satisfies MainMessage[];

const state = turn.reduce(
  (earlier, message, index) => reduce(earlier, message, index),
  initialState,
);

function kinds(ids: Set<string>) {
  return state.items.filter((item) => ids.has(item.id)).map((item) => item.kind);
}

test("a finished turn folds its thoughts, calls and narration, and keeps its prompt, answer and errors", () => {
  expect(kinds(foldedItems(state.items, [], new Set()))).toEqual(["thought", "assistant", "tool"]);
});

test("a call holding a prompt or running in the background stays out of the fold", () => {
  expect(kinds(foldedItems(state.items, state.permissions, new Set()))).toEqual([
    "thought",
    "assistant",
  ]);
  expect(kinds(foldedItems(state.items, [], new Set(["agent"])))).toEqual(["thought", "assistant"]);
});

test("each prompt starts a turn", () => {
  const twice = [...turn, ...turn].reduce(
    (earlier, message, index) => reduce(earlier, message, index),
    initialState,
  );
  const turns = splitTurns(twice.items);
  expect(turns.map(([first]) => first.kind)).toEqual(["user", "user"]);
  expect(turns.flat()).toEqual(twice.items);
});

test("the fold row says how long the turn took, and whether it was stopped", () => {
  expect(workedLabel(undefined)).toBe("Worked");
  expect(workedLabel({ startedAt: 0, endedAt: 72_000, stopped: false })).toBe("Worked for 1m 12s");
  expect(workedLabel({ startedAt: 0, endedAt: 38_000, stopped: true })).toBe(
    "You stopped after 38.0s",
  );
});

test("a prompt sits under its tool card", () => {
  expect(loosePermissions(state.items, state.permissions)).toEqual([]);
});

installStore(createStore({ send: () => {}, subscribe: () => () => {} }));

function transcript(messages: MainMessage[], running: boolean) {
  const { items } = messages.reduce((prev, message, i) => reduce(prev, message, i), initialState);
  return renderToStaticMarkup(
    createElement(ItemList, { items, permissions: [], streaming: running }),
  );
}

test("browser completion streams into a compact row and preserves following Markdown", () => {
  const start = said('::browser-complete{title="Checked focus', "a");
  expect(transcript([start], true)).not.toContain("::browser");
  const end = said(' on the Odyssey tab"}', "a");
  const row = transcript([start, end], false);
  expect(row).toContain(">Browser<");
  expect(row).toContain("Checked focus on the Odyssey tab");
  expect(row).not.toContain("::browser");
  expect(transcript([start, end, said("\n\n**Done**", "a")], true)).toContain(
    "<strong>Done</strong>",
  );
});

test("user examples, inline mentions and unfinished messages stay literal", () => {
  const text = '::browser-complete{title="Checked focus"}';
  expect(transcript([{ type: "userMessage", text, images: [] }], false)).toContain("::browser");
  expect(transcript([said(`Example ${text}`, "a")], false)).toContain("::browser");
  expect(transcript([said(text.slice(0, -2), "a")], false)).toContain("::browser");
});
