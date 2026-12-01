import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test } from "vitest";
import {
  createChatSocket,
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
        isolation: "shared",
      }),
    ).rejects.toThrow("Subagents need Rex.");
  } finally {
    socket.close();
  }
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
