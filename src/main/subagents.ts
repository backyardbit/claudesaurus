import { execFile, spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import readline from "node:readline";
import { promisify } from "node:util";
import { z } from "zod";
import { preparePane } from "../native/children";
import type { SubagentInfo, SubagentStatus } from "../shared/protocol";
import { isLive, parentMessage, UPDATE_TAG } from "../shared/subagents";
import { sendToChat, socketOf } from "./chatSocket";
import type { createHostPreparer } from "./hosts";
import { type Link, openLink, remoteSockets } from "./links";
import { agentName, isSupported, resolveAgentId, unsupportedAgent } from "./registry";
import {
  claudesaurusCommand,
  focusPane,
  onHost,
  rex,
  rexBlock,
  rexJson,
  setBlockTheme,
  themeEnvArgs,
} from "./rexPanes";
import { statusApp } from "./status";
import type { TerminalTheme } from "./theme";
import { clip, statePath } from "./util";

const run = promisify(execFile);

const WorktreeSchema = z.object({ path: z.string(), branch: z.string() });
type Worktree = z.infer<typeof WorktreeSchema>;
const StoredSubagentSchema = z.object({
  id: z.string(),
  agentId: z.string(),
  agentName: z.string(),
  title: z.string(),
  status: z.enum([
    "starting",
    "working",
    "blocked",
    "asking",
    "done",
    "failed",
    "cancelled",
    "closed",
  ]),
  activity: z.string().nullable(),
  startedAt: z.number(),
  endedAt: z.number().nullable(),
  resultFile: z.string(),
  seenWork: z.boolean(),
  worktree: WorktreeSchema.nullable().default(null),
  question: z.string().nullable().default(null),
  pane: z.string().nullable().default(null),
  cwd: z.string().nullable().default(null),
  host: z.string().nullable().default(null),
  link: z.string().nullable().default(null),
});

export type Subagent = z.infer<typeof StoredSubagentSchema>;
type SpawnRequest = {
  agent: string | null;
  title: string;
  task: string;
  model: string | null;
  effort: string | null;
  isolation: "shared" | "worktree";
  host: string | null;
};

const ended = (subagent: Subagent, status: SubagentStatus, now: number): Subagent => ({
  ...subagent,
  status,
  endedAt: now,
});

export function applyPaneStatus(
  subagent: Subagent,
  state: string,
  message: string | null,
  now: number,
): Subagent {
  switch (state) {
    case "working":
    case "blocked":
      return {
        ...subagent,
        status: state,
        seenWork: true,
        activity: message ?? subagent.activity,
        endedAt: null,
      };
    case "done":
      if (!isLive(subagent)) return subagent;
      return subagent.question !== null
        ? { ...subagent, seenWork: true, status: "asking" }
        : ended({ ...subagent, seenWork: true }, "done", now);
    case "idle":
      if (!subagent.seenWork || !isLive(subagent)) return subagent;
      return subagent.question !== null
        ? { ...subagent, status: "asking" }
        : ended(subagent, "done", now);
    case "error":
      return { ...ended(subagent, "failed", now), activity: message ?? subagent.activity };
    default:
      return subagent;
  }
}

export const applyPaneClosed = (subagent: Subagent, now: number): Subagent =>
  isLive(subagent) ? ended(subagent, "closed", now) : subagent;

export function info(s: Subagent): SubagentInfo {
  return {
    id: s.id,
    agentId: s.agentId,
    agentName: s.agentName,
    title: s.title,
    status: s.status,
    activity: s.activity,
    startedAt: s.startedAt,
    endedAt: s.endedAt,
    branch: s.worktree?.branch ?? null,
    host: s.host,
  };
}

const RunResultSchema = z.object({
  window_id: z.string().optional(),
  block_ids: z.array(z.string()),
});
const NewSessionSchema = z.object({
  session_id: z.string(),
  initial_windows: z.array(z.object({ block_ids: z.array(z.string()) })),
});
const SessionSchema = z.object({ windows: z.array(z.unknown()).default([]) });
const BlockSessionSchema = z.object({ session_id: z.string() });
const StatusRecordSchema = z.object({
  state: z.string(),
  msg: z.string().nullish(),
  app: z.string().nullish(),
  effective_app: z.string().nullish(),
  updated_at: z.string().nullish(),
});
export type StatusRecord = z.infer<typeof StatusRecordSchema>;
const ProgramStatusSchema = z.object({ records: z.array(StatusRecordSchema) });
const RexEventSchema = z.object({
  payload: z.object({
    event: z.discriminatedUnion("type", [
      z.object({
        type: z.literal("block_event"),
        payload: z.object({
          block_id: z.string(),
          name: z.string(),
          payload: z.object({ record: StatusRecordSchema.optional() }).catch({}),
        }),
      }),
      z.object({ type: z.literal("block_closed"), payload: z.object({ block_id: z.string() }) }),
    ]),
  }),
});

export function pickStatusRecord(records: StatusRecord[], agentId: string): StatusRecord | null {
  if (records.length === 0) return null;
  const expected = statusApp(agentId);
  const matching = records.filter((r) => (r.effective_app ?? r.app) === expected);
  const pool = matching.length > 0 ? matching : records;
  return pool.reduce((latest, candidate) => {
    const latestTime = latest.updated_at ? Date.parse(latest.updated_at) : Number.NaN;
    const candidateTime = candidate.updated_at ? Date.parse(candidate.updated_at) : Number.NaN;
    if (Number.isNaN(candidateTime)) return latest;
    if (Number.isNaN(latestTime) || candidateTime >= latestTime) return candidate;
    return latest;
  });
}

const MAX_REPLY_LENGTH = 6000;
const SUMMARY_LENGTH = 120;
const RESTART_DELAY_MS = 2000;
const RECONCILE_INTERVAL_MS = 5000;
const WAKE_DELAY_MS = 1500;
const TIDY_DELAY_MS = 1000;
const TURN_OVER = new Set(["idle", "done", "error"]);

function lastReply(file: string) {
  try {
    const text = fs.readFileSync(file, "utf8").trim();
    return text.length > MAX_REPLY_LENGTH ? `${text.slice(0, MAX_REPLY_LENGTH)}…` : text;
  } catch {
    return "";
  }
}

export const sessionFile = (resultFile: string) => `${resultFile}.session`;
const paneOf = (subagent: Subagent) => subagent.pane ?? subagent.id;

function writePrompt(folder: string, text: string) {
  const file = path.join(fs.mkdtempSync(path.join(folder, "prompt-")), "prompt.md");
  fs.writeFileSync(file, text);
  return file;
}

function outcome(subagent: Subagent) {
  switch (subagent.status) {
    case "failed":
      return `failed${subagent.activity ? ` (${subagent.activity})` : ""}`;
    case "closed":
      return "was closed before it finished";
    case "blocked":
      return "is waiting on a permission prompt";
    default:
      return "finished";
  }
}

type Update = { subagent: Subagent; reply: string };

function updatePart({ subagent, reply }: Update) {
  if (subagent.question !== null) {
    return `Subagent "${subagent.title}" (${subagent.agentName}, ${subagent.id}) asks:\n\n${subagent.question}\n\nAnswer it with message_subagent and its id when the answer follows from the task, this conversation or what you know; otherwise ask the user and pass their answer on.`;
  }
  const head = `Subagent "${subagent.title}" (${subagent.agentName}, ${subagent.id}) ${outcome(subagent)}.`;
  if (subagent.status === "blocked") {
    const question = subagent.activity ? ` It asks: ${subagent.activity}.` : "";
    return `${head}${question} Only the user can answer it, in the subagent's pane, so tell them that "${subagent.title}" needs them; the chat shows them where, so do not give its id.`;
  }
  const where = subagent.worktree
    ? ` Its commits are on branch ${subagent.worktree.branch}, not in your checkout. It works in the git worktree ${subagent.worktree.path}, which a later subagent reuses on another branch once nothing there is uncommitted.`
    : "";
  const body = reply ? ` Its last reply:\n\n${reply}` : " It sent no reply.";
  return `${head}${where}${body}`;
}

export const updateMessage = (updates: Update[]) =>
  `${UPDATE_TAG}\n${updates.map(updatePart).join("\n\n---\n\n")}\n</subagent-update>`;

const SPARE_WORKTREES = 2;
const CLAIM_MS = 600_000;
const LOCK_WAIT_MS = 30_000;

type PaneCheck = (pane: string) => Promise<boolean>;

const MissingBlockSchema = z.object({
  code: z.literal(3),
  stderr: z.string().includes("not found"),
});

export async function blockExists(id: string, inspect = rex) {
  try {
    await inspect(["block", "inspect", "-s", id, id]);
    return true;
  } catch (error) {
    return !MissingBlockSchema.safeParse(error).success;
  }
}

const git = async (cwd: string, ...args: string[]) =>
  (await run("git", ["-C", cwd, ...args])).stdout.trim();

export const paneFile = (worktree: string) => `${worktree}.pane`;

async function locked<T>(folder: string, work: () => Promise<T>) {
  const lock = path.join(folder, ".lock");
  const giveUp = Date.now() + LOCK_WAIT_MS;
  for (;;) {
    try {
      fs.mkdirSync(lock);
      break;
    } catch {
      if (Date.now() > giveUp) break;
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
  }
  try {
    return await work();
  } finally {
    fs.rmSync(lock, { recursive: true, force: true });
  }
}

function occupants(worktree: string) {
  try {
    return fs.readFileSync(paneFile(worktree), "utf8").split("\n").filter(Boolean);
  } catch {
    return null;
  }
}

export const occupy = (worktree: string, pane: string) =>
  fs.appendFileSync(paneFile(worktree), `${pane}\n`);

export const release = (worktree: string) => fs.utimesSync(paneFile(worktree), 0, 0);

async function isFree(worktree: string, branch: string | null, paneExists: PaneCheck) {
  const panes = occupants(worktree);
  if (panes === null) return false;
  if (panes.length === 0 && Date.now() - fs.statSync(paneFile(worktree)).mtimeMs < CLAIM_MS) {
    return false;
  }
  for (const pane of panes) if (await paneExists(pane)) return false;
  const kept =
    branch ??
    (await git(worktree, "for-each-ref", "--count=1", "--contains", "HEAD").catch(() => ""));
  if (!kept) return false;
  return git(worktree, "status", "--porcelain", "-unormal").then(
    (changes) => changes === "",
    () => false,
  );
}

async function dropMerged(top: string, branch: string | null, head: string) {
  if (!branch?.startsWith("claudesaurus/")) return;
  await git(top, "merge-base", "--is-ancestor", branch, head)
    .then(() => git(top, "branch", "-D", branch))
    .catch(() => {});
}

async function discard(top: string, worktree: string, branch: string | null, head: string) {
  await git(top, "worktree", "remove", worktree).catch(() => {});
  if (fs.existsSync(worktree)) return;
  fs.rmSync(paneFile(worktree), { force: true });
  await dropMerged(top, branch, head);
}

async function repository(cwd: string) {
  try {
    return await git(cwd, "rev-parse", "--show-toplevel");
  } catch {
    throw new Error("isolation: worktree needs the chat's folder to be in a git repository.");
  }
}

export const worktreePool = () => {
  const folder = statePath(["worktrees"]);
  fs.mkdirSync(folder, { recursive: true });
  return fs.realpathSync(folder);
};

export async function claimWorktree(
  cwd: string,
  name: string,
  branch: string | null,
  paneExists: PaneCheck,
) {
  const top = await repository(cwd);
  const folder = statePath(["worktrees"]);
  const pool = worktreePool();
  return locked(folder, async () => {
    const head = await git(top, "rev-parse", "HEAD");
    const free: { path: string; branch: string | null }[] = [];
    for (const entry of (await git(top, "worktree", "list", "--porcelain")).split("\n\n")) {
      const listed = entry.match(/^worktree (.*)$/m)?.[1];
      const on = entry.match(/^branch refs\/heads\/(.*)$/m)?.[1] ?? null;
      if (!listed || listed === top || path.dirname(listed) !== pool) continue;
      if (!fs.existsSync(listed)) await discard(top, listed, on, head);
      else if (await isFree(listed, on, paneExists)) free.push({ path: listed, branch: on });
    }
    const [reused, ...spare] = free;
    const onto = branch ? ["--no-track", "-b", branch] : ["--detach"];
    const switched =
      reused !== undefined &&
      (await git(reused.path, "checkout", "-q", ...onto, head).then(
        () => true,
        () => false,
      ));
    const taken = switched ? reused.path : path.join(folder, `${path.basename(top)}-${name}`);
    if (switched) await dropMerged(top, reused.branch, head);
    else
      await git(top, "worktree", "add", ...(branch ? ["-b", branch] : ["--detach"]), taken, head);
    fs.writeFileSync(paneFile(taken), "");
    for (const extra of spare.slice(SPARE_WORKTREES)) {
      await discard(top, extra.path, extra.branch, head);
    }
    return taken;
  });
}

export async function takeWorktree(cwd: string, title: string, paneExists: PaneCheck) {
  const top = await repository(cwd);
  const slug =
    title
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-|-$/g, "")
      .slice(0, 32) || "task";
  const name = `${slug}-${Math.random().toString(36).slice(2, 6)}`;
  const branch = `claudesaurus/${name}`;
  const worktree = await claimWorktree(top, name, branch, paneExists);
  return {
    worktree: { path: worktree, branch },
    cwd: path.join(worktree, path.relative(top, cwd)),
  };
}

export async function reclaimWorktree(
  cwd: string,
  subagent: Subagent & { worktree: Worktree },
  paneExists: PaneCheck,
) {
  const top = await repository(cwd);
  const { path: worktree, branch } = subagent.worktree;
  fs.mkdirSync(path.dirname(worktree), { recursive: true });
  await locked(path.dirname(worktree), async () => {
    const head = await git(top, "rev-parse", "HEAD");
    await git(top, "branch", "--no-track", branch, head).catch(() => {});
    if (!fs.existsSync(worktree)) {
      await git(top, "worktree", "add", "-f", worktree, branch);
    } else {
      const on = await git(worktree, "branch", "--show-current");
      const own = on === branch || occupants(worktree)?.includes(paneOf(subagent)) === true;
      if (!own && !(await isFree(worktree, on || null, paneExists))) {
        throw new Error(
          `"${subagent.title}" cannot be reopened now: another subagent is using its git worktree ${worktree}, or left uncommitted changes there. Its commits are on branch ${branch}. Message it again once that worktree is free, or start a new subagent and point it at the branch.`,
        );
      }
      if (!own) await git(worktree, "checkout", "-q", branch);
    }
    fs.writeFileSync(paneFile(worktree), "");
  });
}

const WatchedCommandSchema = z.object({ kind: z.literal("command") });

export function folderOnHost(cwd: string, home = os.homedir()) {
  const relative = path.relative(home, cwd);
  return relative.startsWith("..") || path.isAbsolute(relative) ? cwd : relative || ".";
}

const shownFolder = (folder: string) => (path.isAbsolute(folder) ? folder : `~/${folder}`);

export const sessionName = (chatTitle: string | null, cwd: string) =>
  `Subagents · ${clip(chatTitle?.replace(/\s+/g, " ").trim() || path.basename(cwd), 40)}`;

const storeFile = (sessionId: string) =>
  statePath(["subagents", `${sessionId.replace(/[^\w-]/g, "_")}.json`]);

export function loadSubagents(sessionId: string): Subagent[] {
  try {
    const stored = z
      .array(z.unknown())
      .parse(JSON.parse(fs.readFileSync(storeFile(sessionId), "utf8")));
    return z
      .array(StoredSubagentSchema)
      .parse(stored.filter((entry) => !WatchedCommandSchema.safeParse(entry).success));
  } catch {
    return [];
  }
}

export function saveSubagents(sessionId: string, subagents: Subagent[]) {
  const file = storeFile(sessionId);
  if (subagents.length === 0 && !fs.existsSync(file)) return;
  try {
    fs.mkdirSync(statePath(["subagents"]), { recursive: true });
    fs.writeFileSync(file, JSON.stringify(subagents));
  } catch {}
}

export function createSubagents(options: {
  cwd: string;
  defaultAgent(): string;
  currentModel(): string | null;
  modeCeiling(): number | null;
  chatTitle(): string | null;
  chatSocket(): string;
  theme?: () => TerminalTheme | null;
  hosts: ReturnType<typeof createHostPreparer>;
  onChange(subagents: Subagent[]): void;
  onFinished(message: string): void;
}) {
  let subagents: Subagent[] = [];
  const watchers = new Map<string, ReturnType<typeof spawn>>();
  const sessions = new Map<string, string>();
  const links = new Map<string, Link>();
  let opening = 0;
  let disposed = false;
  const gone = new Set<string>();
  let noticed: string[] = [];
  let wakeTimer: NodeJS.Timeout | null = null;
  let reconcileTimer: NodeJS.Timeout | null = null;
  let thisTurn = new Set<string>();
  const stopping = new Set<string>();
  const reopening = new Set<string>();

  const byId = (id: string) => subagents.find((s) => s.id === id);
  const inPane = (block: string) => subagents.find((s) => paneOf(s) === block);
  const label = () => sessionName(options.chatTitle(), options.cwd);

  function syncReconcile() {
    const needsReconcile = !disposed && subagents.some(isLive);
    if (needsReconcile && !reconcileTimer) {
      reconcileTimer = setInterval(() => {
        for (const s of subagents.filter(isLive)) void check(s, true);
      }, RECONCILE_INTERVAL_MS);
      reconcileTimer.unref();
    } else if (!needsReconcile && reconcileTimer) {
      clearInterval(reconcileTimer);
      reconcileTimer = null;
    }
  }

  function tellAgent(id: string) {
    if (!noticed.includes(id)) noticed.push(id);
    wakeTimer ??= setTimeout(() => {
      wakeTimer = null;
      const updates = subagents
        .filter(
          (s) =>
            noticed.includes(s.id) && (s.question !== null || s.status === "blocked" || !isLive(s)),
        )
        .map((subagent) => ({ subagent, reply: lastReply(subagent.resultFile) }));
      noticed = [];
      if (updates.length > 0) options.onFinished(updateMessage(updates));
    }, WAKE_DELAY_MS);
  }

  function change(next: Subagent[]) {
    subagents = next;
    syncReconcile();
    options.onChange(subagents);
  }

  function update(id: string, step: (subagent: Subagent) => Subagent, notify = true) {
    const before = byId(id);
    const next = subagents.map((s) => {
      if (s.id !== id) return s;
      const after = step(s);
      if (after.status !== "done" || s.status === "done") return after;
      const [line] = lastReply(after.resultFile).split("\n");
      return line ? { ...after, activity: line.slice(0, SUMMARY_LENGTH) } : after;
    });
    if (!next.some((s, i) => s !== subagents[i])) return;
    change(next);
    const after = byId(id);
    if (!notify || !before || !after) return;
    const finished = isLive(before) && !isLive(after) && after.status !== "cancelled";
    if (finished || (before.status !== "blocked" && after.status === "blocked"))
      tellAgent(after.id);
  }

  function onEvent(line: string) {
    let event: z.infer<typeof RexEventSchema>["payload"]["event"] | null = null;
    try {
      event = RexEventSchema.safeParse(JSON.parse(line)).data?.payload.event ?? null;
    } catch {}
    if (!event) return;
    const now = Date.now();
    const subagent = inPane(event.payload.block_id);
    if (event.type === "block_closed") gone.add(event.payload.block_id);
    if (!subagent) return;
    if (event.type === "block_closed") {
      closeLink(subagent.link);
      update(subagent.id, (c) => applyPaneClosed(c, now));
      setTimeout(() => void tidy(subagent.host), TIDY_DELAY_MS).unref();
      return;
    }
    const { record } = event.payload.payload;
    if (event.payload.name !== "program_status_changed" || !record) return;
    if (stopping.has(subagent.id)) {
      if (TURN_OVER.has(record.state)) stopping.delete(subagent.id);
      return;
    }
    update(subagent.id, (c) => applyPaneStatus(c, record.state, record.msg ?? null, now));
  }

  function watch(host: string | null, reconnecting = false) {
    const key = host ?? "";
    if (watchers.has(key) || disposed) return;
    if (host && !subagents.some((s) => s.host === host && isLive(s)) && reconnecting) return;
    const events = spawn("rex", [...onHost(host), "events", "--all", "--json"], {
      stdio: ["ignore", "pipe", "ignore"],
    });
    watchers.set(key, events);
    readline.createInterface({ input: events.stdout }).on("line", onEvent);
    events.on("error", () => {});
    events.on("exit", () => {
      watchers.delete(key);
      setTimeout(() => watch(host, true), RESTART_DELAY_MS).unref();
    });
    if (reconnecting) {
      for (const s of subagents.filter((s) => isLive(s) && s.host === host)) void check(s, true);
    }
  }

  function closeLink(key: string | null) {
    if (!key) return;
    links.get(key)?.close();
    links.delete(key);
  }

  function closeAllLinks() {
    for (const link of links.values()) link.close();
    links.clear();
  }

  async function check(subagent: Subagent, notify = false) {
    if (stopping.has(subagent.id)) return;
    const now = Date.now();
    const pane = paneOf(subagent);
    try {
      const { records } = await rexJson(
        [...onHost(subagent.host), "block", "call", "-s", pane, "-b", pane, "program_status"],
        ProgramStatusSchema,
      );
      const record = pickStatusRecord(records, subagent.agentId);
      if (record) {
        update(
          subagent.id,
          (c) => applyPaneStatus(c, record.state, record.msg ?? null, now),
          notify,
        );
      }
    } catch {
      closeLink(subagent.link);
      update(subagent.id, (c) => applyPaneClosed(c, now), notify);
    }
  }

  async function paneExists(id: string, host: string | null = null) {
    if (gone.has(id)) return false;
    const exists = await blockExists(id, (args) => rex([...onHost(host), ...args]));
    if (!exists) gone.add(id);
    return exists;
  }

  async function sessionWindows(session: string, host: string | null) {
    try {
      return (
        await rexJson([...onHost(host), "session", "inspect", session, "--json"], SessionSchema)
      ).windows.length;
    } catch {
      return null;
    }
  }

  async function openPane(
    host: string | null,
    title: string,
    cwd: string | null,
    args: string[],
    prepare?: (session: string) => Promise<void>,
  ) {
    if (!rexBlock) throw new Error("Subagents need Claudesaurus running in Rex.");
    opening += 1;
    try {
      const theme = options.theme?.() ?? null;
      const envArgs = themeEnvArgs(theme);
      const cwdArgs = cwd ? ["--cwd", cwd] : [];
      const known = sessions.get(host ?? "");
      let session = known && (await sessionWindows(known, host)) !== null ? known : null;
      if (!session && prepare) {
        const created = await rexJson(
          [...onHost(host), "session", "new", label(), "--json", "--", "true"],
          NewSessionSchema,
        );
        session = created.session_id;
        sessions.set(host ?? "", session);
      }
      if (session) await prepare?.(session);
      const child = preparePane(args, host);
      let block: string | undefined;
      if (session) {
        const result = await rexJson(
          [
            ...onHost(host),
            "run",
            "-s",
            session,
            "--focus=false",
            "--json",
            "--label",
            title,
            ...cwdArgs,
            ...envArgs,
            "--",
            ...child.command,
          ],
          RunResultSchema,
        );
        if (result.window_id) {
          await rex([
            ...onHost(host),
            "window",
            "rename",
            "-s",
            session,
            result.window_id,
            title,
          ]).catch(() => {});
        }
        block = result.block_ids[0];
      } else {
        const created = await rexJson(
          [
            ...onHost(host),
            "session",
            "new",
            label(),
            "--window",
            title,
            ...cwdArgs,
            ...envArgs,
            "--json",
            "--",
            ...child.command,
          ],
          NewSessionSchema,
        );
        sessions.set(host ?? "", created.session_id);
        block = created.initial_windows[0]?.block_ids[0];
      }
      if (!block) throw new Error("Rex opened no pane for the subagent.");
      child.started(block);
      void setBlockTheme(block, theme, host);
      return block;
    } finally {
      opening -= 1;
    }
  }

  async function tidy(host: string | null) {
    const session = sessions.get(host ?? "");
    if (!session || subagents.some((s) => isLive(s) && s.host === host) || opening > 0) return;
    const windows = await sessionWindows(session, host);
    if ((windows !== null && windows > 0) || session !== sessions.get(host ?? "")) return;
    sessions.delete(host ?? "");
    if (windows === 0) await rex([...onHost(host), "session", "kill", session]).catch(() => {});
  }

  async function sessionOf(block: string, host: string | null = null) {
    try {
      return (
        await rexJson(
          [...onHost(host), "block", "inspect", "-s", block, block, "--json"],
          BlockSessionSchema,
        )
      ).session_id;
    } catch {
      return null;
    }
  }

  type Placement = Pick<Subagent, "agentId" | "resultFile" | "host" | "link" | "cwd">;

  function subagentCommand(subagent: Placement) {
    const ceiling = options.modeCeiling();
    const sockets = subagent.link ? remoteSockets(subagent.link) : null;
    const where = sockets
      ? [
          "--parent-socket",
          sockets.parent,
          "--chat-socket",
          sockets.chat,
          "--folder",
          subagent.cwd ?? ".",
        ]
      : ["--result-file", subagent.resultFile];
    return [
      ...(process.env.NATIVE_BOOT ? [] : subagent.host ? ["claudesaurus"] : claudesaurusCommand()),
      "--agent",
      subagent.agentId,
      ...where,
      ...(rexBlock ? ["--parent-block", rexBlock] : []),
      ...(ceiling !== null ? ["--mode-ceiling", String(ceiling)] : []),
    ];
  }

  async function promptArgs(subagent: Placement, text: string) {
    const file = writePrompt(path.dirname(subagent.resultFile), text);
    if (!subagent.host) return ["--prompt-file", file];
    const local = path.dirname(file);
    const remote = `/tmp/claudesaurus-${subagent.link}-${path.basename(local)}`;
    try {
      await rex(["-S", subagent.host, "cp", "-r", local, `:${remote}`]);
    } finally {
      fs.rmSync(local, { recursive: true, force: true });
    }
    return ["--prompt-file", `${remote}/prompt.md`];
  }

  function linkUp(subagent: Placement) {
    const { host, link } = subagent;
    if (!host || !link) return undefined;
    return async (session: string) => {
      closeLink(link);
      links.set(
        link,
        await openLink({
          host,
          session,
          key: link,
          parentSocket: options.chatSocket(),
          localChat: path.join(path.dirname(subagent.resultFile), "link.sock"),
        }),
      );
    };
  }

  function prepareOnHost(subagent: Placement, notes: string[] = []) {
    const { host } = subagent;
    const link = linkUp(subagent);
    if (!host || !link) return undefined;
    return async (session: string) => {
      const note = await options.hosts.claudesaurus(host, session);
      if (note) notes.push(note);
      await link(session);
    };
  }

  async function reopen(subagent: Subagent, prompt: string | null) {
    let session: string | null = null;
    try {
      session = fs.readFileSync(sessionFile(subagent.resultFile), "utf8") || null;
    } catch {}
    if (!session)
      throw new Error(`"${subagent.title}" is no longer running and cannot be reopened.`);
    if (reopening.has(subagent.id)) throw new Error(`"${subagent.title}" is already reopening.`);
    reopening.add(subagent.id);
    try {
      if (subagent.host) await options.hosts.rex(subagent.host);
      const args = [
        ...subagentCommand(subagent),
        "--resume",
        session,
        ...(prompt !== null ? await promptArgs(subagent, prompt) : []),
      ];
      watch(subagent.host);
      const { worktree } = subagent;
      if (worktree) await reclaimWorktree(options.cwd, { ...subagent, worktree }, paneExists);
      const pane = await openPane(
        subagent.host,
        subagent.title,
        subagent.host ? null : (subagent.cwd ?? options.cwd),
        args,
        prepareOnHost(subagent),
      );
      if (worktree) occupy(worktree.path, pane);
      update(subagent.id, (c) => ({ ...c, pane }), false);
      return pane;
    } finally {
      reopening.delete(subagent.id);
    }
  }

  function cancel(ids: string[]) {
    const now = Date.now();
    const stopped: Subagent[] = [];
    for (const id of ids) {
      const subagent = byId(id);
      if (!subagent || !isLive(subagent)) continue;
      stopped.push(subagent);
      update(id, (c) => ended(c, "cancelled", now), false);
      stopping.add(id);
      const pane = paneOf(subagent);
      void rex([...onHost(subagent.host), "send-key", "-s", pane, "-b", pane, "escape"]).catch(
        () => {},
      );
    }
    return stopped;
  }

  async function send(subagent: Subagent, text: string) {
    if (!subagent.host) {
      const socket = socketOf(paneOf(subagent));
      if (socket) await sendToChat(socket, { type: "parentMessage", text });
      return socket !== null;
    }
    const link = subagent.link ? links.get(subagent.link) : undefined;
    if (!link) return false;
    return sendToChat(link.localChat, { type: "parentMessage", text }).then(
      () => true,
      () => false,
    );
  }

  function fromPane(block: string) {
    const subagent = inPane(block);
    if (!subagent)
      throw new Error("The agent that started you no longer lists you as its subagent.");
    return subagent;
  }

  return {
    async spawn(request: SpawnRequest) {
      const agentId = request.agent ? resolveAgentId(request.agent) : options.defaultAgent();
      if (!isSupported(agentId)) throw new Error(unsupportedAgent(agentId));
      const { host } = request;
      if (host && request.isolation === "worktree") {
        throw new Error(
          `isolation: worktree works only on this machine for now, not on ${host}. Use shared there, or run the subagent here.`,
        );
      }
      const folder = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-subagent-"));
      const placement: Placement = {
        agentId,
        resultFile: path.join(folder, "reply.md"),
        host,
        link: host ? Math.random().toString(36).slice(2, 10) : null,
        cwd: host ? folderOnHost(options.cwd) : null,
      };
      const notes: string[] = [];
      const rexNote = host ? await options.hosts.rex(host) : null;
      if (rexNote) notes.push(rexNote);
      const model = request.model ?? (request.agent ? null : options.currentModel());
      const args = [
        ...subagentCommand(placement),
        ...(await promptArgs(placement, request.task)),
        ...(model ? ["--model", model] : []),
        ...(request.effort ? ["--effort", request.effort] : []),
      ];
      const isolated =
        request.isolation === "worktree"
          ? await takeWorktree(options.cwd, request.title, paneExists)
          : null;
      watch(host);
      const cwd = isolated?.cwd ?? options.cwd;
      const id = await openPane(
        host,
        request.title,
        host ? null : cwd,
        args,
        prepareOnHost(placement, notes),
      );
      if (isolated) occupy(isolated.worktree.path, id);
      thisTurn.add(id);
      const name = agentName(agentId, null);
      const created: Subagent = {
        ...placement,
        id,
        agentName: name,
        title: request.title,
        status: "starting",
        activity: null,
        startedAt: Date.now(),
        endedAt: null,
        seenWork: false,
        worktree: isolated?.worktree ?? null,
        question: null,
        pane: id,
        cwd: placement.cwd ?? cwd,
      };
      change([...subagents, created]);
      void check(created, true);
      const where = isolated
        ? ` It works in the git worktree ${isolated.worktree.path} on branch ${isolated.worktree.branch}, made from HEAD, so uncommitted changes are not there.`
        : host
          ? ` It runs on ${host}, in ${shownFolder(placement.cwd ?? ".")} there, so it sees that machine's copy of the files, not your uncommitted or unpushed changes.`
          : "";
      const updated = notes.length > 0 ? ` ${notes.join(" ")}` : "";
      return `Started subagent ${id}: ${name} is working on "${request.title}" in its own Rex pane.${where}${updated} When it finishes, the chat sends you its reply in a ${UPDATE_TAG} message. Do not wait for it, sleep or poll list_subagents: carry on with other work, and end your turn when none is left.`;
    },
    receiveQuestion(from: string, question: string) {
      const subagent = fromPane(from);
      update(
        subagent.id,
        (c) => ({
          ...c,
          question,
          activity: question,
          status: c.status === "blocked" ? "blocked" : "asking",
        }),
        false,
      );
      tellAgent(subagent.id);
      return `Your question went to the agent that started you. Its answer will come as a message wrapped in <parent-message>. Carry on with work that does not depend on the answer, then end your turn; do not sleep or poll.`;
    },
    receiveReply(from: string, reply: string, sessionId: string | null) {
      const subagent = fromPane(from);
      fs.writeFileSync(subagent.resultFile, reply);
      if (sessionId) fs.writeFileSync(sessionFile(subagent.resultFile), sessionId);
      const [line] = reply.trim().split("\n");
      if (subagent.status === "done" && line) {
        update(subagent.id, (c) => ({ ...c, activity: line.slice(0, SUMMARY_LENGTH) }), false);
      }
    },
    receiveFailure(from: string, reason: string) {
      const subagent = fromPane(from);
      update(subagent.id, (c) => ({ ...ended(c, "failed", Date.now()), activity: reason }));
    },
    async message(id: string, text: string) {
      const subagent = byId(id);
      if (!subagent) throw new Error(`This chat started no subagent ${id}.`);
      if (subagent.status === "closed") {
        throw new Error(`"${subagent.title}" is no longer running, so it cannot get messages.`);
      }
      const sent = await send(subagent, text);
      if (!sent) await reopen(subagent, parentMessage(text));
      update(
        id,
        (c) => ({
          ...c,
          question: null,
          status: c.status === "blocked" ? "blocked" : sent ? "working" : "starting",
          seenWork: sent,
          endedAt: null,
        }),
        false,
      );
      return `Sent to "${subagent.title}". When it finishes the turn this starts, its reply comes to you in a ${UPDATE_TAG} message; do not wait for it.`;
    },
    cancel(id: string) {
      const subagent = byId(id);
      if (!subagent) throw new Error(`This chat started no subagent ${id}.`);
      return cancel([id]).length === 0
        ? `Subagent "${subagent.title}" is ${subagent.status}, so there was nothing to stop.`
        : `Stopped "${subagent.title}". Its pane closes by itself. message_subagent starts it again where it left off.`;
    },
    turnStarted() {
      thisTurn = new Set();
    },
    stopThisTurn() {
      cancel([...thisTurn]);
    },
    describe() {
      if (subagents.length === 0) return "This chat has started no subagents.";
      return subagents
        .map((s) => {
          const asks = s.question === null ? "" : `\n  Asks you: ${s.question}`;
          const on = s.host ? `, on ${s.host}` : "";
          const head = `- ${s.title} (${s.agentName}${on}, ${s.status}) ${s.id}${asks}`;
          const reply = s.seenWork && !isLive(s) ? lastReply(s.resultFile) : "";
          return reply ? `${head}\n  Last reply:\n${reply.replace(/^/gm, "    ")}` : head;
        })
        .join("\n");
    },
    retitle() {
      for (const [host, session] of sessions) {
        void rex([...onHost(host || null), "session", "rename", session, label()]).catch(() => {});
      }
    },
    retheme(theme: TerminalTheme) {
      for (const s of subagents) {
        if (isLive(s)) void setBlockTheme(paneOf(s), theme, s.host);
      }
    },
    focus(id: string) {
      const subagent = byId(id);
      if (!subagent) return;
      const pane = paneOf(subagent);
      void paneExists(pane, subagent.host)
        .then((ok) => (ok ? pane : reopen(subagent, null)))
        .then((block) => focusPane(block, subagent.host))
        .catch(() => {});
    },
    restore(stored: Subagent[]) {
      sessions.clear();
      closeAllLinks();
      noticed = [];
      thisTurn = new Set();
      change(stored);
      for (const s of stored.filter(isLive)) void check(s);
      if (stored.length === 0) return;
      for (const host of new Set(stored.map((s) => s.host))) watch(host);
      void (async () => {
        const own = rexBlock ? await sessionOf(rexBlock) : null;
        for (const s of stored) {
          if (s.status === "closed" || !(await paneExists(paneOf(s), s.host))) continue;
          const session = await sessionOf(paneOf(s), s.host);
          if (!session || session === own) continue;
          if (!sessions.has(s.host ?? "")) sessions.set(s.host ?? "", session);
          await linkUp(s)?.(session).catch(() => {});
        }
      })();
    },
    dispose() {
      disposed = true;
      if (wakeTimer) clearTimeout(wakeTimer);
      if (reconcileTimer) clearInterval(reconcileTimer);
      for (const events of watchers.values()) events.kill();
      closeAllLinks();
    },
  };
}
