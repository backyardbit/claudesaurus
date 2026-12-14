import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test } from "vitest";
import type { MainMessage } from "../shared/protocol";
import {
  conversationOf,
  type Fork,
  loadFork,
  saveFork,
  takeForkFile,
  writeForkFile,
} from "./forks";

const said: MainMessage = { type: "userMessage", text: "Hello", images: [] };
const answered: MainMessage = {
  type: "update",
  update: { sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Hi" } },
};
const fork: Fork = {
  from: { id: "claude-acp", name: "Claude" },
  title: "Greetings",
  handoff: "what was said",
  messages: [said, answered],
};

const temporaryFolder = () =>
  path.join(fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-")), "forks");

test("a fork carries the conversation and leaves the session's own state behind", () => {
  const inherited: MainMessage = { type: "inherited", from: fork.from, messages: [said] };
  const history: MainMessage[] = [
    { type: "account", account: { label: "Max", email: null } },
    inherited,
    said,
    { type: "turnStarted", sessionId: "s" },
    answered,
    { type: "update", update: { sessionUpdate: "usage_update", used: 1, size: 2 } },
    { type: "turnEnded", sessionId: "s", stopReason: "end_turn" },
  ];
  expect(conversationOf(history)).toEqual([inherited, said, answered]);
});

test("the new pane takes the fork file once", () => {
  const file = writeForkFile(fork);
  expect(takeForkFile(file)).toEqual(fork);
  expect(fs.existsSync(path.dirname(file))).toBe(false);
  expect(takeForkFile(file)).toBeNull();
  expect(takeForkFile(undefined)).toBeNull();
});

test("a forked session finds its inherited conversation again", () => {
  const folder = temporaryFolder();
  saveFork("a/b", fork, folder);
  expect(loadFork("a/b", folder)).toEqual({ from: fork.from, messages: fork.messages });
  expect(loadFork("other", folder)).toBeNull();
});

test("only the newest hundred forks are kept", () => {
  const folder = temporaryFolder();
  for (let i = 0; i < 103; i += 1) {
    saveFork(`s${i}`, fork, folder);
    fs.utimesSync(path.join(folder, `s${i}.json`), i + 1, i + 1);
  }
  saveFork("latest", fork, folder);
  expect(fs.readdirSync(folder)).toHaveLength(100);
  expect(loadFork("s0", folder)).toBeNull();
  expect(loadFork("s102", folder)).not.toBeNull();
  expect(loadFork("latest", folder)).not.toBeNull();
});
