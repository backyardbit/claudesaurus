import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { z } from "zod";

const ChatMessageSchema = z.discriminatedUnion("type", [
  z.object({ type: z.literal("draft"), text: z.string() }),
  z.object({ type: z.literal("celebrate"), pr: z.number().int().nullable() }),
  z.object({
    type: z.literal("spawnSubagent"),
    agent: z.string().nullable(),
    title: z.string(),
    task: z.string(),
    model: z.string().nullable(),
    isolation: z.enum(["shared", "worktree"]),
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
  z.object({ type: z.literal("messageSubagent"), id: z.string(), text: z.string() }),
  z.object({ type: z.literal("parentMessage"), text: z.string() }),
]);

export type ChatMessage = z.infer<typeof ChatMessageSchema>;

function parseMessage(line: string) {
  try {
    const parsed = ChatMessageSchema.safeParse(JSON.parse(line));
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}

type Answer = string | undefined;

function replyLine(answer: Answer) {
  return answer === undefined ? "ok\n" : `ok ${JSON.stringify(answer)}\n`;
}

const ErrorMessageSchema = z.union([
  z.object({ message: z.string() }).transform(({ message }) => message),
  z.unknown().transform(String),
]);

async function reply(
  message: ChatMessage,
  onMessage: (message: ChatMessage) => Answer | Promise<Answer>,
) {
  try {
    return replyLine(await onMessage(message));
  } catch (error) {
    return `refused ${JSON.stringify(ErrorMessageSchema.parse(error))}\n`;
  }
}

export function createChatSocket(onMessage: (message: ChatMessage) => Answer | Promise<Answer>) {
  let socketPath: string | null = null;
  let server: net.Server | null = null;

  return {
    path() {
      if (socketPath) return socketPath;
      const directory = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-chat-"));
      socketPath = path.join(directory, "chat.sock");
      server = net.createServer((connection) => {
        let buffer = "";
        connection.setEncoding("utf8");
        connection.on("data", (chunk) => {
          buffer += chunk;
          const end = buffer.indexOf("\n");
          if (end === -1) return;
          const message = parseMessage(buffer.slice(0, end));
          if (!message) {
            connection.end("refused\n");
            return;
          }
          void reply(message, onMessage).then((line) => connection.end(line));
        });
        connection.on("error", () => {});
      });
      server.listen(socketPath);
      return socketPath;
    },
    close() {
      server?.close();
      if (socketPath) fs.rmSync(path.dirname(socketPath), { recursive: true, force: true });
    },
  };
}

const AnswerSchema = z.string();

function parseAnswer(line: string) {
  if (line === "ok") return null;
  if (line.startsWith("ok ")) return AnswerSchema.parse(JSON.parse(line.slice(3)));
  if (line.startsWith("refused ")) throw new Error(AnswerSchema.parse(JSON.parse(line.slice(8))));
  throw new Error("The chat refused the message.");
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
        resolve(parseAnswer(answer.trim()));
      } catch (error) {
        reject(error);
      }
    });
    connection.on("error", reject);
  });
}

function socketsFolder() {
  const state = process.env.XDG_STATE_HOME ?? path.join(os.homedir(), ".local", "state");
  return path.join(state, "claudesaurus", "sockets");
}

function socketRecord(block: string) {
  return path.join(socketsFolder(), block.replace(/[^\w-]/g, "_"));
}

export function publishSocket(block: string, socketPath: string) {
  try {
    fs.mkdirSync(socketsFolder(), { recursive: true });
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
  if (socketOf(block) !== socketPath) return;
  fs.rmSync(socketRecord(block), { force: true });
}
