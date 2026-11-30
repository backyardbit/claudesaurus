import { expect, test } from "vitest";
import { createChatSocket, sendToChat } from "./chatSocket";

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
