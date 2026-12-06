import type { SessionUpdate } from "@agentclientprotocol/sdk";
import { expect, test } from "vitest";
import type { MainMessage } from "../shared/protocol";
import { initialState, reduce } from "./store";
import { foldRuns, runSummary } from "./toolRuns";

function update(sessionUpdate: SessionUpdate): MainMessage {
  return { type: "update", update: sessionUpdate };
}

function call(toolCallId: string, kind: "read" | "edit" | "execute", path?: string) {
  return update({
    sessionUpdate: "tool_call",
    toolCallId,
    title: toolCallId,
    kind,
    locations: path ? [{ path }] : [],
  });
}

const turn = [
  { type: "userMessage", text: "Fix it", images: [] },
  update({ sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "hmm" } }),
  call("a", "read", "/x/a.ts"),
  call("b", "edit", "/x/a.ts"),
  call("c", "edit", "/x/a.ts"),
  call("d", "execute"),
  call("e", "execute"),
  update({
    sessionUpdate: "agent_message_chunk",
    content: { type: "text", text: "Done." },
    messageId: "m",
  }),
  call("f", "execute"),
] satisfies MainMessage[];

const items = turn.reduce(
  (state, message, index) => reduce(state, message, index),
  initialState,
).items;

test("calls and thoughts in a row share one run, and what was said stands between them", () => {
  expect(foldRuns(items, new Set()).map((run) => run.length)).toEqual([1, 6, 1, 1]);
  expect(foldRuns(items, new Set()).flat()).toEqual(items);
});

test("a run's summary counts each file once and each command", () => {
  const tools = items.slice(0, 7).flatMap((item) => (item.kind === "tool" ? [item.tool] : []));
  expect(runSummary(tools)).toBe("Read 1 file, edited 1 file, ran 2 commands");
});
