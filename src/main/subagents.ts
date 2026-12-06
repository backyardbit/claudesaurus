import { execFile, spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import readline from "node:readline";
import { promisify } from "node:util";
import { z } from "zod";
import type { SubagentInfo, SubagentStatus } from "../shared/protocol";
import { isLive, parentMessage, UPDATE_TAG } from "../shared/subagents";
import { sendToChat, socketOf } from "./chatSocket";
import { agentName, isSupported, resolveAgentId, unsupportedAgent } from "./registry";
import { claudesaurusCommand, focusPane, rexBlock } from "./rexPanes";

const run = promisify(execFile);

const WorktreeSchema = z.object({ path: z.string(), branch: z.string() });

export type Worktree = z.infer<typeof WorktreeSchema>;

export const StoredSubagentSchema = z.object({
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
  kind: z.enum(["agent", "command"]).default("agent"),
  question: z.string().nullable().default(null),
  pane: z.string().nullable().default(null),
  cwd: z.string().nullable().default(null),
});

export type Subagent = z.infer<typeof StoredSubagentSchema>;

export type SpawnRequest = {
  agent: string | null;
  title: string;
  task: string;
  model: string | null;
  isolation: "shared" | "worktree";
};

function ended(subagent: Subagent, status: SubagentStatus, now: number): Subagent {
  return { ...subagent, status, endedAt: now };
}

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
    case "idle":
      if (!subagent.seenWork || !isLive(subagent)) return subagent;
      if (subagent.question !== null) return { ...subagent, status: "asking" };
      return ended(subagent, "done", now);
    case "error":
      return { ...ended(subagent, "failed", now), activity: message ?? subagent.activity };
    default:
      return subagent;
  }
}

export function applyExit(
  subagent: Subagent,
  code: number,
  lastLine: string | null,
  now: number,
): Subagent {
  if (!isLive(subagent)) return subagent;
  if (code === 0)
    return { ...ended(subagent, "done", now), activity: lastLine ?? subagent.activity };
  return { ...ended(subagent, "failed", now), activity: `exit code ${code}` };
}

export function applyPaneClosed(subagent: Subagent, now: number): Subagent {
  return isLive(subagent) ? ended(subagent, "closed", now) : subagent;
}

export function info(subagent: Subagent): SubagentInfo {
  return {
    id: subagent.id,
    agentId: subagent.agentId,
    agentName: subagent.agentName,
    title: subagent.title,
    status: subagent.status,
    activity: subagent.activity,
    startedAt: subagent.startedAt,
    endedAt: subagent.endedAt,
    branch: subagent.worktree?.branch ?? null,
    kind: subagent.kind,
  };
}

const RunResultSchema = z.object({
  window_id: z.string().optional(),
  block_ids: z.array(z.string()),
});

const StatusRecordSchema = z.object({ state: z.string(), msg: z.string().optional() });

const ProgramStatusSchema = z.object({ records: z.array(StatusRecordSchema) });

const ProcessSchema = z.object({
  last_exit: z.object({ exit_code: z.number() }).nullable().optional(),
});

const OUTPUT_LINES = 40;

const RexEventSchema = z.object({
  payload: z.object({
    event: z.discriminatedUnion("type", [
      z.object({
        type: z.literal("block_event"),
        payload: z.object({
          block_id: z.string(),
          name: z.string(),
          payload: z
            .object({ record: StatusRecordSchema.optional(), exit_code: z.number().optional() })
            .catch({}),
        }),
      }),
      z.object({ type: z.literal("block_closed"), payload: z.object({ block_id: z.string() }) }),
    ]),
  }),
});

function parseEvent(line: string) {
  try {
    return RexEventSchema.safeParse(JSON.parse(line)).data?.payload.event ?? null;
  } catch {
    return null;
  }
}

const MAX_REPLY_LENGTH = 6000;

const SUMMARY_LENGTH = 120;

function lastReply(file: string) {
  try {
    const text = fs.readFileSync(file, "utf8").trim();
    return text.length > MAX_REPLY_LENGTH ? `${text.slice(0, MAX_REPLY_LENGTH)}…` : text;
  } catch {
    return "";
  }
}

export function sessionFile(resultFile: string) {
  return `${resultFile}.session`;
}

function savedSession(subagent: Subagent) {
  try {
    return fs.readFileSync(sessionFile(subagent.resultFile), "utf8") || null;
  } catch {
    return null;
  }
}

function paneOf(subagent: Subagent) {
  return subagent.pane ?? subagent.id;
}

function writePrompt(folder: string, text: string) {
  const file = path.join(fs.mkdtempSync(path.join(folder, "prompt-")), "prompt.md");
  fs.writeFileSync(file, text);
  return file;
}

const RESTART_DELAY_MS = 2000;

const WAKE_DELAY_MS = 1500;

const TURN_OVER = new Set(["idle", "done", "error"]);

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

function worktreeNote(subagent: Subagent) {
  const { worktree } = subagent;
  if (!worktree) return "";
  return ` It works in the git worktree ${worktree.path}, on branch ${worktree.branch}: its changes are there, not in your checkout.`;
}

export type Update = { subagent: Subagent; reply: string };

function updatePart({ subagent, reply }: Update) {
  const noun = subagent.kind === "command" ? "Command" : "Subagent";
  if (subagent.question !== null) {
    return `${noun} "${subagent.title}" (${subagent.agentName}, ${subagent.id}) asks:\n\n${subagent.question}\n\nAnswer it with message_subagent and its id when the answer follows from the task, this conversation or what you know; otherwise ask the user and pass their answer on.`;
  }
  const head = `${noun} "${subagent.title}" (${subagent.agentName}, ${subagent.id}) ${outcome(subagent)}.`;
  if (subagent.kind === "command") {
    return reply ? `${head} The end of its output:\n\n${reply}` : `${head} It printed nothing.`;
  }
  if (subagent.status === "blocked") {
    const question = subagent.activity ? ` It asks: ${subagent.activity}.` : "";
    return `${head}${question} Only the user can answer it, in the subagent's pane, so tell them that "${subagent.title}" needs them; the chat shows them where, so do not give its id.`;
  }
  const body = reply ? ` Its last reply:\n\n${reply}` : " It sent no reply.";
  return `${head}${worktreeNote(subagent)}${body}`;
}

export function updateMessage(updates: Update[]) {
  return `${UPDATE_TAG}\n${updates.map(updatePart).join("\n\n---\n\n")}\n</subagent-update>`;
}

function slug(text: string) {
  return (
    text
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-|-$/g, "")
      .slice(0, 32) || "task"
  );
}

function worktreesFolder() {
  const state = process.env.XDG_STATE_HOME ?? path.join(os.homedir(), ".local", "state");
  return path.join(state, "claudesaurus", "worktrees");
}

async function createWorktree(cwd: string, title: string) {
  let top: string;
  try {
    top = (await run("git", ["-C", cwd, "rev-parse", "--show-toplevel"])).stdout.trim();
  } catch {
    throw new Error("isolation: worktree needs the chat's folder to be in a git repository.");
  }
  const name = `${slug(title)}-${Math.random().toString(36).slice(2, 6)}`;
  const branch = `claudesaurus/${name}`;
  const worktree = path.join(worktreesFolder(), `${path.basename(top)}-${name}`);
  fs.mkdirSync(worktreesFolder(), { recursive: true });
  await run("git", ["-C", top, "worktree", "add", "-b", branch, worktree, "HEAD"]);
  return {
    worktree: { path: worktree, branch },
    cwd: path.join(worktree, path.relative(top, cwd)),
  };
}

const StoredListSchema = z.array(StoredSubagentSchema);

function storeFolder() {
  const state = process.env.XDG_STATE_HOME ?? path.join(os.homedir(), ".local", "state");
  return path.join(state, "claudesaurus", "subagents");
}

function storeFile(sessionId: string) {
  return path.join(storeFolder(), `${sessionId.replace(/[^\w-]/g, "_")}.json`);
}

export function loadSubagents(sessionId: string): Subagent[] {
  try {
    return StoredListSchema.parse(JSON.parse(fs.readFileSync(storeFile(sessionId), "utf8")));
  } catch {
    return [];
  }
}

export function saveSubagents(sessionId: string, subagents: Subagent[]) {
  if (subagents.length === 0 && !fs.existsSync(storeFile(sessionId))) return;
  try {
    fs.mkdirSync(storeFolder(), { recursive: true });
    fs.writeFileSync(storeFile(sessionId), JSON.stringify(subagents));
  } catch {}
}

export function createSubagents(options: {
  cwd: string;
  defaultAgent(): string;
  currentModel(): string | null;
  modeCeiling(): number | null;
  onChange(subagents: Subagent[]): void;
  onFinished(message: string): void;
}) {
  const rexSession = process.env.REX_SESSION ?? rexBlock;
  let subagents: Subagent[] = [];
  let watcher: ReturnType<typeof spawn> | null = null;
  let disposed = false;
  const gone = new Set<string>();
  let noticed: string[] = [];
  let wakeTimer: NodeJS.Timeout | null = null;
  let thisTurn = new Set<string>();
  const stopping = new Set<string>();
  const reopening = new Set<string>();

  function inPane(block: string) {
    return subagents.find((subagent) => paneOf(subagent) === block);
  }

  function worthTelling(subagent: Subagent) {
    return subagent.question !== null || subagent.status === "blocked" || !isLive(subagent);
  }

  function tellAgent(id: string) {
    if (!noticed.includes(id)) noticed.push(id);
    wakeTimer ??= setTimeout(wake, WAKE_DELAY_MS);
  }

  function wake() {
    wakeTimer = null;
    const updates = subagents
      .filter((subagent) => noticed.includes(subagent.id) && worthTelling(subagent))
      .map((subagent) => ({ subagent, reply: lastReply(subagent.resultFile) }));
    noticed = [];
    if (updates.length > 0) options.onFinished(updateMessage(updates));
  }

  function notice(before: Subagent, after: Subagent) {
    const finished = isLive(before) && !isLive(after) && after.status !== "cancelled";
    const blocked = before.status !== "blocked" && after.status === "blocked";
    if (finished || blocked) tellAgent(after.id);
  }

  function change(next: Subagent[]) {
    subagents = next;
    options.onChange(subagents);
  }

  function withReply(before: Subagent, after: Subagent) {
    if (after.kind === "command" || after.status !== "done" || before.status === "done") {
      return after;
    }
    const [line] = lastReply(after.resultFile).split("\n");
    return line ? { ...after, activity: line.slice(0, SUMMARY_LENGTH) } : after;
  }

  function update(id: string, step: (subagent: Subagent) => Subagent, tellAgent = true) {
    const before = subagents.find((subagent) => subagent.id === id);
    const next = subagents.map((subagent) =>
      subagent.id === id ? withReply(subagent, step(subagent)) : subagent,
    );
    if (!next.some((subagent, index) => subagent !== subagents[index])) return;
    change(next);
    const after = subagents.find((subagent) => subagent.id === id);
    if (tellAgent && before && after) notice(before, after);
  }

  function onEvent(line: string) {
    const event = parseEvent(line);
    if (!event) return;
    const now = Date.now();
    const subagent = inPane(event.payload.block_id);
    if (event.type === "block_closed") gone.add(event.payload.block_id);
    if (!subagent) return;
    const { id } = subagent;
    if (event.type === "block_closed") {
      update(id, (current) => applyPaneClosed(current, now));
      return;
    }
    if (subagent.kind === "command") {
      const code = event.payload.payload.exit_code;
      if (event.payload.name === "child_exited" && code !== undefined) void finishCommand(id, code);
      return;
    }
    const { record } = event.payload.payload;
    if (event.payload.name !== "program_status_changed" || !record) return;
    if (stopping.has(id)) {
      if (TURN_OVER.has(record.state)) stopping.delete(id);
      return;
    }
    update(id, (current) => applyPaneStatus(current, record.state, record.msg ?? null, now));
  }

  function watch() {
    if (watcher || disposed || !rexSession) return;
    const events = spawn("rex", ["events", "-s", rexSession, "--json"], {
      stdio: ["ignore", "pipe", "ignore"],
    });
    watcher = events;
    readline.createInterface({ input: events.stdout }).on("line", onEvent);
    events.on("error", () => {});
    events.on("exit", () => {
      watcher = null;
      setTimeout(watch, RESTART_DELAY_MS).unref();
    });
  }

  async function finishCommand(id: string, code: number, tellAgent = true) {
    const subagent = subagents.find((candidate) => candidate.id === id);
    if (!subagent) return;
    if (isLive(subagent)) await recordOutput(subagent, code, tellAgent);
    await run("rex", ["block", "close", id]).catch(() => {});
  }

  async function recordOutput(subagent: Subagent, code: number, tellAgent: boolean) {
    const { id } = subagent;
    let output = "";
    try {
      output = (await run("rex", ["capture", "-b", id, "--trim", "--unwrap"])).stdout;
    } catch {}
    const lines = output.trimEnd().split("\n").slice(-OUTPUT_LINES);
    try {
      fs.writeFileSync(subagent.resultFile, lines.join("\n"));
    } catch {}
    const lastLine =
      lines
        .findLast((line) => line.trim())
        ?.trim()
        .slice(0, SUMMARY_LENGTH) ?? null;
    update(id, (current) => applyExit(current, code, lastLine, Date.now()), tellAgent);
  }

  async function checkCommand(subagent: Subagent, tellAgent: boolean) {
    try {
      const { stdout } = await run("rex", ["block", "call", "-b", subagent.id, "process"]);
      const exit = ProcessSchema.parse(JSON.parse(stdout)).last_exit;
      if (exit) await finishCommand(subagent.id, exit.exit_code, tellAgent);
    } catch {
      update(subagent.id, (current) => applyPaneClosed(current, Date.now()), tellAgent);
    }
  }

  async function check(subagent: Subagent) {
    if (subagent.kind === "command") return checkCommand(subagent, false);
    const now = Date.now();
    try {
      const { stdout } = await run("rex", [
        "block",
        "call",
        "-b",
        paneOf(subagent),
        "program_status",
      ]);
      const [record] = ProgramStatusSchema.parse(JSON.parse(stdout)).records;
      if (record) {
        update(
          subagent.id,
          (current) => applyPaneStatus(current, record.state, record.msg ?? null, now),
          false,
        );
      }
    } catch {
      update(subagent.id, (current) => applyPaneClosed(current, now), false);
    }
  }

  async function paneExists(id: string) {
    if (gone.has(id)) return false;
    try {
      await run("rex", ["block", "inspect", id]);
      return true;
    } catch {
      gone.add(id);
      return false;
    }
  }

  async function openPanes() {
    const open: Subagent[] = [];
    for (const subagent of subagents) {
      if (subagent.status !== "closed" && (await paneExists(paneOf(subagent)))) open.push(subagent);
    }
    return open;
  }

  async function openPane(title: string, cwd: string, args: string[], flags: string[] = []) {
    if (!rexBlock || !rexSession) throw new Error("Subagents need Claudesaurus running in Rex.");
    const open = await openPanes();
    const beside = open.at(-1);
    const placement = beside
      ? ["-b", paneOf(beside), `--split=${open.length % 2 ? "right" : "below"}`]
      : [];
    const { stdout } = await run("rex", [
      "run",
      "-s",
      rexSession,
      ...placement,
      "--focus=false",
      "--json",
      ...flags,
      "--label",
      title,
      "--cwd",
      cwd,
      "--",
      ...args,
    ]);
    const result = RunResultSchema.parse(JSON.parse(stdout));
    const block = result.block_ids[0];
    if (!block) throw new Error("Rex opened no pane for the subagent.");
    if (result.window_id) {
      await run("rex", ["window", "rename", result.window_id, "Subagents"]).catch(() => {});
    }
    return block;
  }

  function subagentCommand(agentId: string, resultFile: string) {
    const args = [...claudesaurusCommand(), "--agent", agentId, "--result-file", resultFile];
    if (rexBlock) args.push("--parent-block", rexBlock);
    const ceiling = options.modeCeiling();
    if (ceiling !== null) args.push("--mode-ceiling", String(ceiling));
    return args;
  }

  async function reopen(subagent: Subagent, prompt: string | null) {
    const session = savedSession(subagent);
    if (subagent.kind === "command" || !session) {
      throw new Error(`"${subagent.title}" is no longer running and cannot be reopened.`);
    }
    if (reopening.has(subagent.id)) throw new Error(`"${subagent.title}" is already reopening.`);
    reopening.add(subagent.id);
    try {
      const args = [...subagentCommand(subagent.agentId, subagent.resultFile), "--resume", session];
      if (prompt !== null) {
        args.push("--prompt-file", writePrompt(path.dirname(subagent.resultFile), prompt));
      }
      watch();
      const pane = await openPane(subagent.title, subagent.cwd ?? options.cwd, args);
      update(subagent.id, (current) => ({ ...current, pane }), false);
      return pane;
    } finally {
      reopening.delete(subagent.id);
    }
  }

  async function show(subagent: Subagent) {
    const pane = paneOf(subagent);
    await focusPane((await paneExists(pane)) ? pane : await reopen(subagent, null));
  }

  async function spawnSubagent(request: SpawnRequest) {
    const agentId = request.agent ? resolveAgentId(request.agent) : options.defaultAgent();
    if (!isSupported(agentId)) throw new Error(unsupportedAgent(agentId));
    const folder = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-subagent-"));
    const resultFile = path.join(folder, "reply.md");
    const args = subagentCommand(agentId, resultFile);
    args.push("--prompt-file", writePrompt(folder, request.task));
    const model = request.model ?? (request.agent ? null : options.currentModel());
    if (model) args.push("--model", model);
    const isolated =
      request.isolation === "worktree" ? await createWorktree(options.cwd, request.title) : null;
    watch();
    const cwd = isolated?.cwd ?? options.cwd;
    const id = await openPane(request.title, cwd, args);
    thisTurn.add(id);
    const name = agentName(agentId, null);
    change([
      ...subagents,
      {
        id,
        agentId,
        agentName: name,
        title: request.title,
        status: "starting",
        activity: null,
        startedAt: Date.now(),
        endedAt: null,
        resultFile,
        seenWork: false,
        worktree: isolated?.worktree ?? null,
        kind: "agent",
        question: null,
        pane: id,
        cwd,
      },
    ]);
    const where = isolated
      ? ` It works in the git worktree ${isolated.worktree.path} on branch ${isolated.worktree.branch}, made from HEAD, so uncommitted changes are not there.`
      : "";
    return `Started subagent ${id}: ${name} is working on "${request.title}" in its own Rex pane.${where} When it finishes, the chat sends you its reply in a ${UPDATE_TAG} message. Do not wait for it, sleep or poll list_subagents: carry on with other work, and end your turn when none is left.`;
  }

  async function watchCommand(request: { title: string; command: string }) {
    const folder = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-watch-"));
    watch();
    const id = await openPane(
      request.title,
      options.cwd,
      ["/bin/sh", "-c", request.command],
      ["--keep-open"],
    );
    thisTurn.add(id);
    const record: Subagent = {
      id,
      agentId: "shell",
      agentName: "Shell",
      title: request.title,
      status: "working",
      activity: request.command,
      startedAt: Date.now(),
      endedAt: null,
      resultFile: path.join(folder, "output.txt"),
      seenWork: true,
      worktree: null,
      kind: "command",
      question: null,
      pane: id,
      cwd: options.cwd,
    };
    change([...subagents, record]);
    void checkCommand(record, true);
    return `Started watching ${id}: "${request.title}" runs in its own Rex pane, and the user sees it in the chat. When it exits, the chat sends you its exit code and the end of its output in a ${UPDATE_TAG} message. Do not wait for it, sleep or poll: carry on with other work, and end your turn when none is left.`;
  }

  function receiveQuestion(from: string, question: string) {
    const subagent = inPane(from);
    if (!subagent)
      throw new Error("The agent that started you no longer lists you as its subagent.");
    update(
      subagent.id,
      (current) => ({
        ...current,
        question,
        activity: question,
        status: current.status === "blocked" ? "blocked" : "asking",
      }),
      false,
    );
    tellAgent(subagent.id);
    return `Your question went to the agent that started you. Its answer will come as a message wrapped in <parent-message>. Carry on with work that does not depend on the answer, then end your turn; do not sleep or poll.`;
  }

  async function message(id: string, text: string) {
    const subagent = subagents.find((candidate) => candidate.id === id);
    if (!subagent) throw new Error(`This chat started no subagent ${id}.`);
    if (subagent.kind === "command") throw new Error(`"${subagent.title}" is a watched command.`);
    const socket = socketOf(paneOf(subagent));
    if (subagent.status === "closed") {
      throw new Error(`"${subagent.title}" is no longer running, so it cannot get messages.`);
    }
    if (socket) await sendToChat(socket, { type: "parentMessage", text });
    else await reopen(subagent, parentMessage(text));
    const restarted = socket ? "working" : "starting";
    update(
      id,
      (current) => ({
        ...current,
        question: null,
        status: current.status === "blocked" ? "blocked" : restarted,
        seenWork: socket !== null,
        endedAt: null,
      }),
      false,
    );
    return `Sent to "${subagent.title}". When it finishes the turn this starts, its reply comes to you in a ${UPDATE_TAG} message; do not wait for it.`;
  }

  function describe() {
    if (subagents.length === 0) return "This chat has started no subagents.";
    return subagents
      .map((subagent) => {
        const asks = subagent.question === null ? "" : `\n  Asks you: ${subagent.question}`;
        const head = `- ${subagent.title} (${subagent.agentName}, ${subagent.status}) ${subagent.id}${asks}`;
        const reply = subagent.seenWork && !isLive(subagent) ? lastReply(subagent.resultFile) : "";
        return reply ? `${head}\n  Last reply:\n${reply.replace(/^/gm, "    ")}` : head;
      })
      .join("\n");
  }

  function cancel(ids: string[]) {
    const now = Date.now();
    const stopped: Subagent[] = [];
    for (const id of ids) {
      const subagent = subagents.find((candidate) => candidate.id === id);
      if (!subagent || !isLive(subagent)) continue;
      stopped.push(subagent);
      update(id, (current) => ended(current, "cancelled", now), false);
      const key = subagent.kind === "command" ? "ctrl+c" : "escape";
      if (subagent.kind === "agent") stopping.add(id);
      void run("rex", ["send-key", "-b", paneOf(subagent), key]).catch(() => {});
    }
    return stopped;
  }

  function cancelOne(id: string) {
    const subagent = subagents.find((candidate) => candidate.id === id);
    if (!subagent) throw new Error(`This chat started no subagent ${id}.`);
    if (cancel([id]).length === 0) {
      return `Subagent "${subagent.title}" is ${subagent.status}, so there was nothing to stop.`;
    }
    const later =
      subagent.kind === "agent" ? " message_subagent starts it again where it left off." : "";
    return `Stopped "${subagent.title}". Its pane closes by itself.${later}`;
  }

  return {
    spawn: spawnSubagent,
    watchCommand,
    receiveQuestion,
    message,
    cancel: cancelOne,
    turnStarted() {
      thisTurn = new Set();
    },
    stopThisTurn() {
      cancel([...thisTurn]);
    },
    describe,
    focus(id: string) {
      const subagent = subagents.find((candidate) => candidate.id === id);
      if (subagent) void show(subagent).catch(() => {});
    },
    restore(stored: Subagent[]) {
      noticed = [];
      thisTurn = new Set();
      change(stored);
      for (const subagent of stored.filter(isLive)) void check(subagent);
      if (stored.length > 0) watch();
    },
    dispose() {
      disposed = true;
      if (wakeTimer) clearTimeout(wakeTimer);
      watcher?.kill();
    },
  };
}
