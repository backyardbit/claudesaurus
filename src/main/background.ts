import type { SessionUpdate } from "@agentclientprotocol/sdk/unstable";
import { z } from "zod";
import { TerminalMetaSchema, ToolInputSchema } from "../shared/meta";
import type { BackgroundCommand, MainMessage } from "../shared/protocol";
import { BACKGROUND_TAG } from "../shared/subagents";

const OUTPUT_LIMIT = 8000;
const UPDATE_LINES = 40;
const SELF_WAKE_GRACE_MS = 10_000;
const SELF_TURN_QUIET_MS = 120_000;
const STARTS_WORK = new Set(["agent_message_chunk", "agent_thought_chunk", "tool_call"]);

const TaskIdSchema = z
  .object({ claudeCode: z.object({ toolResponse: z.object({ backgroundTaskId: z.string() }) }) })
  .transform((meta) => meta.claudeCode.toolResponse.backgroundTaskId);

const ExitCodeSchema = z
  .union([
    z.object({ exit_code: z.number() }).transform((o) => o.exit_code),
    z.object({ exitCode: z.number() }).transform((o) => o.exitCode),
  ])
  .nullable()
  .catch(null);

const CostSchema = z.object({ cost: z.object({ amount: z.number() }) });

type EndsBy = "terminal" | "status" | "task";
type Call = {
  id: string;
  kind: string | null;
  command: string | null;
  description: string | null;
  taskId: string | null;
  output: string;
  status: string;
  terminal: "none" | "open" | "exited";
  exitCode: number | null;
  startedAt: number;
  endsBy: EndsBy | null;
  wakesAgent: boolean;
  endedAt: number | null;
  awaited: boolean;
};
type Tracked = Call & { endsBy: EndsBy };

const tail = (text: string) => (text.length > OUTPUT_LIMIT ? text.slice(-OUTPUT_LIMIT) : text);
const isSettled = (status: string) => status === "completed" || status === "failed";
const isTracked = (call: Call): call is Tracked => call.endsBy !== null;
const isRunningCommand = (call: Call) =>
  call.endsBy === null &&
  !isSettled(call.status) &&
  (call.terminal === "open" || call.kind === "execute");

export const backgroundInfo = ({
  id,
  command,
  description,
  startedAt,
  endedAt,
  exitCode,
  awaited,
}: Tracked): BackgroundCommand => ({
  id,
  command,
  description,
  startedAt,
  endedAt,
  exitCode,
  awaited,
});

export const label = (command: { command: string | null; description: string | null }) =>
  command.description ?? command.command?.split("\n")[0] ?? "Background command";

function blank(id: string, now: number): Call {
  return {
    id,
    kind: null,
    command: null,
    description: null,
    taskId: null,
    output: "",
    status: "pending",
    terminal: "none",
    exitCode: null,
    startedAt: now,
    endsBy: null,
    wakesAgent: false,
    endedAt: null,
    awaited: false,
  };
}

function merge(call: Call, update: Extract<SessionUpdate, { toolCallId: string }>): Call {
  const input = update.rawInput === undefined ? null : ToolInputSchema.parse(update.rawInput);
  const meta = TerminalMetaSchema.parse(update._meta);
  let { output, terminal, exitCode } = call;
  const texts = (update.content ?? []).flatMap((e) =>
    e.type === "content" && e.content.type === "text" ? [e.content.text] : [],
  );
  if (texts.length > 0) output = tail(texts.join("\n"));
  const printed = meta.terminal_output?.data ?? meta.terminal_output_delta?.data;
  if (printed !== undefined) output = tail(output + printed);
  if ((meta.terminal_info || printed !== undefined) && terminal === "none") terminal = "open";
  if (meta.terminal_exit) {
    terminal = "exited";
    exitCode = meta.terminal_exit.exit_code ?? exitCode;
  }
  return {
    ...call,
    kind: update.kind ?? call.kind,
    command: input?.command ?? call.command,
    description: input?.description ?? call.description,
    taskId: TaskIdSchema.safeParse(update._meta).data ?? call.taskId,
    output,
    terminal,
    exitCode: exitCode ?? ExitCodeSchema.parse(update.rawOutput),
    status: update.status ?? call.status,
  };
}

function hasEnded(call: Call) {
  if (call.endsBy === "terminal") return call.terminal === "exited";
  if (call.endsBy === "status") return isSettled(call.status) || call.terminal === "exited";
  return false;
}

function backgroundUpdate(commands: Tracked[]) {
  const parts = commands.map((c) => {
    const ended = c.exitCode === null ? "finished" : `exited with code ${c.exitCode}`;
    const head = `Command "${label(c)}" (${c.taskId ?? c.id}) ${ended}.`;
    const out = c.output.trimEnd().split("\n").slice(-UPDATE_LINES).join("\n");
    return out ? `${head} The end of its output:\n\n${out}` : `${head} It printed nothing.`;
  });
  return `${BACKGROUND_TAG}\n${parts.join("\n\n---\n\n")}\n</background-update>`;
}

export function createBackgroundWork(options: {
  emit(message: MainMessage): void;
  wake(text: string): void;
  holdChanged(): void;
}) {
  const calls = new Map<string, Call>();
  let sessionId: string | null = null;
  let replaying = false;
  let promptRunning = false;
  let selfTurn = false;
  let selfTurnStartedAt = Number.NEGATIVE_INFINITY;
  let quietTimer: NodeJS.Timeout | null = null;
  const pendingWakes = new Map<string, NodeJS.Timeout>();
  let sent = "";

  const list = () => [...calls.values()].filter(isTracked);
  const candidates = () =>
    [...calls.values()].filter((c) => (isTracked(c) && c.endedAt === null) || isRunningCommand(c));

  function store(next: Call, now: number) {
    const call =
      next.endsBy !== null && next.endedAt === null && hasEnded(next)
        ? { ...next, endedAt: now }
        : next;
    if (call.endsBy === null && isSettled(call.status) && call.terminal !== "open")
      calls.delete(call.id);
    else calls.set(call.id, call);
    return call;
  }

  function sendList() {
    const commands = list().map(backgroundInfo);
    const text = JSON.stringify(commands);
    if (text !== sent) {
      sent = text;
      options.emit({ type: "background", commands });
    }
    options.holdChanged();
  }

  function clearQuiet() {
    if (quietTimer) clearTimeout(quietTimer);
    quietTimer = null;
  }

  function clearWake(id: string) {
    const timer = pendingWakes.get(id);
    if (timer) clearTimeout(timer);
    pendingWakes.delete(id);
  }

  function clearAll() {
    for (const id of pendingWakes.keys()) clearWake(id);
    clearQuiet();
  }

  function endSelfTurn(stopReason: "end_turn" | "cancelled") {
    if (!selfTurn) return;
    selfTurn = false;
    clearQuiet();
    if (sessionId) options.emit({ type: "turnEnded", sessionId, stopReason });
  }

  function keepSelfTurn() {
    clearQuiet();
    quietTimer = setTimeout(() => endSelfTurn("end_turn"), SELF_TURN_QUIET_MS);
    quietTimer.unref();
  }

  function ended(command: Tracked) {
    if (!command.awaited) return;
    const timer = setTimeout(
      () => {
        pendingWakes.delete(command.id);
        const informed =
          command.wakesAgent &&
          (selfTurnStartedAt >= (command.endedAt ?? 0) || promptRunning || selfTurn);
        if (!informed) options.wake(backgroundUpdate([command]));
        options.holdChanged();
      },
      command.wakesAgent ? SELF_WAKE_GRACE_MS : 0,
    );
    timer.unref();
    pendingWakes.set(command.id, timer);
  }

  function mark(ids: string[], awaited: boolean) {
    const matched: Tracked[] = [];
    const unmatched: string[] = [];
    const found = [...calls.values()].flatMap((call): Tracked[] =>
      isTracked(call) ? [call] : isRunningCommand(call) ? [{ ...call, endsBy: "status" }] : [],
    );
    for (const id of ids) {
      const named = found.filter(
        (c) =>
          c.id === id ||
          c.taskId === id ||
          c.output.includes(id) ||
          c.command?.trim() === id.trim(),
      );
      if (named.length === 0) unmatched.push(id);
      for (const command of named) {
        const next = command.endedAt === null ? { ...command, awaited } : command;
        calls.set(command.id, next);
        matched.push(next);
      }
    }
    sendList();
    return { matched, unmatched };
  }

  return {
    observe(message: MainMessage) {
      const now = Date.now();
      switch (message.type) {
        case "connecting":
        case "session":
          clearAll();
          calls.clear();
          selfTurn = false;
          promptRunning = false;
          sessionId = message.type === "session" ? message.session.sessionId : null;
          replaying = message.type === "session" && message.session.loadingHistory;
          sendList();
          break;
        case "historyLoaded":
          replaying = false;
          break;
        case "turnStarted":
          if (!selfTurn) promptRunning = true;
          break;
        case "turnEnded": {
          if (!promptRunning) return;
          promptRunning = false;
          let changed = false;
          for (const call of calls.values()) {
            if (!isRunningCommand(call)) continue;
            store({ ...call, endsBy: "status", wakesAgent: false }, now);
            changed = true;
          }
          if (changed) sendList();
          break;
        }
        case "error":
          if (!message.fatal) break;
          clearAll();
          for (const call of list()) {
            if (call.endedAt === null) calls.set(call.id, { ...call, endedAt: now });
          }
          endSelfTurn("cancelled");
          sendList();
          break;
        case "update": {
          const { update } = message;
          if (selfTurn) {
            keepSelfTurn();
            if (update.sessionUpdate === "usage_update" && CostSchema.safeParse(update).success) {
              endSelfTurn("end_turn");
            }
          } else if (
            STARTS_WORK.has(update.sessionUpdate) &&
            !promptRunning &&
            !replaying &&
            sessionId
          ) {
            selfTurn = true;
            selfTurnStartedAt = now;
            for (const c of list()) if (c.wakesAgent) clearWake(c.id);
            options.emit({ type: "turnStarted", sessionId });
            options.holdChanged();
            keepSelfTurn();
          }
          if (update.sessionUpdate !== "tool_call" && update.sessionUpdate !== "tool_call_update")
            break;
          const before = calls.get(update.toolCallId);
          let call = merge(before ?? blank(update.toolCallId, now), update);
          if (call.endsBy === null && call.status === "completed" && call.terminal === "open") {
            call = { ...call, endsBy: "terminal", wakesAgent: call.taskId !== null };
          }
          const stored = store(call, now);
          if (!isTracked(stored)) break;
          if (before?.endedAt === null && stored.endedAt !== null) ended(stored);
          sendList();
          break;
        }
        case "backgroundTask": {
          const call = calls.get(message.toolCallId) ?? blank(message.toolCallId, now);
          store(
            {
              ...call,
              taskId: message.taskId,
              command: call.command ?? message.command,
              endsBy: "task",
              wakesAgent: true,
            },
            now,
          );
          sendList();
          break;
        }
        case "backgroundTaskEnded": {
          const call = [...calls.values()].find((c) => c.taskId === message.taskId);
          if (!call || call.endedAt !== null) break;
          const output = message.output === null ? call.output : tail(message.output);
          const stored = store({ ...call, output, exitCode: message.exitCode, endedAt: now }, now);
          if (!isTracked(stored)) break;
          ended(stored);
          sendList();
          break;
        }
        case "selfTurnEnded":
          endSelfTurn("end_turn");
          break;
        default:
          break;
      }
    },
    promptStarting() {
      if (!selfTurn) return;
      selfTurn = false;
      clearQuiet();
    },
    cancel: () => endSelfTurn("cancelled"),
    inSelfTurn: () => selfTurn,
    mark,
    waitFor(ids: string[], waiting: boolean) {
      const { matched, unmatched } = mark(ids, waiting);
      const waited = matched.filter((c) => c.endedAt === null);
      const finished = matched.filter((c) => c.endedAt !== null);
      const parts: string[] = [];
      if (waited.length > 0) {
        parts.push(
          `${waiting ? "Waiting on" : "No longer waiting on"} ${waited.map(label).join(", ")}.${waiting ? " You will be woken when each exits; do not sleep or poll." : ""}`,
        );
      }
      if (finished.length > 0) {
        parts.push(`Already finished: ${finished.map(label).join(", ")}. Read their output now.`);
      }
      if (unmatched.length > 0) {
        const known = candidates().map((c) => `- ${c.taskId ?? c.id}: ${c.command ?? label(c)}`);
        parts.push(
          known.length > 0
            ? `No running command matches ${unmatched.join(", ")}. Call this again with the command line exactly as you ran it, or with one of these ids:\n${known.join("\n")}`
            : `No running command matches ${unmatched.join(", ")}, and none is running.`,
        );
      }
      return parts.join("\n\n");
    },
    list,
    candidates,
    held() {
      const waiting = list().find(
        (c) => c.awaited && (c.endedAt === null || pendingWakes.has(c.id)),
      );
      return waiting ? `Waiting on ${label(waiting)}` : null;
    },
    dispose: clearAll,
  };
}

const GrokUpdateSchema = z.object({
  sessionId: z.string(),
  update: z.discriminatedUnion("sessionUpdate", [
    z.object({
      sessionUpdate: z.literal("task_backgrounded"),
      tool_call_id: z.string(),
      task_id: z.string(),
      command: z.string().nullish(),
    }),
    z.object({
      sessionUpdate: z.literal("task_completed"),
      task_snapshot: z.object({
        task_id: z.string(),
        exit_code: z.number().nullish(),
        output: z.string().nullish(),
      }),
    }),
    z.object({ sessionUpdate: z.literal("turn_completed"), prompt_id: z.string() }),
  ]),
});

export const GrokNotificationSchema = z.object({
  method: z
    .string()
    .transform((m) => m.replace(/^_/, ""))
    .pipe(z.enum(["x.ai/task_backgrounded", "x.ai/task_completed", "x.ai/session_notification"])),
  params: GrokUpdateSchema,
});

export type GrokUpdate = z.input<typeof GrokUpdateSchema>["update"];

export function grokMessage(
  { params }: z.infer<typeof GrokNotificationSchema>,
  sessionId: string | null,
): MainMessage | null {
  if (params.sessionId !== sessionId) return null;
  const { update } = params;
  switch (update.sessionUpdate) {
    case "task_backgrounded":
      return {
        type: "backgroundTask",
        toolCallId: update.tool_call_id,
        taskId: update.task_id,
        command: update.command ?? null,
      };
    case "task_completed":
      return {
        type: "backgroundTaskEnded",
        taskId: update.task_snapshot.task_id,
        exitCode: update.task_snapshot.exit_code ?? null,
        output: update.task_snapshot.output ?? null,
      };
    case "turn_completed":
      return update.prompt_id.startsWith("task-completed-") ? { type: "selfTurnEnded" } : null;
  }
}
