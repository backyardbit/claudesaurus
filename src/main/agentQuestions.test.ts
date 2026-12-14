import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test } from "vitest";
import type { MainMessage, Question, QuestionAnswer } from "../shared/protocol";
import { createAgent } from "./agent";
import {
  type CursorQuestion,
  cursorAsk,
  cursorReply,
  type GrokQuestion,
  grokAsk,
  grokReply,
} from "./agentQuestions";

const grok: GrokQuestion = {
  toolCallId: "g",
  questions: [
    {
      question: "Which database?",
      header: "Database",
      multiSelect: null,
      options: [
        { label: "Postgres", description: "Relational" },
        { label: "SQLite", preview: "`file.db`" },
      ],
    },
    {
      question: "Which extras?",
      multiSelect: true,
      options: [{ label: "Redis" }, { label: "Kafka" }],
    },
  ],
};

test("asks Grok's questions as one form, each with an Other box", () => {
  const asked = grokAsk(grok);
  expect(asked.toolCallId).toBe("g");
  expect(asked.message).toBe("Please answer these questions.");
  expect(asked.form.properties).toEqual({
    question_0: {
      type: "string",
      title: "Database",
      description: "Which database?",
      oneOf: [
        { const: "Postgres", title: "Postgres", description: "Relational", _meta: null },
        {
          const: "SQLite",
          title: "SQLite",
          description: null,
          _meta: { "_claude/askUserQuestionOption": { preview: "`file.db`" } },
        },
      ],
    },
    question_0_custom: expect.objectContaining({ type: "string", title: "Other" }),
    question_1: {
      type: "array",
      title: null,
      description: "Which extras?",
      items: {
        anyOf: [
          { const: "Redis", title: "Redis", description: null, _meta: null },
          { const: "Kafka", title: "Kafka", description: null, _meta: null },
        ],
      },
    },
    question_1_custom: expect.objectContaining({ type: "string", title: "Other" }),
  });
});

test("one question is the form's message", () => {
  const asked = grokAsk({ questions: [{ question: "Red or blue?", options: [{ label: "Red" }] }] });
  expect(asked.message).toBe("Red or blue?");
  expect(asked.form.properties?.question_0).toMatchObject({ title: null, description: null });
});

test("answers Grok with picks, notes and typed answers keyed by question", () => {
  const reply = grokReply(grok, {
    action: "accept",
    content: { question_0: "SQLite", question_0_custom: " in memory ", question_1: ["Redis"] },
  });
  expect(reply).toEqual({
    outcome: "accepted",
    answers: { "Which database?": "SQLite", "Which extras?": "Redis" },
    annotations: { "Which database?": { notes: "in memory" } },
  });
  const typed = grokReply(grok, {
    action: "accept",
    content: { question_0_custom: "DuckDB", question_1: ["Redis"], question_1_custom: "NATS" },
  });
  expect(typed).toEqual({
    outcome: "accepted",
    answers: { "Which database?": "DuckDB", "Which extras?": "Redis, NATS" },
    annotations: {},
  });
});

test("Grok hears a skip as the end of the interview, and a stop as a cancel", () => {
  expect(grokReply(grok, { action: "decline" })).toEqual({ outcome: "skip_interview" });
  expect(grokReply(grok, { action: "accept", content: {} })).toEqual({
    outcome: "skip_interview",
  });
  expect(grokReply(grok, { action: "cancel" })).toEqual({ outcome: "cancelled" });
});

const cursor: CursorQuestion = {
  toolCallId: "c",
  title: "A couple of things",
  questions: [
    { id: "db", prompt: "Which database?", options: [{ id: "pg", label: "Postgres" }] },
    {
      id: "extras",
      prompt: "Which extras?",
      allowMultiple: true,
      options: [
        { id: "r", label: "Redis" },
        { id: "k", label: "Kafka" },
      ],
    },
  ],
};

test("asks Cursor's questions by option id, with no Other box", () => {
  const asked = cursorAsk(cursor);
  expect(asked.message).toBe("A couple of things");
  expect(Object.keys(asked.form.properties ?? {})).toEqual(["question_0", "question_1"]);
  expect(asked.form.properties?.question_1).toMatchObject({
    type: "array",
    items: { anyOf: [{ const: "r", title: "Redis" }, { const: "k" }] },
  });
});

test("answers Cursor with the chosen option ids", () => {
  expect(
    cursorReply(cursor, {
      action: "accept",
      content: { question_0: "pg", question_1: ["r", "k"] },
    }),
  ).toEqual({
    outcome: {
      outcome: "answered",
      answers: [
        { questionId: "db", selectedOptionIds: ["pg"] },
        { questionId: "extras", selectedOptionIds: ["r", "k"] },
      ],
    },
  });
  expect(cursorReply(cursor, { action: "accept", content: {} })).toEqual({
    outcome: { outcome: "skipped" },
  });
  expect(cursorReply(cursor, { action: "decline" })).toEqual({ outcome: { outcome: "skipped" } });
  expect(cursorReply(cursor, { action: "cancel" })).toEqual({ outcome: { outcome: "cancelled" } });
});

const FAKE_AGENT = path.join(import.meta.dirname, "../../test/fixtures/questionAgent.mjs");

function answerFor(question: Question): QuestionAnswer {
  if (question.kind === "link") return { action: "accept" };
  const keys = Object.keys(question.form.properties ?? {});
  if (keys.includes("color")) return { action: "accept", content: { color: "Blue" } };
  if (keys.includes("question_0_custom")) {
    return { action: "accept", content: { question_0: "Blue", question_0_custom: "dark" } };
  }
  return { action: "accept", content: { question_0: "b" } };
}

test("every agent's way of asking reaches the chat and gets its answer back", async () => {
  const messages: MainMessage[] = [];
  const asked: Question[] = [];
  const opened: string[] = [];
  const agent = createAgent({
    cwd: fs.mkdtempSync(path.join(os.tmpdir(), "questions-")),
    env: process.env,
    agent: { id: "fake", name: "Fake" },
    prepare: async () => ({
      name: "Fake",
      launch: { command: process.execPath, args: [FAKE_AGENT], env: new Map() },
    }),
    startupConfig: new Map(),
    defaultMode: "default",
    resume: null,
    systemPromptAppend: "",
    mcpServers: [],
    firstPrompt: null,
    handoff: null,
    modeCeiling: null,
    approvesEverything: () => false,
    openTerminal: () => null,
    openInBrowser: (url) => opened.push(url),
    emit(message) {
      messages.push(message);
      if (message.type !== "question") return;
      asked.push(message.question);
      const answer = answerFor(message.question);
      queueMicrotask(() => agent.answerQuestion(message.question.requestId, answer));
    },
  });
  try {
    await agent.start();
    await agent.prompt("go", []);
  } finally {
    agent.dispose();
  }
  expect(asked.map((question) => [question.toolCallId, question.message])).toEqual([
    [null, "Which color?"],
    ["g", "Which color?"],
    ["c", "Which color?"],
    [null, "Sign in to Linear"],
  ]);
  expect(opened).toEqual(["https://example.com/login"]);
  const closed = messages.filter((message) => message.type === "questionClosed");
  expect(closed).toHaveLength(4);
  const reply = messages.flatMap((message) =>
    message.type === "update" &&
    message.update.sessionUpdate === "agent_message_chunk" &&
    message.update.content.type === "text"
      ? [message.update.content.text]
      : [],
  );
  const { replies, capabilities } = JSON.parse(reply.join(""));
  expect(capabilities).toMatchObject({
    elicitation: { form: {}, url: {} },
    session: { notices: {}, compaction: {}, promptSuggestions: {} },
  });
  expect(replies).toEqual([
    { action: "accept", content: { color: "Blue" } },
    {
      outcome: "accepted",
      answers: { "Which color?": "Blue" },
      annotations: { "Which color?": { notes: "dark" } },
    },
    { outcome: { outcome: "answered", answers: [{ questionId: "q", selectedOptionIds: ["b"] }] } },
    { action: "cancel" },
    { action: "accept" },
  ]);
});
