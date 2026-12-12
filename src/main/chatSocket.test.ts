import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test } from "vitest";
import {
  createChatSocket,
  expandHome,
  publishSocket,
  sendToChat,
  socketOf,
  unpublishSocket,
} from "./chatSocket";

test("answers a request, and carries a refusal's reason back", async () => {
  const socket = createChatSocket(async (message) => {
    if (message.type === "listSubagents") return "none yet";
    if (message.type === "spawnSubagent") throw new Error("Subagents need Rex.");
    return undefined;
  });
  try {
    await expect(sendToChat(socket.path(), { type: "listSubagents" })).resolves.toBe("none yet");
    await expect(sendToChat(socket.path(), { type: "draft", text: "hi" })).resolves.toBeNull();
    await expect(
      sendToChat(socket.path(), {
        type: "spawnSubagent",
        agent: "codex",
        title: "t",
        task: "do it",
        model: null,
        effort: null,
        isolation: "shared",
        host: null,
      }),
    ).rejects.toThrow("Subagents need Rex.");
  } finally {
    socket.close();
  }
});

test("a chat can listen where its parent says, over a stale socket, and leaves the folder when it closes", async () => {
  const folder = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-link-"));
  const file = path.join(folder, "links", "ab12", "chat.sock");
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, "stale");
  const socket = createChatSocket(() => "here", file);
  try {
    expect(socket.path()).toBe(file);
    await expect(sendToChat(file, { type: "listSubagents" })).resolves.toBe("here");
  } finally {
    socket.close();
  }
  expect(fs.existsSync(file)).toBe(false);
  expect(fs.existsSync(path.dirname(file))).toBe(true);
  fs.rmSync(folder, { recursive: true, force: true });
});

test("expandHome reads a leading ~ as the home folder and leaves other paths alone", () => {
  expect(expandHome("~/.local/x.sock")).toBe(path.join(os.homedir(), ".local/x.sock"));
  expect(expandHome("/tmp/x.sock")).toBe("/tmp/x.sock");
  expect(expandHome("~other/x")).toBe("~other/x");
});

test("finds a pane's chat by its block, and forgets it only when the record is still its own", () => {
  const state = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-state-"));
  const before = process.env.XDG_STATE_HOME;
  process.env.XDG_STATE_HOME = state;
  try {
    publishSocket("block:01a-b", "/tmp/first.sock");
    expect(socketOf("block:01a-b")).toBe("/tmp/first.sock");
    publishSocket("block:01a-b", "/tmp/second.sock");
    unpublishSocket("block:01a-b", "/tmp/first.sock");
    expect(socketOf("block:01a-b")).toBe("/tmp/second.sock");
    unpublishSocket("block:01a-b", "/tmp/second.sock");
    expect(socketOf("block:01a-b")).toBeNull();
  } finally {
    if (before === undefined) delete process.env.XDG_STATE_HOME;
    else process.env.XDG_STATE_HOME = before;
    fs.rmSync(state, { recursive: true, force: true });
  }
});
