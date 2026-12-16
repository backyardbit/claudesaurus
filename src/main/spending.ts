import type { Dirent } from "node:fs";
import { mkdir, open, readdir, readFile, rename, stat, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { performance } from "node:perf_hooks";
import { z } from "zod";
import {
  add,
  type BucketRow,
  PROVIDERS,
  type Provider,
  type RequestRange,
  type Speed,
  type Spending,
  type SpendingBucket,
  type Totals,
  totals,
} from "../shared/spending";
import { rates } from "./usageRates";

const CHUNK_SIZE = 262144;
const GUARD_MAX = 64;
const STAT_CONCURRENCY = 48;
const PARSE_CONCURRENCY = 8;
const FRESH_SCAN_MS = 15000;
const COMPACT_AGE_MS = 48 * 3600000;
const DAY_MS = 86400000;
const HOUR_MS = 3600000;
const DAY_BUCKET_MS = 900000;
const MAX_SUMMARY_CACHE = 12;
const CACHE_VERSION = 3;

const SPEEDS: readonly Speed[] = ["standard", "fast", "ultrafast"];

const CLAUDE_MARKERS = [Buffer.from('"usage"')];
const CODEX_MARKERS = [
  Buffer.from('"token_count"'),
  Buffer.from('"token_usage_record"'),
  Buffer.from('"turn_context"'),
  Buffer.from('"thread_settings_applied"'),
  Buffer.from('"session_meta"'),
];
const GROK_MARKERS = [Buffer.from('"turn_completed"')];

type RateTuple = readonly [input: number, output: number, cacheRead: number, cacheWrite: number];

type RawUsage = {
  input_tokens?: number;
  output_tokens?: number;
  cache_read_input_tokens?: number;
  cache_creation_input_tokens?: number;
  cached_input_tokens?: number;
  cache_write_input_tokens?: number;
  reasoning_output_tokens?: number;
  speed?: string;
  cache_creation?: { ephemeral_1h_input_tokens?: number };
  output_tokens_details?: { thinking_tokens?: number };
  iterations?: RawIteration[];
};

type RawIteration = {
  type?: string;
  model?: string;
  input_tokens?: number;
  output_tokens?: number;
  cache_read_input_tokens?: number;
  cache_creation_input_tokens?: number;
  cache_creation?: { ephemeral_1h_input_tokens?: number };
  output_tokens_details?: { thinking_tokens?: number };
};

type RawGrokTotals = {
  inputTokens?: number;
  outputTokens?: number;
  cachedReadTokens?: number;
  cacheCreationTokens?: number;
  reasoningTokens?: number;
  costUsdTicks?: number;
  modelUsage?: Record<string, RawGrokTotals>;
};

type RawEvent = {
  timestamp?: string | number;
  type?: string;
  cwd?: string;
  sessionId?: string;
  requestId?: string;
  costUSD?: number;
  message?: {
    model?: string;
    id?: string;
    usage?: RawUsage;
  };
  payload?: {
    type?: string;
    id?: string;
    session_id?: string;
    model?: string;
    cwd?: string;
    response_id?: string;
    forked_from_id?: string | null;
    thread_settings?: { service_tier?: string };
    source?: { subagent?: { thread_spawn?: { parent_thread_id?: string } } | string } | string;
    info?: {
      last_token_usage?: RawUsage | null;
      total_token_usage?: RawUsage | null;
    } | null;
    usage?: RawUsage | null;
  };
  params?: {
    sessionId?: string;
    _meta?: { agentTimestampMs?: number };
    update?: {
      sessionUpdate?: string;
      prompt_id?: string;
      usage?: RawGrokTotals;
    };
  };
};

type CodexState = {
  model: string;
  folder: string;
  sessionId: string;
  speed: Speed;
  signature: string;
  forkTime: number;
  meta: boolean;
  ledgerActive: boolean;
};

type Entry = {
  time: number;
  provider: Provider;
  model: string;
  sessionId: string;
  folder: string;
  key: string;
  speed: Speed;
  cache1h: number;
  reportedCost: number | null;
  input: number;
  read: number;
  write: number;
  output: number;
  reasoning: number;
  values: Totals;
};

type FilePosition = {
  fileId: string;
  offset: number;
  guardLen: number;
  guardHash: number;
  codex: CodexState | null;
};

type PreAggBucket = {
  day: string;
  folder: string;
  provider: Provider;
  model: string;
  values: Totals;
  sessions: string[];
};

type CachedFile = {
  size: number;
  mtimeMs: number;
  provider: Provider;
  entries: Entry[];
  compacted: PreAggBucket[] | null;
  minTime: number;
  maxTime: number;
  position: FilePosition;
};

type FileMeta = {
  minTime: number;
  maxTime: number;
  uniqueKeys: string[];
  hasInternalDup: boolean;
  isolatedAtVersion: number;
  isolated: boolean;
};

type FileRollup = {
  tz: string;
  buckets: PreAggBucket[];
};

type SerializedRecord = [
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  string,
  number | null,
  number,
  number,
];

type SerializedBucket = [
  string,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number,
  number[],
];

type SerializedFile = {
  s: number;
  m: number;
  p: Provider;
  fi: string;
  o: number;
  gl: number;
  gh: number;
  cs: CodexState | null;
  min: number;
  max: number;
  r?: SerializedRecord[];
  b?: SerializedBucket[];
};

type DiskScanCache = {
  version: number;
  tz: string;
  models: string[];
  sessions: string[];
  folders: string[];
  files: Record<string, SerializedFile>;
};

type DiskSummaryEntry = {
  key: string;
  report: Spending;
};

type DiskSummaryCache = {
  version: number;
  tz: string;
  scanSize: number;
  scanMtimeMs: number;
  entries: DiskSummaryEntry[];
};

const ENOENT_SCHEMA = z.object({ code: z.literal("ENOENT") });

const LOCAL_TZ = Intl.DateTimeFormat().resolvedOptions().timeZone || "local";
const DAY_FORMATTER = new Intl.DateTimeFormat("en-CA", {
  year: "numeric",
  month: "2-digit",
  day: "2-digit",
});
const DAY_MEMO = new Map<number, string | null>();
const RATE_MEMO = new Map<string, RateTuple | null>();

function formatDayMs(ms: number): string {
  const slot = Math.floor(ms / DAY_BUCKET_MS);
  let cached = DAY_MEMO.get(slot);
  if (cached === undefined) {
    const startDay = DAY_FORMATTER.format(new Date(slot * DAY_BUCKET_MS));
    const endDay = DAY_FORMATTER.format(new Date((slot + 1) * DAY_BUCKET_MS - 1));
    cached = startDay === endDay ? startDay : null;
    if (DAY_MEMO.size > 4096) DAY_MEMO.clear();
    DAY_MEMO.set(slot, cached);
  }
  return cached ?? DAY_FORMATTER.format(new Date(ms));
}

function isString(value: string | number | null | undefined): value is string {
  return value != null && value.constructor === String;
}

function isPlainObject<T>(value: T | null | undefined): value is T {
  return value != null && value.constructor === Object;
}

function nonNeg(value: number | undefined): number {
  return value !== undefined && Number.isFinite(value) && value >= 0 ? value : 0;
}

function finiteNonNegOrNull(value: number | null | undefined): number | null {
  return value != null && Number.isFinite(value) && value >= 0 ? value : null;
}

function fnv1a(buf: Buffer): number {
  let hash = 0x811c9dc5;
  for (let i = 0; i < buf.length; i++) {
    hash ^= buf[i] ?? 0;
    hash = Math.imul(hash, 16777619);
  }
  return hash >>> 0;
}

function initialCodexState(): CodexState {
  return {
    model: "",
    folder: "",
    sessionId: "",
    speed: "standard",
    signature: "",
    forkTime: 0,
    meta: false,
    ledgerActive: false,
  };
}

function cloneCodexState(state: CodexState): CodexState {
  return {
    model: state.model,
    folder: state.folder,
    sessionId: state.sessionId,
    speed: state.speed,
    signature: state.signature,
    forkTime: state.forkTime,
    meta: state.meta,
    ledgerActive: state.ledgerActive,
  };
}

function resolveRate(model: string): RateTuple | null {
  const cached = RATE_MEMO.get(model);
  if (cached !== undefined) return cached;
  const bracket = model.indexOf("[");
  const clean = (bracket === -1 ? model : model.slice(0, bracket)).trim().toLowerCase();
  let found = rates.get(clean) ?? null;
  if (!found) {
    const slash = clean.lastIndexOf("/");
    if (slash !== -1) found = rates.get(clean.slice(slash + 1)) ?? null;
  }
  RATE_MEMO.set(model, found);
  return found;
}

function computeTotals(
  model: string,
  input: number,
  read: number,
  write: number,
  output: number,
  reasoning: number,
  speed: Speed,
  cache1h: number,
  reportedCost: number | null,
): Totals {
  const values = totals();
  values.input = input;
  values.read = read;
  values.write = write;
  values.output = output;
  values.reasoning = Math.min(output, reasoning);
  values.tokens = input + read + write + output;
  values.records = 1;
  const rate = resolveRate(model);
  if (rate) {
    const [inRate, outRate, readRate, writeRate] = rate;
    const write1hRate = inRate * 2;
    const clamped1h = Math.min(cache1h, write);
    const write5m = write - clamped1h;
    const inCost = (input * inRate) / 1e6;
    const readCost = (read * readRate) / 1e6;
    const writeCost = (write5m * writeRate + clamped1h * write1hRate) / 1e6;
    const outCost = (output * outRate) / 1e6;
    const modelCost = inCost + readCost + writeCost + outCost;
    values.savings = (read * (inRate - readRate)) / 1e6;
    if (reportedCost !== null) {
      values.cost = reportedCost;
      if (modelCost > 0) {
        const scale = reportedCost / modelCost;
        values.inputCost = inCost * scale;
        values.readCost = readCost * scale;
        values.writeCost = writeCost * scale;
        values.outputCost = outCost * scale;
      }
    } else {
      values.cost = modelCost;
      values.inputCost = inCost;
      values.readCost = readCost;
      values.writeCost = writeCost;
      values.outputCost = outCost;
    }
    if (speed === "fast") values.fastCost = values.cost;
    else if (speed === "ultrafast") values.ultrafastCost = values.cost;
  } else if (reportedCost !== null) {
    values.cost = reportedCost;
    if (speed === "fast") values.fastCost = reportedCost;
    else if (speed === "ultrafast") values.ultrafastCost = reportedCost;
  } else {
    values.unpriced = values.tokens;
    values.unpricedRecords = 1;
  }
  return values;
}

function makeEntry(
  provider: Provider,
  time: number,
  model: string,
  sessionId: string,
  folder: string,
  key: string,
  speed: Speed,
  cache1h: number,
  reportedCost: number | null,
  input: number,
  read: number,
  write: number,
  output: number,
  reasoning: number,
): Entry {
  return {
    time,
    provider,
    model,
    sessionId,
    folder,
    key,
    speed,
    cache1h,
    reportedCost,
    input,
    read,
    write,
    output,
    reasoning,
    values: computeTotals(
      model,
      input,
      read,
      write,
      output,
      reasoning,
      speed,
      cache1h,
      reportedCost,
    ),
  };
}

function parseTimestampMs(raw: string | number | undefined): number {
  if (isString(raw)) {
    const parsed = Date.parse(raw);
    return Number.isFinite(parsed) ? parsed : Number.NaN;
  }
  if (raw !== undefined && Number.isFinite(raw)) {
    return raw > 1e12 ? raw : raw * 1000;
  }
  return Number.NaN;
}

function parseClaudeLine(text: string, fallbackSession: string, out: Entry[]) {
  let raw: RawEvent;
  try {
    raw = JSON.parse(text);
  } catch {
    return;
  }
  if (!isPlainObject(raw) || raw.type !== "assistant") return;
  const msg = raw.message;
  if (!isPlainObject(msg) || !isPlainObject(msg.usage)) return;
  const model = isString(msg.model) ? msg.model : "";
  if (model.length === 0 || model === "<synthetic>") return;
  const time = parseTimestampMs(raw.timestamp);
  if (!Number.isFinite(time)) return;
  const usage = msg.usage;
  const msgId = isString(msg.id) ? msg.id : "";
  const reqId = isString(raw.requestId) ? raw.requestId : "";
  const key = msgId || reqId ? `${msgId}:${reqId}` : "";
  const sessionId = isString(raw.sessionId) ? raw.sessionId : fallbackSession;
  const folder = isString(raw.cwd) ? raw.cwd : "";
  const speed: Speed = usage.speed === "fast" ? "fast" : "standard";
  const cache1h = isPlainObject(usage.cache_creation)
    ? nonNeg(usage.cache_creation.ephemeral_1h_input_tokens)
    : 0;
  const output = nonNeg(usage.output_tokens);
  const thinking = isPlainObject(usage.output_tokens_details)
    ? nonNeg(usage.output_tokens_details.thinking_tokens)
    : 0;
  const reportedCost = finiteNonNegOrNull(raw.costUSD);
  out.push(
    makeEntry(
      "claude",
      time,
      model,
      sessionId,
      folder,
      key,
      speed,
      cache1h,
      reportedCost,
      nonNeg(usage.input_tokens),
      nonNeg(usage.cache_read_input_tokens),
      nonNeg(usage.cache_creation_input_tokens),
      output,
      thinking,
    ),
  );
  if (Array.isArray(usage.iterations)) {
    for (let i = 0; i < usage.iterations.length; i++) {
      const iter = usage.iterations[i];
      if (!isPlainObject(iter) || iter.type !== "advisor_message") continue;
      const iterModel = isString(iter.model) ? iter.model : "";
      if (iterModel.length === 0 || iterModel === "<synthetic>") continue;
      const iterOut = nonNeg(iter.output_tokens);
      const iterThink = isPlainObject(iter.output_tokens_details)
        ? nonNeg(iter.output_tokens_details.thinking_tokens)
        : 0;
      const iter1h = isPlainObject(iter.cache_creation)
        ? nonNeg(iter.cache_creation.ephemeral_1h_input_tokens)
        : 0;
      out.push(
        makeEntry(
          "claude",
          time,
          iterModel,
          sessionId,
          folder,
          key ? `${key}:advisor:${i}` : "",
          speed,
          iter1h,
          null,
          nonNeg(iter.input_tokens),
          nonNeg(iter.cache_read_input_tokens),
          nonNeg(iter.cache_creation_input_tokens),
          iterOut,
          iterThink,
        ),
      );
    }
  }
}

function codexSpeed(tier: string | undefined): Speed {
  if (tier === "priority" || tier === "fast") return "fast";
  if (tier === "ultrafast") return "ultrafast";
  return "standard";
}

function codexUsageSignature(usage: RawUsage): string {
  return `${nonNeg(usage.input_tokens)},${nonNeg(usage.cached_input_tokens)},${nonNeg(usage.cache_write_input_tokens)},${nonNeg(usage.output_tokens)},${nonNeg(usage.reasoning_output_tokens)}`;
}

function parseCodexLine(text: string, fallbackSession: string, state: CodexState, out: Entry[]) {
  let raw: RawEvent;
  try {
    raw = JSON.parse(text);
  } catch {
    return;
  }
  if (!isPlainObject(raw) || !isPlainObject(raw.payload)) return;
  const time = parseTimestampMs(raw.timestamp);
  if (!Number.isFinite(time)) return;
  const payload = raw.payload;
  if (raw.type === "session_meta" && !state.meta) {
    state.meta = true;
    if (isString(payload.cwd)) state.folder = payload.cwd;
    const sid = isString(payload.id)
      ? payload.id
      : isString(payload.session_id)
        ? payload.session_id
        : fallbackSession;
    state.sessionId = sid;
    const source = payload.source;
    const isSubagent =
      source instanceof Object && (source.subagent instanceof Object || isString(source.subagent));
    if (isString(payload.forked_from_id) || isSubagent) {
      state.forkTime = time;
    }
    return;
  }
  if (raw.type === "turn_context") {
    state.ledgerActive = false;
    if (isString(payload.model)) state.model = payload.model;
    if (isString(payload.cwd)) state.folder = payload.cwd;
    return;
  }
  if (payload.type === "thread_settings_applied") {
    if (isPlainObject(payload.thread_settings)) {
      state.speed = codexSpeed(payload.thread_settings.service_tier);
    }
    return;
  }
  if (raw.type === "token_usage_record") {
    if (!state.model || !isPlainObject(payload.usage)) return;
    if (state.forkTime && time - state.forkTime < 1000) {
      state.forkTime = time;
      return;
    }
    state.forkTime = 0;
    const responseId = isString(payload.response_id) ? payload.response_id : "";
    if (!responseId) return;
    state.ledgerActive = true;
    const u = payload.usage;
    const read = nonNeg(u.cached_input_tokens);
    const write = nonNeg(u.cache_write_input_tokens);
    const input = Math.max(0, nonNeg(u.input_tokens) - read - write);
    const output = nonNeg(u.output_tokens);
    const reasoning = nonNeg(u.reasoning_output_tokens);
    const sessionId = state.sessionId || fallbackSession;
    out.push(
      makeEntry(
        "codex",
        time,
        state.model,
        sessionId,
        state.folder,
        `codex:${sessionId}:${responseId}`,
        state.speed,
        0,
        null,
        input,
        read,
        write,
        output,
        reasoning,
      ),
    );
    return;
  }
  if (payload.type !== "token_count" || !state.model || !isPlainObject(payload.info)) return;
  const last = payload.info.last_token_usage;
  if (!isPlainObject(last)) return;
  if (state.ledgerActive) return;
  const sigSource = isPlainObject(payload.info.total_token_usage)
    ? payload.info.total_token_usage
    : last;
  const sig = codexUsageSignature(sigSource);
  if (sig === state.signature) return;
  state.signature = sig;
  if (state.forkTime && time - state.forkTime < 1000) {
    state.forkTime = time;
    return;
  }
  state.forkTime = 0;
  const read = nonNeg(last.cached_input_tokens);
  const write = nonNeg(last.cache_write_input_tokens);
  const input = Math.max(0, nonNeg(last.input_tokens) - read - write);
  const output = nonNeg(last.output_tokens);
  const reasoning = nonNeg(last.reasoning_output_tokens);
  if (input + read + write + output === 0) return;
  out.push(
    makeEntry(
      "codex",
      time,
      state.model,
      state.sessionId || fallbackSession,
      state.folder,
      "",
      state.speed,
      0,
      null,
      input,
      read,
      write,
      output,
      reasoning,
    ),
  );
}

function grokCost(ticks: number | undefined): number | null {
  return ticks !== undefined && Number.isFinite(ticks) && ticks >= 0 ? ticks / 1e10 : null;
}

function grokFolderFromPath(file: string): string {
  const parent = dirname(dirname(file));
  const slash = parent.lastIndexOf("/");
  const base = slash === -1 ? parent : parent.slice(slash + 1);
  if (!base.includes("%2F") && !base.includes("%2f")) return "";
  try {
    return decodeURIComponent(base);
  } catch {
    return "";
  }
}

function parseGrokLine(
  text: string,
  fallbackSession: string,
  fallbackFolder: string,
  out: Entry[],
) {
  let raw: RawEvent;
  try {
    raw = JSON.parse(text);
  } catch {
    return;
  }
  if (!isPlainObject(raw) || !isPlainObject(raw.params) || !isPlainObject(raw.params.update)) {
    return;
  }
  const update = raw.params.update;
  if (update.sessionUpdate !== "turn_completed" || !isPlainObject(update.usage)) return;
  const metaTime = isPlainObject(raw.params._meta) ? raw.params._meta.agentTimestampMs : undefined;
  const time = parseTimestampMs(metaTime ?? raw.timestamp);
  if (!Number.isFinite(time)) return;
  const sessionId = isString(raw.params.sessionId) ? raw.params.sessionId : fallbackSession;
  const promptId = isString(update.prompt_id) ? update.prompt_id : "";
  const usage = update.usage;
  const modelMap = usage.modelUsage;
  if (isPlainObject(modelMap)) {
    const names = Object.keys(modelMap);
    if (names.length > 0) {
      const totalCost = grokCost(usage.costUsdTicks);
      let pricedSum = 0;
      let unpricedTokens = 0;
      for (const name of names) {
        const mu = modelMap[name];
        if (!isPlainObject(mu)) continue;
        const read = nonNeg(mu.cachedReadTokens);
        const write = nonNeg(mu.cacheCreationTokens);
        const input = Math.max(0, nonNeg(mu.inputTokens) - read - write);
        const output = nonNeg(mu.outputTokens);
        const tokens = input + read + write + output;
        if (tokens === 0) continue;
        const mc = grokCost(mu.costUsdTicks);
        if (mc === null) unpricedTokens += tokens;
        else pricedSum += mc;
      }
      const remainder = totalCost === null ? null : Math.max(0, totalCost - pricedSum);
      for (const name of names) {
        const mu = modelMap[name];
        if (!isPlainObject(mu)) continue;
        const read = nonNeg(mu.cachedReadTokens);
        const write = nonNeg(mu.cacheCreationTokens);
        const input = Math.max(0, nonNeg(mu.inputTokens) - read - write);
        const output = nonNeg(mu.outputTokens);
        const tokens = input + read + write + output;
        if (tokens === 0) continue;
        let mc = grokCost(mu.costUsdTicks);
        if (mc === null && remainder !== null && unpricedTokens > 0) {
          mc = remainder * (tokens / unpricedTokens);
        }
        const key = promptId ? `${sessionId}:${promptId}:${time}:${name}` : "";
        out.push(
          makeEntry(
            "grok",
            time,
            name,
            sessionId,
            fallbackFolder,
            key,
            "standard",
            0,
            mc,
            input,
            read,
            write,
            output,
            nonNeg(mu.reasoningTokens),
          ),
        );
      }
      return;
    }
  }
  const read = nonNeg(usage.cachedReadTokens);
  const write = nonNeg(usage.cacheCreationTokens);
  const input = Math.max(0, nonNeg(usage.inputTokens) - read - write);
  const output = nonNeg(usage.outputTokens);
  if (input + read + write + output === 0) return;
  const key = promptId ? `${sessionId}:${promptId}:${time}:grok` : "";
  out.push(
    makeEntry(
      "grok",
      time,
      "grok",
      sessionId,
      fallbackFolder,
      key,
      "standard",
      0,
      grokCost(usage.costUsdTicks),
      input,
      read,
      write,
      output,
      nonNeg(usage.reasoningTokens),
    ),
  );
}

function markersFor(provider: Provider): Buffer[] {
  if (provider === "claude") return CLAUDE_MARKERS;
  if (provider === "codex") return CODEX_MARKERS;
  return GROK_MARKERS;
}

function bufferMatchesMarkers(buf: Buffer, markers: Buffer[]): boolean {
  for (let i = 0; i < markers.length; i++) {
    const m = markers[i];
    if (m && buf.includes(m)) return true;
  }
  return false;
}

function dedupeFileEntries(entries: Entry[]): Entry[] {
  const result: Entry[] = [];
  const seen = new Map<string, number>();
  for (const entry of entries) {
    if (entry.key) {
      const existingIdx = seen.get(entry.key);
      if (existingIdx !== undefined) {
        const existing = result[existingIdx];
        if (existing && entry.values.tokens > existing.values.tokens) {
          result[existingIdx] = entry;
        }
        continue;
      }
      seen.set(entry.key, result.length);
    }
    result.push(entry);
  }
  return result;
}

function fallbackSessionFromPath(file: string, provider: Provider): string {
  if (provider === "grok") {
    const parent = dirname(file);
    const slash = parent.lastIndexOf("/");
    return slash === -1 ? parent : parent.slice(slash + 1);
  }
  const slash = file.lastIndexOf("/");
  const base = slash === -1 ? file : file.slice(slash + 1);
  return base.replace(/\.jsonl$/, "");
}

type ReadFileResult = {
  entries: Entry[];
  position: FilePosition;
  resumed: boolean;
};

async function readTranscriptFile(
  file: string,
  provider: Provider,
  previous?: FilePosition,
): Promise<ReadFileResult> {
  const handle = await open(file, "r");
  try {
    const st = await handle.stat({ bigint: true });
    const fileId = `${st.dev}:${st.ino}`;
    let startOffset = 0;
    let resumed = false;
    let codexState: CodexState | null = provider === "codex" ? initialCodexState() : null;
    if (
      previous &&
      previous.fileId === fileId &&
      previous.offset > 0 &&
      previous.guardLen > 0 &&
      previous.guardLen <= GUARD_MAX &&
      Number(st.size) >= previous.offset
    ) {
      const guardBuf = Buffer.allocUnsafe(previous.guardLen);
      const { bytesRead } = await handle.read(
        guardBuf,
        0,
        previous.guardLen,
        previous.offset - previous.guardLen,
      );
      if (bytesRead === previous.guardLen && fnv1a(guardBuf) === previous.guardHash) {
        startOffset = previous.offset;
        resumed = true;
        if (provider === "codex" && previous.codex) {
          codexState = cloneCodexState(previous.codex);
        }
      }
    }
    const markers = markersFor(provider);
    const fallbackSession = fallbackSessionFromPath(file, provider);
    const fallbackFolder = provider === "grok" ? grokFolderFromPath(file) : "";
    const entries: Entry[] = [];
    const buf = Buffer.allocUnsafe(CHUNK_SIZE);
    let pos = startOffset;
    let lastCompleteOffset = startOffset;
    let carry: Buffer | null = null;
    const processLine = (lineBuf: Buffer) => {
      const trimmed =
        lineBuf.length > 0 && lineBuf[lineBuf.length - 1] === 13
          ? lineBuf.subarray(0, lineBuf.length - 1)
          : lineBuf;
      if (trimmed.length === 0 || !bufferMatchesMarkers(trimmed, markers)) return;
      const text = trimmed.toString("utf8");
      if (provider === "claude") parseClaudeLine(text, fallbackSession, entries);
      else if (provider === "codex" && codexState) {
        parseCodexLine(text, fallbackSession, codexState, entries);
      } else parseGrokLine(text, fallbackSession, fallbackFolder, entries);
    };
    while (true) {
      const { bytesRead } = await handle.read(buf, 0, CHUNK_SIZE, pos);
      if (bytesRead === 0) break;
      const chunk = buf.subarray(0, bytesRead);
      let lineStart = 0;
      while (lineStart < bytesRead) {
        const nl = chunk.indexOf(10, lineStart);
        if (nl === -1) {
          const piece = Buffer.from(chunk.subarray(lineStart));
          carry = carry ? Buffer.concat([carry, piece]) : piece;
          break;
        }
        if (carry) {
          const full = Buffer.concat([carry, chunk.subarray(lineStart, nl)]);
          carry = null;
          processLine(full);
        } else {
          processLine(chunk.subarray(lineStart, nl));
        }
        lineStart = nl + 1;
        lastCompleteOffset = pos + lineStart;
      }
      pos += bytesRead;
    }
    if (carry && carry.length > 0) {
      processLine(carry);
    }
    const guardLen = Math.min(GUARD_MAX, lastCompleteOffset);
    let guardHash = 0;
    if (guardLen > 0) {
      const guardBuf = Buffer.allocUnsafe(guardLen);
      const { bytesRead } = await handle.read(guardBuf, 0, guardLen, lastCompleteOffset - guardLen);
      if (bytesRead === guardLen) guardHash = fnv1a(guardBuf);
    }
    return {
      entries,
      position: {
        fileId,
        offset: lastCompleteOffset,
        guardLen,
        guardHash,
        codex: codexState,
      },
      resumed,
    };
  } finally {
    await handle.close().catch(() => {});
  }
}

export async function readUsage(file: string, provider: Provider): Promise<Entry[]> {
  const result = await readTranscriptFile(file, provider);
  return dedupeFileEntries(result.entries);
}

function localDayString(date: Date): string {
  const y = date.getFullYear();
  const m = String(date.getMonth() + 1).padStart(2, "0");
  const d = String(date.getDate()).padStart(2, "0");
  return `${y}-${m}-${d}`;
}

type WindowBounds = {
  buckets: SpendingBucket[];
  bucketByDay: Map<string, SpendingBucket>;
  sinceDay: string;
  untilDay: string;
  sinceTime?: string;
  untilTime?: string;
  startMs: number;
  endMs: number;
  hourly: boolean;
};

function buildWindow(request: RequestRange, now: Date): WindowBounds {
  const { days } = request;
  const hourly = days === 1;
  const bucketByDay = new Map<string, SpendingBucket>();
  const buckets: SpendingBucket[] = [];
  if (hourly) {
    const endMs = Math.floor(now.getTime() / 60000) * 60000;
    const startMs = endMs - DAY_MS;
    for (let i = 0; i < 24; i++) {
      const start = startMs + i * HOUR_MS;
      const day = formatDayMs(start);
      buckets.push({
        start,
        day,
        hourStart: new Date(start).toISOString(),
        rows: [],
      });
    }
    return {
      buckets,
      bucketByDay,
      sinceDay: formatDayMs(startMs),
      untilDay: formatDayMs(endMs),
      sinceTime: new Date(startMs).toISOString(),
      untilTime: new Date(endMs).toISOString(),
      startMs,
      endMs: Math.max(now.getTime(), endMs),
      hourly: true,
    };
  }
  const start = new Date(now);
  start.setHours(0, 0, 0, 0);
  const count = days || 1;
  start.setDate(start.getDate() - (count - 1));
  const startMs = start.getTime();
  for (let i = 0; i < count; i++) {
    const time = start.getTime();
    const day = localDayString(start);
    const bucket: SpendingBucket = { start: time, day, rows: [] };
    buckets.push(bucket);
    bucketByDay.set(day, bucket);
    start.setDate(start.getDate() + 1);
  }
  const firstDay = buckets[0]?.day ?? localDayString(now);
  const lastDay = buckets.at(-1)?.day ?? firstDay;
  return {
    buckets,
    bucketByDay,
    sinceDay: firstDay,
    untilDay: lastDay,
    startMs,
    endMs: now.getTime(),
    hourly: false,
  };
}

function getOrCreateRow(bucket: SpendingBucket, provider: Provider, model: string): BucketRow {
  for (let i = 0; i < bucket.rows.length; i++) {
    const r = bucket.rows[i];
    if (r && r.provider === provider && r.model === model) return r;
  }
  const row: BucketRow = { provider, model, values: totals() };
  bucket.rows.push(row);
  return row;
}

export function summarize(
  request: RequestRange,
  now: Date,
  cwd: string,
  entries: Entry[],
  partial = false,
  refreshing = false,
  scanDurationMs = 0,
): Spending {
  const win = buildWindow(request, now);
  const seen = new Set<string>();
  const sessionsByProvider = new Map<Provider, Set<string>>();
  const allSessions = new Set<string>();
  const addSession = (provider: Provider, sessionId: string) => {
    if (!sessionId) return;
    allSessions.add(`${provider}:${sessionId}`);
    let set = sessionsByProvider.get(provider);
    if (!set) {
      set = new Set<string>();
      sessionsByProvider.set(provider, set);
    }
    set.add(sessionId);
  };
  for (const entry of entries) {
    if (
      entry.time < win.startMs ||
      entry.time > win.endMs ||
      !entry.values.tokens ||
      (request.folder && entry.folder !== cwd)
    ) {
      continue;
    }
    if (entry.key) {
      if (seen.has(entry.key)) continue;
      seen.add(entry.key);
    }
    let bucket: SpendingBucket | undefined;
    if (win.hourly) {
      const idx = Math.min(
        win.buckets.length - 1,
        Math.floor((entry.time - win.startMs) / HOUR_MS),
      );
      bucket = idx >= 0 ? win.buckets[idx] : undefined;
    } else {
      bucket = win.bucketByDay.get(formatDayMs(entry.time));
    }
    if (!bucket) continue;
    const row = getOrCreateRow(bucket, entry.provider, entry.model);
    add(row.values, entry.values);
    addSession(entry.provider, entry.sessionId);
  }
  return {
    days: request.days,
    folder: request.folder,
    sinceDay: win.sinceDay,
    untilDay: win.untilDay,
    sinceTime: win.sinceTime,
    untilTime: win.untilTime,
    partial,
    refreshing,
    scanDurationMs,
    sessions: allSessions.size,
    providerSessions: PROVIDERS.map((p) => ({
      provider: p,
      sessions: sessionsByProvider.get(p)?.size ?? 0,
    })).filter((s) => s.sessions > 0),
    buckets: win.buckets,
  };
}

const fileCache = new Map<string, CachedFile>();
const fileMetaCache = new WeakMap<CachedFile, FileMeta>();
const fileRollupCache = new WeakMap<CachedFile, FileRollup>();
const keyCounts = new Map<string, number>();
let collisionVersion = 0;
let fileCacheVersion = 0;
let diskCacheLoaded = false;
let diskLoadPromise: Promise<void> | null = null;
let diskSummaryLoaded = false;
let diskSummaryLoadPromise: Promise<void> | null = null;
let scanDirty = false;
let summaryDirty = false;
let persistTimer: ReturnType<typeof setTimeout> | null = null;
let lastScanCompletedAt = 0;
let lastScanCutoff = Number.POSITIVE_INFINITY;

const memorySummaries = new Map<string, { report: Spending; version: number; scannedAt: number }>();
const diskSummaries = new Map<string, Spending>();
let diskSummaryFingerprint: { size: number; mtimeMs: number } | null = null;

function cacheDirPath(): string {
  const base = process.env.XDG_CACHE_HOME || join(homedir(), ".cache");
  return join(base, "claudesaurus");
}

function scanCachePath(): string {
  return join(cacheDirPath(), `usage-scan-cache-v${CACHE_VERSION}.json`);
}

function summaryCachePath(): string {
  return join(cacheDirPath(), `usage-summary-cache-v${CACHE_VERSION}.json`);
}

function computeEntryBounds(entries: Entry[]) {
  let minTime = Number.POSITIVE_INFINITY;
  let maxTime = Number.NEGATIVE_INFINITY;
  for (const entry of entries) {
    if (entry.time < minTime) minTime = entry.time;
    if (entry.time > maxTime) maxTime = entry.time;
  }
  return { minTime, maxTime };
}

function getFileMeta(cached: CachedFile): FileMeta {
  const existing = fileMetaCache.get(cached);
  if (existing) return existing;
  let hasInternalDup = false;
  const keys = new Set<string>();
  for (const entry of cached.entries) {
    if (entry.key) {
      if (keys.has(entry.key)) hasInternalDup = true;
      else keys.add(entry.key);
    }
  }
  const meta: FileMeta = {
    minTime: cached.minTime,
    maxTime: cached.maxTime,
    uniqueKeys: [...keys],
    hasInternalDup,
    isolatedAtVersion: -1,
    isolated: cached.compacted !== null,
  };
  fileMetaCache.set(cached, meta);
  return meta;
}

function addKeyCounts(cached: CachedFile) {
  if (cached.compacted !== null) return;
  for (const key of getFileMeta(cached).uniqueKeys) {
    const next = (keyCounts.get(key) ?? 0) + 1;
    keyCounts.set(key, next);
    if (next === 2) collisionVersion += 1;
  }
}

function removeKeyCounts(cached: CachedFile) {
  if (cached.compacted !== null) return;
  for (const key of getFileMeta(cached).uniqueKeys) {
    const prev = keyCounts.get(key);
    if (prev === undefined) continue;
    if (prev <= 1) keyCounts.delete(key);
    else {
      keyCounts.set(key, prev - 1);
      if (prev === 2) collisionVersion += 1;
    }
  }
}

function setCachedFile(path: string, cached: CachedFile) {
  const prev = fileCache.get(path);
  if (prev) removeKeyCounts(prev);
  addKeyCounts(cached);
  fileCache.set(path, cached);
  fileCacheVersion += 1;
}

function deleteCachedFile(path: string): boolean {
  const prev = fileCache.get(path);
  if (!prev) return false;
  removeKeyCounts(prev);
  fileCache.delete(path);
  fileCacheVersion += 1;
  return true;
}

function isIsolatedFile(cached: CachedFile): boolean {
  if (cached.compacted !== null) return true;
  const meta = getFileMeta(cached);
  if (meta.hasInternalDup) return false;
  if (meta.isolatedAtVersion === collisionVersion) return meta.isolated;
  let isolated = true;
  for (const key of meta.uniqueKeys) {
    if (keyCounts.get(key) !== 1) {
      isolated = false;
      break;
    }
  }
  meta.isolated = isolated;
  meta.isolatedAtVersion = collisionVersion;
  return isolated;
}

function buildRollupBuckets(entries: Entry[]): PreAggBucket[] {
  const byKey = new Map<
    string,
    {
      day: string;
      folder: string;
      provider: Provider;
      model: string;
      values: Totals;
      sessions: Set<string>;
    }
  >();
  for (const entry of entries) {
    if (!entry.values.tokens) continue;
    const day = formatDayMs(entry.time);
    const k = `${day}\0${entry.folder}\0${entry.provider}\0${entry.model}`;
    let bucket = byKey.get(k);
    if (!bucket) {
      bucket = {
        day,
        folder: entry.folder,
        provider: entry.provider,
        model: entry.model,
        values: totals(),
        sessions: new Set<string>(),
      };
      byKey.set(k, bucket);
    }
    add(bucket.values, entry.values);
    if (entry.sessionId) bucket.sessions.add(entry.sessionId);
  }
  const buckets: PreAggBucket[] = [];
  for (const b of byKey.values()) {
    buckets.push({
      day: b.day,
      folder: b.folder,
      provider: b.provider,
      model: b.model,
      values: b.values,
      sessions: [...b.sessions],
    });
  }
  return buckets;
}

function getFileRollup(cached: CachedFile): PreAggBucket[] {
  if (cached.compacted !== null) return cached.compacted;
  const existing = fileRollupCache.get(cached);
  if (existing && existing.tz === LOCAL_TZ) return existing.buckets;
  const buckets = buildRollupBuckets(cached.entries);
  fileRollupCache.set(cached, { tz: LOCAL_TZ, buckets });
  return buckets;
}

function summaryKey(
  request: RequestRange,
  cwd: string,
  sinceDay: string,
  untilDay: string,
): string {
  return `${request.days}|${request.folder ? cwd : ""}|${sinceDay}|${untilDay}`;
}

function requestIsDailyCacheable(report: Spending): boolean {
  return report.days !== 1 && !report.partial && !report.refreshing;
}

function rememberMemorySummary(key: string, report: Spending, scannedAt: number) {
  if (memorySummaries.has(key)) memorySummaries.delete(key);
  memorySummaries.set(key, { report, version: fileCacheVersion, scannedAt });
  if (memorySummaries.size > MAX_SUMMARY_CACHE) {
    const oldest = memorySummaries.keys().next().value;
    if (oldest !== undefined) memorySummaries.delete(oldest);
  }
  if (requestIsDailyCacheable(report)) {
    if (diskSummaries.has(key)) diskSummaries.delete(key);
    diskSummaries.set(key, report);
    if (diskSummaries.size > MAX_SUMMARY_CACHE) {
      const oldest = diskSummaries.keys().next().value;
      if (oldest !== undefined) diskSummaries.delete(oldest);
    }
    summaryDirty = true;
  }
}

function summarizeFromCache(
  request: RequestRange,
  now: Date,
  cwd: string,
  partial: boolean,
  refreshing: boolean,
  scanDurationMs: number,
): Spending {
  const win = buildWindow(request, now);
  const seen = new Set<string>();
  const sessionsByProvider = new Map<Provider, Set<string>>();
  const allSessions = new Set<string>();
  const addSession = (provider: Provider, sessionId: string) => {
    if (!sessionId) return;
    allSessions.add(`${provider}:${sessionId}`);
    let set = sessionsByProvider.get(provider);
    if (!set) {
      set = new Set<string>();
      sessionsByProvider.set(provider, set);
    }
    set.add(sessionId);
  };
  for (const cached of fileCache.values()) {
    if (cached.compacted === null && cached.entries.length === 0) continue;
    if (cached.maxTime < win.startMs || cached.minTime > win.endMs) continue;
    if (!win.hourly && isIsolatedFile(cached)) {
      const buckets = getFileRollup(cached);
      for (const b of buckets) {
        if (request.folder && b.folder !== cwd) continue;
        const bucket = win.bucketByDay.get(b.day);
        if (!bucket) continue;
        const row = getOrCreateRow(bucket, b.provider, b.model);
        add(row.values, b.values);
        for (const sid of b.sessions) addSession(b.provider, sid);
      }
      continue;
    }
    for (const entry of cached.entries) {
      if (
        entry.time < win.startMs ||
        entry.time > win.endMs ||
        !entry.values.tokens ||
        (request.folder && entry.folder !== cwd)
      ) {
        continue;
      }
      if (entry.key) {
        if (seen.has(entry.key)) continue;
        seen.add(entry.key);
      }
      let bucket: SpendingBucket | undefined;
      if (win.hourly) {
        const idx = Math.min(
          win.buckets.length - 1,
          Math.floor((entry.time - win.startMs) / HOUR_MS),
        );
        bucket = idx >= 0 ? win.buckets[idx] : undefined;
      } else {
        bucket = win.bucketByDay.get(formatDayMs(entry.time));
      }
      if (!bucket) continue;
      const row = getOrCreateRow(bucket, entry.provider, entry.model);
      add(row.values, entry.values);
      addSession(entry.provider, entry.sessionId);
    }
  }
  return {
    days: request.days,
    folder: request.folder,
    sinceDay: win.sinceDay,
    untilDay: win.untilDay,
    sinceTime: win.sinceTime,
    untilTime: win.untilTime,
    partial,
    refreshing,
    scanDurationMs,
    sessions: allSessions.size,
    providerSessions: PROVIDERS.map((p) => ({
      provider: p,
      sessions: sessionsByProvider.get(p)?.size ?? 0,
    })).filter((s) => s.sessions > 0),
    buckets: win.buckets,
  };
}

function internString(table: string[], index: Map<string, number>, value: string): number {
  const existing = index.get(value);
  if (existing !== undefined) return existing;
  const next = table.length;
  table.push(value);
  index.set(value, next);
  return next;
}

function encodeScanCache(): string {
  const models: string[] = [];
  const sessions: string[] = [];
  const folders: string[] = [];
  const modelIdx = new Map<string, number>();
  const sessionIdx = new Map<string, number>();
  const folderIdx = new Map<string, number>();
  const files: Record<string, SerializedFile> = {};
  const compactBefore = Date.now() - COMPACT_AGE_MS;
  for (const [path, cached] of fileCache) {
    const base: SerializedFile = {
      s: cached.size,
      m: cached.mtimeMs,
      p: cached.provider,
      fi: cached.position.fileId,
      o: cached.position.offset,
      gl: cached.position.guardLen,
      gh: cached.position.guardHash,
      cs: cached.position.codex,
      min: Number.isFinite(cached.minTime) ? cached.minTime : 0,
      max: Number.isFinite(cached.maxTime) ? cached.maxTime : 0,
    };
    const canCompact =
      cached.compacted !== null || (cached.mtimeMs < compactBefore && isIsolatedFile(cached));
    if (canCompact) {
      const buckets = getFileRollup(cached);
      base.b = buckets.map((b) => [
        b.day,
        internString(folders, folderIdx, b.folder),
        internString(models, modelIdx, b.model),
        b.values.cost,
        b.values.input,
        b.values.read,
        b.values.write,
        b.values.output,
        b.values.reasoning,
        b.values.savings,
        b.values.unpriced,
        b.values.tokens,
        b.values.records,
        b.values.unpricedRecords,
        b.values.inputCost,
        b.values.readCost,
        b.values.writeCost,
        b.values.outputCost,
        b.values.fastCost,
        b.values.ultrafastCost,
        b.values.speedPremium,
        b.sessions.map((s) => internString(sessions, sessionIdx, s)),
      ]);
    } else {
      base.r = cached.entries.map((e) => [
        e.time,
        internString(models, modelIdx, e.model),
        internString(sessions, sessionIdx, e.sessionId),
        internString(folders, folderIdx, e.folder),
        e.input,
        e.read,
        e.write,
        e.output,
        e.reasoning,
        e.key,
        e.reportedCost,
        SPEEDS.indexOf(e.speed),
        e.cache1h,
      ]);
    }
    files[path] = base;
  }
  const doc: DiskScanCache = {
    version: CACHE_VERSION,
    tz: LOCAL_TZ,
    models,
    sessions,
    folders,
    files,
  };
  return JSON.stringify(doc);
}

function decodeCompactedBuckets(
  rawBuckets: SerializedBucket[],
  provider: Provider,
  models: string[],
  sessions: string[],
  folders: string[],
): PreAggBucket[] {
  const out: PreAggBucket[] = [];
  for (const rb of rawBuckets) {
    if (!Array.isArray(rb) || rb.length < 22) continue;
    const day = rb[0];
    const folder = folders[rb[1]] ?? "";
    const model = models[rb[2]];
    if (!isString(day) || !isString(model)) continue;
    const values = totals();
    values.cost = nonNeg(rb[3]);
    values.input = nonNeg(rb[4]);
    values.read = nonNeg(rb[5]);
    values.write = nonNeg(rb[6]);
    values.output = nonNeg(rb[7]);
    values.reasoning = nonNeg(rb[8]);
    values.savings = nonNeg(rb[9]);
    values.unpriced = nonNeg(rb[10]);
    values.tokens = nonNeg(rb[11]);
    values.records = nonNeg(rb[12]);
    values.unpricedRecords = nonNeg(rb[13]);
    values.inputCost = nonNeg(rb[14]);
    values.readCost = nonNeg(rb[15]);
    values.writeCost = nonNeg(rb[16]);
    values.outputCost = nonNeg(rb[17]);
    values.fastCost = nonNeg(rb[18]);
    values.ultrafastCost = nonNeg(rb[19]);
    values.speedPremium = nonNeg(rb[20]);
    const sids: string[] = [];
    if (Array.isArray(rb[21])) {
      for (const idx of rb[21]) {
        const s = sessions[idx];
        if (isString(s) && s.length > 0) sids.push(s);
      }
    }
    out.push({ day, folder, provider, model, values, sessions: sids });
  }
  return out;
}

function decodeScanCache(raw: string) {
  let parsed: DiskScanCache;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return;
  }
  if (
    !isPlainObject(parsed) ||
    parsed.version !== CACHE_VERSION ||
    !Array.isArray(parsed.models) ||
    !Array.isArray(parsed.sessions) ||
    !Array.isArray(parsed.folders) ||
    !isPlainObject(parsed.files)
  ) {
    return;
  }
  const sameTz = parsed.tz === LOCAL_TZ;
  const { models, sessions, folders, files } = parsed;
  for (const [path, sf] of Object.entries(files)) {
    if (!isPlainObject(sf)) continue;
    if (sf.p !== "claude" && sf.p !== "codex" && sf.p !== "grok") continue;
    if (!Number.isFinite(sf.s) || !Number.isFinite(sf.m)) continue;
    const position: FilePosition = {
      fileId: isString(sf.fi) ? sf.fi : "",
      offset: nonNeg(sf.o),
      guardLen: nonNeg(sf.gl),
      guardHash: nonNeg(sf.gh),
      codex: isPlainObject(sf.cs) ? sf.cs : null,
    };
    if (Array.isArray(sf.b)) {
      if (!sameTz) continue;
      const compacted = decodeCompactedBuckets(sf.b, sf.p, models, sessions, folders);
      const minTime = sf.min > 0 ? sf.min : Number.POSITIVE_INFINITY;
      const maxTime = sf.max > 0 ? sf.max : Number.NEGATIVE_INFINITY;
      setCachedFile(path, {
        size: sf.s,
        mtimeMs: sf.m,
        provider: sf.p,
        entries: [],
        compacted,
        minTime,
        maxTime,
        position,
      });
      continue;
    }
    if (!Array.isArray(sf.r)) continue;
    const entries: Entry[] = [];
    for (const rec of sf.r) {
      if (!Array.isArray(rec) || rec.length < 13) continue;
      const time = rec[0];
      const model = models[rec[1]];
      const sessionId = sessions[rec[2]] ?? "";
      const folder = folders[rec[3]] ?? "";
      if (!Number.isFinite(time) || !isString(model)) continue;
      const speed = SPEEDS[rec[11]] ?? "standard";
      entries.push(
        makeEntry(
          sf.p,
          time,
          model,
          sessionId,
          folder,
          isString(rec[9]) ? rec[9] : "",
          speed,
          nonNeg(rec[12]),
          finiteNonNegOrNull(rec[10]),
          nonNeg(rec[4]),
          nonNeg(rec[5]),
          nonNeg(rec[6]),
          nonNeg(rec[7]),
          nonNeg(rec[8]),
        ),
      );
    }
    const bounds = computeEntryBounds(entries);
    setCachedFile(path, {
      size: sf.s,
      mtimeMs: sf.m,
      provider: sf.p,
      entries,
      compacted: null,
      minTime: bounds.minTime,
      maxTime: bounds.maxTime,
      position,
    });
  }
}

async function atomicWrite(target: string, content: string) {
  await mkdir(dirname(target), { recursive: true });
  const temp = `${target}.${process.pid}.${Date.now()}.tmp`;
  await writeFile(temp, content, "utf8");
  await rename(temp, target);
}

async function persistCachesNow() {
  if (!scanDirty && !summaryDirty) return;
  try {
    if (scanDirty) {
      scanDirty = false;
      await atomicWrite(scanCachePath(), encodeScanCache());
    }
    if (summaryDirty && diskSummaries.size > 0) {
      summaryDirty = false;
      const st = await stat(scanCachePath()).catch(() => null);
      if (st) {
        const doc: DiskSummaryCache = {
          version: CACHE_VERSION,
          tz: LOCAL_TZ,
          scanSize: st.size,
          scanMtimeMs: st.mtimeMs,
          entries: [...diskSummaries.entries()].map(([key, report]) => ({ key, report })),
        };
        await atomicWrite(summaryCachePath(), JSON.stringify(doc));
        diskSummaryFingerprint = { size: st.size, mtimeMs: st.mtimeMs };
      }
    }
  } catch {
    scanDirty = false;
    summaryDirty = false;
  }
}

function schedulePersist() {
  if (!scanDirty && !summaryDirty) return;
  if (persistTimer) return;
  persistTimer = setTimeout(() => {
    persistTimer = null;
    void persistCachesNow();
  }, 1500);
  persistTimer.unref();
}

export async function flushSpendingCache() {
  if (persistTimer) {
    clearTimeout(persistTimer);
    persistTimer = null;
  }
  await persistCachesNow();
}

async function ensureDiskSummaryLoaded() {
  if (diskSummaryLoaded) return;
  if (!diskSummaryLoadPromise) {
    diskSummaryLoadPromise = (async () => {
      try {
        const [raw, scanSt] = await Promise.all([
          readFile(summaryCachePath(), "utf8"),
          stat(scanCachePath()),
        ]);
        const parsed: DiskSummaryCache = JSON.parse(raw);
        if (
          isPlainObject(parsed) &&
          parsed.version === CACHE_VERSION &&
          parsed.tz === LOCAL_TZ &&
          parsed.scanSize === scanSt.size &&
          parsed.scanMtimeMs === scanSt.mtimeMs &&
          Array.isArray(parsed.entries)
        ) {
          diskSummaryFingerprint = { size: scanSt.size, mtimeMs: scanSt.mtimeMs };
          for (const item of parsed.entries) {
            if (isPlainObject(item) && isString(item.key) && isPlainObject(item.report)) {
              diskSummaries.set(item.key, item.report);
            }
          }
        }
      } catch {
        diskSummaryFingerprint = null;
      } finally {
        diskSummaryLoaded = true;
      }
    })();
  }
  await diskSummaryLoadPromise;
}

async function ensureDiskCacheLoaded() {
  if (diskCacheLoaded) return;
  if (!diskLoadPromise) {
    diskLoadPromise = (async () => {
      try {
        const raw = await readFile(scanCachePath(), "utf8");
        decodeScanCache(raw);
      } catch {
        return;
      } finally {
        diskCacheLoaded = true;
      }
    })();
  }
  await diskLoadPromise;
}

export function warmSpendingCache() {
  void ensureDiskSummaryLoaded();
  void ensureDiskCacheLoaded();
}

type SourceSpec = {
  dir: string;
  provider: Provider;
  fileName?: string;
};

function providerSources(): SourceSpec[] {
  const home = homedir();
  const claudeDir = process.env.CLAUDE_CONFIG_DIR || join(home, ".claude");
  const codexDir = process.env.CODEX_HOME || join(home, ".codex");
  const grokDir = process.env.GROK_HOME || join(home, ".grok");
  return [
    { dir: join(claudeDir, "projects"), provider: "claude" },
    { dir: join(codexDir, "sessions"), provider: "codex" },
    { dir: join(codexDir, "archived_sessions"), provider: "codex" },
    { dir: join(grokDir, "sessions"), provider: "grok", fileName: "updates.jsonl" },
  ];
}

type FoundFile = {
  path: string;
  provider: Provider;
  size: number;
  mtimeMs: number;
};

async function collectSourceFiles(
  source: SourceSpec,
  cutoff: number,
  allWalked: Set<string>,
): Promise<{ files: FoundFile[]; partial: boolean }> {
  let partial = false;
  const candidates: string[] = [];
  const walk = async (dir: string, depth: number, allowMissing: boolean) => {
    let entries: Dirent[];
    try {
      entries = await readdir(dir, { withFileTypes: true });
    } catch (error) {
      if (!allowMissing && (!ENOENT_SCHEMA.safeParse(error).success || depth > 0)) partial = true;
      return;
    }
    const subdirs: Promise<void>[] = [];
    for (const entry of entries) {
      const full = join(dir, entry.name);
      if (entry.isDirectory()) {
        if (source.provider === "claude" && depth === 1) {
          subdirs.push(walk(join(full, "subagents"), depth + 2, true));
          continue;
        }
        if (source.provider === "grok" && depth === 1) {
          const updates = join(full, "updates.jsonl");
          candidates.push(updates);
          allWalked.add(updates);
          continue;
        }
        subdirs.push(walk(full, depth + 1, false));
      } else if (entry.isFile()) {
        if (source.fileName ? entry.name === source.fileName : entry.name.endsWith(".jsonl")) {
          candidates.push(full);
          allWalked.add(full);
        }
      }
    }
    if (subdirs.length > 0) await Promise.all(subdirs);
  };
  await walk(source.dir, 0, false);
  if (candidates.length === 0) return { files: [], partial };
  const found: FoundFile[] = [];
  let cursor = 0;
  const worker = async () => {
    while (cursor < candidates.length) {
      const path = candidates[cursor++];
      if (!path) break;
      try {
        const st = await stat(path);
        if (st.mtimeMs >= cutoff) {
          found.push({
            path,
            provider: source.provider,
            size: st.size,
            mtimeMs: st.mtimeMs,
          });
        }
      } catch (error) {
        if (!ENOENT_SCHEMA.safeParse(error).success) partial = true;
      }
    }
  };
  const workers = Math.min(STAT_CONCURRENCY, candidates.length);
  await Promise.all(Array.from({ length: workers }, worker));
  return { files: found, partial };
}

async function parseFilesConcurrent(files: FoundFile[]): Promise<boolean> {
  const toParse: FoundFile[] = [];
  for (const file of files) {
    const cached = fileCache.get(file.path);
    if (
      cached &&
      cached.provider === file.provider &&
      cached.size === file.size &&
      cached.mtimeMs === file.mtimeMs
    ) {
      continue;
    }
    toParse.push(file);
  }
  if (toParse.length === 0) return false;
  let partial = false;
  let cursor = 0;
  const worker = async () => {
    while (cursor < toParse.length) {
      const file = toParse[cursor++];
      if (!file) break;
      const prev = fileCache.get(file.path);
      const prevPos =
        prev && prev.compacted === null && prev.provider === file.provider && file.size >= prev.size
          ? prev.position
          : undefined;
      try {
        const result = await readTranscriptFile(file.path, file.provider, prevPos);
        const merged =
          result.resumed && prev
            ? dedupeFileEntries([...prev.entries, ...result.entries])
            : dedupeFileEntries(result.entries);
        const bounds = computeEntryBounds(merged);
        setCachedFile(file.path, {
          size: file.size,
          mtimeMs: file.mtimeMs,
          provider: file.provider,
          entries: merged,
          compacted: null,
          minTime: bounds.minTime,
          maxTime: bounds.maxTime,
          position: result.position,
        });
        scanDirty = true;
      } catch {
        partial = true;
      }
    }
  };
  const workers = Math.min(PARSE_CONCURRENCY, toParse.length);
  await Promise.all(Array.from({ length: workers }, worker));
  return partial;
}

export async function spendingFast(request: RequestRange, cwd: string): Promise<Spending | null> {
  if (request.force) return null;
  const t0 = performance.now();
  const now = new Date();
  const win = buildWindow(request, now);
  const key = summaryKey(request, cwd, win.sinceDay, win.untilDay);
  const cutoff = win.startMs - DAY_MS;

  const mem = memorySummaries.get(key);
  if (mem && mem.version === fileCacheVersion && now.getTime() - mem.scannedAt <= FRESH_SCAN_MS) {
    return {
      ...mem.report,
      refreshing: false,
      scanDurationMs: Math.max(0, Math.round(performance.now() - t0)),
    };
  }

  if (
    diskCacheLoaded &&
    lastScanCompletedAt > 0 &&
    now.getTime() - lastScanCompletedAt <= FRESH_SCAN_MS &&
    lastScanCutoff <= cutoff
  ) {
    const report = summarizeFromCache(
      request,
      now,
      cwd,
      false,
      false,
      Math.max(0, Math.round(performance.now() - t0)),
    );
    rememberMemorySummary(key, report, lastScanCompletedAt);
    schedulePersist();
    return report;
  }

  if (diskCacheLoaded && fileCache.size > 0) {
    return summarizeFromCache(
      request,
      now,
      cwd,
      false,
      true,
      Math.max(0, Math.round(performance.now() - t0)),
    );
  }

  if (request.days !== 1) {
    await ensureDiskSummaryLoaded();
    const cached = diskSummaries.get(key);
    if (cached && diskSummaryFingerprint) {
      return {
        ...cached,
        refreshing: true,
        scanDurationMs: Math.max(0, Math.round(performance.now() - t0)),
      };
    }
  }
  return null;
}

export async function spending(request: RequestRange, cwd: string): Promise<Spending> {
  const t0 = performance.now();
  const now = new Date();
  const win = buildWindow(request, now);
  const key = summaryKey(request, cwd, win.sinceDay, win.untilDay);
  const cutoff = win.startMs - DAY_MS;

  if (
    !request.force &&
    diskCacheLoaded &&
    lastScanCompletedAt > 0 &&
    now.getTime() - lastScanCompletedAt <= FRESH_SCAN_MS &&
    lastScanCutoff <= cutoff
  ) {
    const mem = memorySummaries.get(key);
    if (mem && mem.version === fileCacheVersion) {
      return {
        ...mem.report,
        refreshing: false,
        scanDurationMs: Math.max(0, Math.round(performance.now() - t0)),
      };
    }
    const report = summarizeFromCache(
      request,
      now,
      cwd,
      false,
      false,
      Math.max(0, Math.round(performance.now() - t0)),
    );
    rememberMemorySummary(key, report, lastScanCompletedAt);
    schedulePersist();
    return report;
  }

  const allWalked = new Set<string>();
  const sources = providerSources();
  const [, results] = await Promise.all([
    ensureDiskCacheLoaded(),
    Promise.all(sources.map((source) => collectSourceFiles(source, cutoff, allWalked))),
  ]);
  let partial = false;
  const files: FoundFile[] = [];
  for (const res of results) {
    if (res.partial) partial = true;
    for (const f of res.files) files.push(f);
  }
  const parsePartial = await parseFilesConcurrent(files);
  if (parsePartial) partial = true;

  if (!partial) {
    for (const path of fileCache.keys()) {
      if (!allWalked.has(path)) {
        if (deleteCachedFile(path)) scanDirty = true;
      }
    }
    const doneAt = Date.now();
    if (doneAt - lastScanCompletedAt > FRESH_SCAN_MS) {
      lastScanCutoff = cutoff;
    } else {
      lastScanCutoff = Math.min(lastScanCutoff, cutoff);
    }
    lastScanCompletedAt = doneAt;
  }

  const report = summarizeFromCache(
    request,
    now,
    cwd,
    partial,
    false,
    Math.max(0, Math.round(performance.now() - t0)),
  );
  if (!partial) {
    rememberMemorySummary(key, report, lastScanCompletedAt);
  }
  schedulePersist();
  return report;
}

export function resetSpendingCacheForTest() {
  fileCache.clear();
  keyCounts.clear();
  memorySummaries.clear();
  diskSummaries.clear();
  collisionVersion = 0;
  fileCacheVersion = 0;
  lastScanCompletedAt = 0;
  lastScanCutoff = Number.POSITIVE_INFINITY;
  diskCacheLoaded = false;
  diskLoadPromise = null;
  diskSummaryLoaded = false;
  diskSummaryLoadPromise = null;
  scanDirty = false;
  summaryDirty = false;
}
