import { createReadStream } from "node:fs";
import { readdir, stat } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import { createInterface } from "node:readline";
import { z } from "zod";
import {
  add,
  type Provider,
  type RequestRange,
  type Spending,
  type Totals,
  totals,
} from "../shared/spending";
import { rates } from "./usageRates";

const count = z.number().nonnegative().default(0);
const usage = z.object({
  input_tokens: count,
  output_tokens: count,
  cache_read_input_tokens: count,
  cache_creation_input_tokens: count,
  cached_input_tokens: count,
  cache_write_input_tokens: count,
  reasoning_output_tokens: count,
});
const event = z.object({
  timestamp: z.string(),
  type: z.string(),
  cwd: z.string().optional(),
  requestId: z.string().optional(),
  costUSD: z.number().nonnegative().optional(),
  message: z.object({ model: z.string(), id: z.string().optional(), usage }).optional(),
  payload: z
    .object({
      type: z.string().optional(),
      model: z.string().optional(),
      cwd: z.string().optional(),
      forked_from_id: z.string().nullish(),
      source: z.object({ subagent: z.json().optional() }).or(z.string()).optional(),
      info: z
        .object({ last_token_usage: usage.nullish(), total_token_usage: usage.nullish() })
        .nullish(),
    })
    .optional(),
});
type Entry = {
  time: number;
  model: string;
  folder: string;
  key: string;
  values: Totals;
  provider: Provider;
};
function price(model: string, u: z.infer<typeof usage>, codex: boolean, reported?: number) {
  const values = totals();
  values.read = codex ? u.cached_input_tokens : u.cache_read_input_tokens;
  values.write = codex ? u.cache_write_input_tokens : u.cache_creation_input_tokens;
  values.input = codex ? Math.max(0, u.input_tokens - values.read - values.write) : u.input_tokens;
  values.output = u.output_tokens;
  values.reasoning = Math.min(values.output, u.reasoning_output_tokens);
  values.tokens = values.read + values.write + values.input + values.output;
  const rate = rates.get(model.replace(/\[.*$/, ""));
  if (rate) {
    const [input, output, read, write] = rate;
    values.cost =
      (values.input * input + values.output * output + values.read * read + values.write * write) /
      1e6;
    values.savings = (values.read * (input - read)) / 1e6;
  } else if (reported === undefined) values.unpriced = values.tokens;
  values.cost = reported ?? values.cost;
  return values;
}
export async function readUsage(file: string, provider: Provider) {
  const entries: Entry[] = [];
  let model = "",
    folder = "",
    signature = "",
    forkTime = 0,
    meta = false;
  const stream = createReadStream(file, { encoding: "utf8" });
  const lines = createInterface({ input: stream, crlfDelay: Infinity });
  try {
    for await (const line of lines) {
      if (
        provider === "Claude"
          ? !line.includes('"usage"')
          : !/"(session_meta|turn_context|token_count)"/.test(line)
      )
        continue;
      let result: ReturnType<typeof event.safeParse>;
      try {
        result = event.safeParse(JSON.parse(line));
      } catch {
        continue;
      }
      if (!result.success) continue;
      const { type, timestamp, message, payload, cwd, costUSD, requestId } = result.data;
      const time = Date.parse(timestamp);
      if (!Number.isFinite(time)) continue;
      if (provider === "Claude") {
        if (type !== "assistant" || !message) continue;
        const key = message.id || requestId ? [message.id, requestId].join(":") : "";
        entries.push({
          provider,
          time,
          model: message.model,
          key,
          folder: cwd ?? "",
          values: price(message.model, message.usage, false, costUSD),
        });
        continue;
      }
      if (!payload) continue;
      if (type === "session_meta" && !meta) {
        meta = true;
        folder = payload.cwd ?? "";
        if (payload.forked_from_id || (payload.source instanceof Object && payload.source.subagent))
          forkTime = time;
      }
      if (type === "turn_context") {
        model = payload.model ?? model;
        folder = payload.cwd ?? folder;
      }
      const last = payload.info?.last_token_usage;
      if (payload.type !== "token_count" || !last || !model) continue;
      const next = JSON.stringify(payload.info?.total_token_usage ?? last);
      if (signature === next) continue;
      signature = next;
      if (forkTime && time - forkTime < 1000) {
        forkTime = time;
        continue;
      }
      forkTime = 0;
      entries.push({ provider, time, model, folder, key: "", values: price(model, last, true) });
    }
  } finally {
    stream.destroy();
  }
  return entries;
}
export function summarize(
  request: RequestRange,
  now: Date,
  cwd: string,
  entries: Entry[],
  partial = false,
): Spending {
  const { days, folder } = request;
  const start = new Date(now);
  start.setHours(0, 0, 0, 0);
  if (days === 1) start.setTime(now.getTime() - 86400000);
  else start.setDate(start.getDate() - Math.max(0, days - 1));
  const buckets: Spending["buckets"] = Array.from({ length: days === 1 ? 24 : days || 1 }, () => {
    const time = start.getTime();
    if (days === 1) start.setTime(time + 3600000);
    else start.setDate(start.getDate() + 1);
    return { start: time, rows: [] };
  });
  const seen = new Set<string>();
  for (const entry of entries) {
    if (entry.time > now.getTime() || !entry.values.tokens || (folder && entry.folder !== cwd))
      continue;
    const bucket = buckets.findLast((b) => entry.time >= b.start);
    if (!bucket || (entry.key && seen.has(entry.key))) continue;
    if (entry.key) seen.add(entry.key);
    let row = bucket.rows.find((r) => r.provider === entry.provider && r.model === entry.model);
    if (!row) {
      row = { provider: entry.provider, model: entry.model, values: totals() };
      bucket.rows.push(row);
    }
    add(row.values, entry.values);
  }
  return { ...request, buckets, partial };
}
const cache = new Map<string, { mtime: number; size: number; entries: Entry[] }>();
const missing = z.object({ code: z.literal("ENOENT") });
export async function spending(request: RequestRange, cwd: string) {
  const now = new Date();
  const cutoff = summarize(request, now, cwd, []).buckets[0]?.start ?? 0;
  const entries: Entry[] = [];
  let partial = false;
  const found = new Set<string>();
  async function scan(dir: string, provider: Provider) {
    try {
      for (const file of await readdir(dir, { withFileTypes: true })) {
        const path = join(dir, file.name);
        if (file.isDirectory()) {
          await scan(path, provider);
          continue;
        }
        if (!file.isFile() || !path.endsWith(".jsonl")) continue;
        try {
          const { mtimeMs, size } = await stat(path);
          found.add(path);
          if (mtimeMs < cutoff) continue;
          let item = cache.get(path);
          if (!item || item.mtime !== mtimeMs || item.size !== size) {
            item = { mtime: mtimeMs, size, entries: await readUsage(path, provider) };
            cache.set(path, item);
          }
          for (const entry of item.entries) entries.push(entry);
        } catch {
          partial = true;
        }
      }
    } catch (error) {
      if (!missing.safeParse(error).success) partial = true;
    }
  }
  await scan(
    join(process.env.CLAUDE_CONFIG_DIR || join(homedir(), ".claude"), "projects"),
    "Claude",
  );
  const codex = process.env.CODEX_HOME || join(homedir(), ".codex");
  for (const dir of ["sessions", "archived_sessions"]) await scan(join(codex, dir), "Codex");
  for (const file of cache.keys()) if (!found.has(file)) cache.delete(file);
  return summarize(request, now, cwd, entries, partial);
}
