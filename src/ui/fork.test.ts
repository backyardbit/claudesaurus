import type { SessionUpdate } from "@agentclientprotocol/sdk/unstable";
import { expect, test } from "vitest";
import type { MainMessage } from "../shared/protocol";
import { canFork, handoffText, stripHandoff } from "./fork";
import { initialState, reduce } from "./store";

const update = (sessionUpdate: SessionUpdate): MainMessage => ({
  type: "update",
  update: sessionUpdate,
});
const said = (text: string): MainMessage => ({ type: "userMessage", text, images: [] });
const answered = (text: string, messageId: string) =>
  update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text }, messageId });

function itemsOf(messages: MainMessage[]) {
  return messages.reduce((state, message, index) => reduce(state, message, index), initialState)
    .items;
}

const chat = itemsOf([
  said("Why does the build fail?"),
  update({ sessionUpdate: "agent_thought_chunk", content: { type: "text", text: "secret" } }),
  update({
    sessionUpdate: "tool_call",
    toolCallId: "t1",
    title: "Read package.json",
    kind: "read",
    status: "completed",
  }),
  update({
    sessionUpdate: "tool_call",
    toolCallId: "t2",
    title: "pnpm build",
    kind: "execute",
    status: "failed",
    rawInput: { command: "pnpm build" },
    rawOutput: "error TS2322",
  }),
  answered("A type error in main.ts.", "a"),
  said("Fix it"),
  answered("Fixed.", "b"),
]);

test("the handoff tells the new agent what was said and what was run", () => {
  const text = handoffText(chat, "Claude");
  expect(text).toContain("from another agent, Claude");
  expect(text).toContain("## User\n\nWhy does the build fail?");
  expect(text).toContain("[Tool] Read package.json");
  expect(text).toContain("[Command, failed] pnpm build\nerror TS2322");
  expect(text).toContain("## Claude\n\nA type error in main.ts.");
  expect(text).not.toContain("secret");
  expect(text.indexOf("Fix it")).toBeGreaterThan(text.indexOf("A type error"));
  expect(text).not.toContain("left out to fit");
});

test("a handoff over its budget keeps the first request and the latest exchange", () => {
  const long = itemsOf([
    said("The first request"),
    ...Array.from({ length: 40 }, (_, i) => [
      update({ sessionUpdate: "tool_call", toolCallId: `t${i}`, title: `Read file${i}` }),
      answered(`Answer ${i} ${"x".repeat(200)}`, `m${i}`),
      said(`Question ${i}`),
    ]).flat(),
    answered("The last answer", "last"),
  ]);
  const text = handoffText(long, "Claude", 2_000);
  expect(text).toContain("The first request");
  expect(text).toContain("Question 39");
  expect(text).toContain("The last answer");
  expect(text).not.toContain("Answer 0 ");
  expect(text).not.toContain("Read file0");
  expect(text).toMatch(/\[\d+ of 122 entries were left out to fit/);
});

test("one very long message is cut in its middle rather than dropped", () => {
  const text = handoffText(itemsOf([said(`start ${"x".repeat(40_000)} end`)]), "Claude");
  expect(text).toContain("## User\n\nstart ");
  expect(text).toContain(" end");
  expect(text).toMatch(/\[… \d+ characters left out …\]/);
});

test("a fork of a fork names who said what", () => {
  const forked = itemsOf([
    {
      type: "inherited",
      from: { id: "codex-acp", name: "Codex" },
      messages: [
        {
          type: "inherited",
          from: { id: "claude-acp", name: "Claude" },
          messages: [said("One"), answered("From Claude", "a")],
        },
        said("Two"),
        answered("From Codex", "b"),
      ],
    },
    said("Three"),
    answered("From Grok", "c"),
  ]);
  const text = handoffText(forked, "Grok");
  expect(text).toContain("## Claude\n\nFrom Claude");
  expect(text).toContain("[The conversation moved here from Claude]");
  expect(text).toContain("## Codex\n\nFrom Codex");
  expect(text).toContain("## Grok\n\nFrom Grok");
});

test("a replayed first message shows what the user typed, not the handoff before it", () => {
  const handoff = handoffText(chat, "Claude");
  expect(stripHandoff(`${handoff}Carry on`)).toBe("Carry on");
  expect(stripHandoff(`A guide\n\n---\n\n${handoff}Carry on`)).toBe("A guide\n\n---\n\nCarry on");
  expect(stripHandoff("An ordinary message")).toBe("An ordinary message");
  const quoting = handoffText(itemsOf([said("It ends with </conversation-handoff> I think")]), "X");
  expect(stripHandoff(`${quoting}Next`)).toBe("Next");
});

test("a chat with nothing said has nothing to fork", () => {
  expect(canFork([])).toBe(false);
  expect(canFork(itemsOf([{ type: "error", fatal: false, message: "boom" }]))).toBe(false);
  expect(canFork(chat)).toBe(true);
});
