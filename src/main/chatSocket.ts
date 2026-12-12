import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { z } from "zod";
import { ErrorMessageSchema, statePath } from "./util";

const ChatMessageSchema = z.discriminatedUnion("type", [
  z.object({ type: z.literal("draft"), text: z.string() }),
  z.object({ type: z.literal("celebrate"), pr: z.number().int().nullable() }),
  z.object({
    type: z.literal("spawnSubagent"),
    agent: z.string().nullable(),
    title: z.string(),
    task: z.string(),
    model: z.string().nullable(),
    effort: z.string().nullable(),
    isolation: z.enum(["shared", "worktree"]),
    host: z.string().nullable(),
  }),
  z.object({ type: z.literal("listSubagents") }),
  z.object({
    type: z.literal("waitForBackground"),
    ids: z.array(z.string()),
    waiting: z.boolean(),
  }),
  z.object({ type: z.literal("cancelSubagent"), id: z.string() }),
  z.object({ type: z.literal("askParent"), question: z.string() }),
  z.object({ type: z.literal("subagentQuestion"), from: z.string(), question: z.string() }),
  z.object({
    type: z.literal("subagentReply"),
    from: z.string(),
    reply: z.string(),
    sessionId: z.string().nullable(),
  }),
  z.object({ type: z.literal("subagentFailed"), from: z.string(), reason: z.string() }),
  z.object({ type: z.literal("messageSubagent"), id: z.string(), text: z.string() }),
  z.object({ type: z.literal("parentMessage"), text: z.string() }),
]);

export type ChatMessage = z.infer<typeof ChatMessageSchema>;
type Answer = string | undefined;

export const expandHome = (file: string) =>
  file === "~" || file.startsWith("~/") ? path.join(os.homedir(), file.slice(1)) : file;

export function createChatSocket(
  onMessage: (message: ChatMessage) => Answer | Promise<Answer>,
  fixedPath: string | null = null,
) {
  let socketPath: string | null = null;
  let server: net.Server | null = null;

  return {
    path() {
      if (socketPath) return socketPath;
      if (fixedPath) {
        fs.mkdirSync(path.dirname(fixedPath), { recursive: true, mode: 0o700 });
        fs.rmSync(fixedPath, { force: true });
        socketPath = fixedPath;
      } else {
        socketPath = path.join(
          fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-chat-")),
          "chat.sock",
        );
      }
      server = net.createServer((connection) => {
        let buffer = "";
        connection.setEncoding("utf8");
        connection.on("data", (chunk) => {
          buffer += chunk;
          const end = buffer.indexOf("\n");
          if (end === -1) return;
          let parsed: ChatMessage | null = null;
          try {
            parsed = ChatMessageSchema.safeParse(JSON.parse(buffer.slice(0, end))).data ?? null;
          } catch {}
          if (!parsed) {
            connection.end("refused\n");
            return;
          }
          void Promise.resolve(onMessage(parsed)).then(
            (answer) =>
              connection.end(answer === undefined ? "ok\n" : `ok ${JSON.stringify(answer)}\n`),
            (error) =>
              connection.end(`refused ${JSON.stringify(ErrorMessageSchema.parse(error))}\n`),
          );
        });
        connection.on("error", () => {});
      });
      server.listen(socketPath);
      return socketPath;
    },
    close() {
      server?.close();
      if (!socketPath) return;
      fs.rmSync(fixedPath ? socketPath : path.dirname(socketPath), {
        recursive: true,
        force: true,
      });
    },
  };
}

export function sendToChat(socketPath: string, message: ChatMessage) {
  return new Promise<string | null>((resolve, reject) => {
    const connection = net.createConnection(socketPath);
    let answer = "";
    connection.setEncoding("utf8");
    connection.on("connect", () => connection.write(`${JSON.stringify(message)}\n`));
    connection.on("data", (chunk) => {
      answer += chunk;
    });
    connection.on("end", () => {
      try {
        const line = answer.trim();
        if (line === "ok") resolve(null);
        else if (line.startsWith("ok ")) resolve(z.string().parse(JSON.parse(line.slice(3))));
        else if (line.startsWith("refused ")) {
          reject(new Error(z.string().parse(JSON.parse(line.slice(8)))));
        } else reject(new Error("The chat refused the message."));
      } catch (error) {
        reject(error);
      }
    });
    connection.on("error", reject);
  });
}

const socketRecord = (block: string) => statePath(["sockets", block.replace(/[^\w-]/g, "_")]);

export function publishSocket(block: string, socketPath: string) {
  try {
    fs.mkdirSync(statePath(["sockets"]), { recursive: true });
    fs.writeFileSync(socketRecord(block), socketPath);
  } catch {}
}

export function socketOf(block: string) {
  try {
    return fs.readFileSync(socketRecord(block), "utf8").trim() || null;
  } catch {
    return null;
  }
}

export function unpublishSocket(block: string, socketPath: string) {
  if (socketOf(block) === socketPath) fs.rmSync(socketRecord(block), { force: true });
}
