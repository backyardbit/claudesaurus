import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { z } from "zod";
import type { MainMessage } from "../shared/protocol";
import { statePath, writeAtomic } from "./util";

const KEPT_FORKS = 100;
const SHOWN_UPDATES = new Set([
  "user_message_chunk",
  "agent_message_chunk",
  "agent_thought_chunk",
  "tool_call",
  "tool_call_update",
  "notice",
  "compaction_update",
  "compaction_summary_chunk",
]);

const InheritedSchema = z.object({
  from: z.object({ id: z.string(), name: z.string() }),
  messages: z.array(z.custom<MainMessage>((m) => m instanceof Object && "type" in m)),
});
const ForkSchema = InheritedSchema.extend({ title: z.string().nullable(), handoff: z.string() });

export type Inherited = z.infer<typeof InheritedSchema>;
export type Fork = z.infer<typeof ForkSchema>;

export function conversationOf(history: MainMessage[]) {
  return history.filter(
    (m) =>
      m.type === "userMessage" ||
      (m.type === "bash" && m.result !== null) ||
      m.type === "inherited" ||
      (m.type === "update" && SHOWN_UPDATES.has(m.update.sessionUpdate)),
  );
}

export function writeForkFile(fork: Fork) {
  const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-fork-")), "fork.json");
  fs.writeFileSync(file, JSON.stringify(fork), { mode: 0o600 });
  return file;
}

export function takeForkFile(file: string | undefined): Fork | null {
  if (!file) return null;
  try {
    const fork = ForkSchema.parse(JSON.parse(fs.readFileSync(file, "utf8")));
    fs.rmSync(path.dirname(file), { recursive: true, force: true });
    return fork;
  } catch {
    return null;
  }
}

const storeFile = (sessionId: string, folder: string) =>
  path.join(folder, `${sessionId.replace(/[^\w-]/g, "_")}.json`);

export function saveFork(sessionId: string, fork: Inherited, folder = statePath(["forks"])) {
  try {
    writeAtomic(storeFile(sessionId, folder), JSON.stringify(InheritedSchema.parse(fork)), 0o600);
    const stale = fs
      .readdirSync(folder)
      .map((name) => path.join(folder, name))
      .map((file) => ({ file, at: fs.statSync(file).mtimeMs }))
      .toSorted((a, b) => b.at - a.at)
      .slice(KEPT_FORKS);
    for (const { file } of stale) fs.rmSync(file, { force: true });
  } catch {}
}

export function loadFork(sessionId: string, folder = statePath(["forks"])): Inherited | null {
  try {
    return InheritedSchema.parse(JSON.parse(fs.readFileSync(storeFile(sessionId, folder), "utf8")));
  } catch {
    return null;
  }
}
