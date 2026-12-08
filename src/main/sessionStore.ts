import fs from "node:fs";
import { z } from "zod";
import { statePath, writeAtomic } from "./util";

const StoredSchema = z.record(
  z.string(),
  z.object({
    agent: z.string().optional(),
    title: z.string().optional(),
    used: z.number().optional(),
    size: z.number().optional(),
    updatedAt: z.number(),
  }),
);

type Stored = z.infer<typeof StoredSchema>;
export type StoredSession = Stored[string];

const MAX_SESSIONS = 500;
const SAVE_DELAY_MS = 1000;

function read(file: string): Stored {
  try {
    return StoredSchema.parse(JSON.parse(fs.readFileSync(file, "utf8")));
  } catch {
    return {};
  }
}

export function createSessionStore(file = statePath(["sessions.json"])) {
  const mine: Stored = {};
  let timer: NodeJS.Timeout | null = null;

  function save() {
    timer = null;
    const newest = Object.entries({ ...read(file), ...mine })
      .sort(([, a], [, b]) => b.updatedAt - a.updatedAt)
      .slice(0, MAX_SESSIONS);
    writeAtomic(file, JSON.stringify(Object.fromEntries(newest)));
  }

  const get = (sessionId: string): StoredSession | null =>
    mine[sessionId] ?? read(file)[sessionId] ?? null;

  return {
    get,
    update(sessionId: string, change: Partial<Omit<StoredSession, "updatedAt">>) {
      mine[sessionId] = { ...get(sessionId), ...change, updatedAt: Date.now() };
      timer ??= setTimeout(save, SAVE_DELAY_MS);
    },
    flush() {
      if (timer === null) return;
      clearTimeout(timer);
      save();
    },
  };
}
