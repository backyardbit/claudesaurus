import type { SessionUpdate } from "@agentclientprotocol/sdk/unstable";
import { z } from "zod";
import { TerminalMetaSchema, ToolInputSchema } from "../shared/meta";
import type { BackgroundCommand, MainMessage } from "../shared/protocol";
import { BACKGROUND_TAG } from "../shared/subagents";

const OUTPUT_LIMIT = 8000;

const UPDATE_LINES = 40;

const SELF_WAKE_GRACE_MS = 10_000;

const SELF_TURN_QUIET_MS = 120_000;

const TaskIdSchema = z
  .object({
    claudeCode: z.object({ toolResponse: z.object({ backgroundTaskId: z.string() }) }),
  })
  .transform((meta) => meta.claudeCode.toolResponse.backgroundTaskId);

const ExitCodeSchema = z
  .union([
    z.object({ exit_code: z.number() }).transform((output) => output.exit_code),
    z.object({ exitCode: z.number() }).transform((output) => output.exitCode),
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

export type Tracked = Call & { endsBy: EndsBy };

function tail(text: string) {
  return text.length > OUTPUT_LIMIT ? text.slice(-OUTPUT_LIMIT) : text;
}

function isSettled(status: string) {
  return status === "completed" || status === "failed";
}

function contentText(update: Extract<SessionUpdate, { toolCallId: string }>) {
  const texts = (update.content ?? []).flatMap((entry) =>
    entry.type === "content" && entry.content.type === "text" ? [entry.content.text] : [],
  );
  return texts.length > 0 ? texts.join("\n") : null;
}

function merge(call: Call, update: Extract<SessionUpdate, { toolCallId: string }>): Call {
  const input = update.rawInput === undefined ? null : ToolInputSchema.parse(update.rawInput);
  const meta = TerminalMetaSchema.parse(update._meta);
  let { output, terminal, exitCode } = call;
  const text = contentText(update);
  if (text !== null) output = tail(text);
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
  switch (call.endsBy) {
    case "terminal":
      return call.terminal === "exited";
    case "status":
      return isSettled(call.status) || call.terminal === "exited";
    default:
      return false;
  }
}

function isTracked(call: Call): call is Tracked {
  return call.endsBy !== null;
}

function isRunningCommand(call: Call) {
  const command = call.terminal === "open" || call.kind === "execute";
  return call.endsBy === null && !isSettled(call.status) && command;
}

export function backgroundInfo(command: Tracked): BackgroundCommand {
  const { id, command: text, description, startedAt, endedAt, exitCode, awaited } = command;
  return { id, command: text, description, startedAt, endedAt, exitCode, awaited };
}

export function label(command: { command: string | null; description: string | null }) {
  return command.description ?? command.command?.split("\n")[0] ?? "Background command";
}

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

export function createBackgroundTracker() {
  const calls = new Map<string, Call>();

  function list() {
    return [...calls.values()].filter(isTracked);
  }

  function store(next: Call, now: number) {
    const ended = next.endsBy !== null && next.endedAt === null && hasEnded(next);
    const call = ended ? { ...next, endedAt: now } : next;
    if (call.endsBy === null && isSettled(call.status) && call.terminal !== "open") {
      calls.delete(call.id);
    } else {
      calls.set(call.id, call);
    }
    return call;
  }

  return {
    list,
    candidates() {
      return [...calls.values()].filter(
        (call) => (isTracked(call) && call.endedAt === null) || isRunningCommand(call),
      );
    },
    observe(update: SessionUpdate, now: number) {
      if (update.sessionUpdate !== "tool_call" && update.sessionUpdate !== "tool_call_update") {
        return null;
      }
      const before = calls.get(update.toolCallId);
      let call = merge(before ?? blank(update.toolCallId, now), update);
      if (call.endsBy === null && call.status === "completed" && call.terminal === "open") {
        call = { ...call, endsBy: "terminal", wakesAgent: call.taskId !== null };
      }
      const stored = store(call, now);
      if (!isTracked(stored)) return null;
      return { ended: before?.endedAt === null && stored.endedAt !== null ? stored : null };
    },
    turnEnded(now: number) {
      let changed = false;
      for (const call of calls.values()) {
        if (!isRunningCommand(call)) continue;
        store({ ...call, endsBy: "status", wakesAgent: false }, now);
        changed = true;
      }
      return changed;
    },
    taskStarted(task: { toolCallId: string; taskId: string; command: string | null }, now: number) {
      const call = calls.get(task.toolCallId) ?? blank(task.toolCallId, now);
      store(
        {
          ...call,
          taskId: task.taskId,
          command: call.command ?? task.command,
          endsBy: "task",
          wakesAgent: true,
        },
        now,
      );
    },
    taskEnded(
      task: { taskId: string; exitCode: number | null; output: string | null },
      now: number,
    ) {
      const call = [...calls.values()].find((candidate) => candidate.taskId === task.taskId);
      if (!call || call.endedAt !== null) return null;
      const output = task.output === null ? call.output : tail(task.output);
      const stored = store({ ...call, output, exitCode: task.exitCode, endedAt: now }, now);
      return isTracked(stored) ? stored : null;
    },
    mark(ids: string[], awaited: boolean) {
      const matched: Tracked[] = [];
      const unmatched: string[] = [];
      for (const id of ids) {
        const found = [...calls.values()].flatMap((call): Tracked[] => {
          if (isTracked(call)) return [call];
          return isRunningCommand(call) ? [{ ...call, endsBy: "status" }] : [];
        });
        const named = found.filter(
          (command) =>
            command.id === id ||
            command.taskId === id ||
            command.output.includes(id) ||
            command.command?.trim() === id.trim(),
        );
        if (named.length === 0) unmatched.push(id);
        for (const command of named) {
          const next = command.endedAt === null ? { ...command, awaited } : command;
          calls.set(command.id, next);
          matched.push(next);
        }
      }
      return { matched, unmatched };
    },
    endAll(now: number) {
      for (const call of list()) {
        if (call.endedAt === null) calls.set(call.id, { ...call, endedAt: now });
      }
    },
    reset() {
      calls.clear();
    },
  };
}

function updatePart(command: Tracked) {
  const ended = command.exitCode === null ? "finished" : `exited with code ${command.exitCode}`;
  const head = `Command "${label(command)}" (${command.taskId ?? command.id}) ${ended}.`;
  const output = command.output.trimEnd().split("\n").slice(-UPDATE_LINES).join("\n");
  return output ? `${head} The end of its output:\n\n${output}` : `${head} It printed nothing.`;
}

export function backgroundUpdate(commands: Tracked[]) {
  return `${BACKGROUND_TAG}\n${commands.map(updatePart).join("\n\n---\n\n")}\n</background-update>`;
}

const STARTS_WORK = new Set(["agent_message_chunk", "agent_thought_chunk", "tool_call"]);

export function createBackgroundWork(options: {
  emit(message: MainMessage): void;
  wake(text: string): void;
  holdChanged(): void;
}) {
  const tracker = createBackgroundTracker();
  let sessionId: string | null = null;
  let replaying = false;
  let promptRunning = false;
  let selfTurn = false;
  let selfTurnStartedAt = Number.NEGATIVE_INFINITY;
  let quietTimer: NodeJS.Timeout | null = null;
  const pendingWakes = new Map<string, NodeJS.Timeout>();

  let sent = "";

  function sendList() {
    const commands = tracker.list().map(backgroundInfo);
    const text = JSON.stringify(commands);
    if (text !== sent) {
      sent = text;
      options.emit({ type: "background", commands });
    }
    options.holdChanged();
  }

  function clearWake(id: string) {
    const timer = pendingWakes.get(id);
    if (timer) clearTimeout(timer);
    pendingWakes.delete(id);
  }

  function clearAll() {
    for (const id of pendingWakes.keys()) clearWake(id);
    if (quietTimer) clearTimeout(quietTimer);
    quietTimer = null;
  }

  function startSelfTurn(now: number) {
    if (!sessionId) return;
    selfTurn = true;
    selfTurnStartedAt = now;
    for (const command of tracker.list()) {
      if (command.wakesAgent) clearWake(command.id);
    }
    options.emit({ type: "turnStarted", sessionId });
    options.holdChanged();
  }

  function endSelfTurn(stopReason: "end_turn" | "cancelled") {
    if (!selfTurn) return;
    selfTurn = false;
    if (quietTimer) clearTimeout(quietTimer);
    quietTimer = null;
    if (sessionId) options.emit({ type: "turnEnded", sessionId, stopReason });
  }

  function keepSelfTurn() {
    if (quietTimer) clearTimeout(quietTimer);
    quietTimer = setTimeout(() => endSelfTurn("end_turn"), SELF_TURN_QUIET_MS);
    quietTimer.unref();
  }

  function deliver(command: Tracked) {
    pendingWakes.delete(command.id);
    const informed =
      command.wakesAgent &&
      (selfTurnStartedAt >= (command.endedAt ?? 0) || promptRunning || selfTurn);
    if (!informed) options.wake(backgroundUpdate([command]));
    options.holdChanged();
  }

  function ended(command: Tracked) {
    if (!command.awaited) return;
    const delay = command.wakesAgent ? SELF_WAKE_GRACE_MS : 0;
    const timer = setTimeout(() => deliver(command), delay);
    timer.unref();
    pendingWakes.set(command.id, timer);
  }

  function observeUpdate(update: SessionUpdate, now: number) {
    if (selfTurn) {
      keepSelfTurn();
      if (update.sessionUpdate === "usage_update" && CostSchema.safeParse(update).success) {
        endSelfTurn("end_turn");
      }
    } else if (STARTS_WORK.has(update.sessionUpdate) && !promptRunning && !replaying) {
      startSelfTurn(now);
      keepSelfTurn();
    }
    const seen = tracker.observe(update, now);
    if (!seen) return;
    if (seen.ended) ended(seen.ended);
    sendList();
  }

  return {
    observe(message: MainMessage) {
      const now = Date.now();
      switch (message.type) {
        case "connecting":
        case "session":
          clearAll();
          tracker.reset();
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
          if (selfTurn) return;
          promptRunning = true;
          break;
        case "turnEnded":
          if (!promptRunning) return;
          promptRunning = false;
          if (tracker.turnEnded(now)) sendList();
          break;
        case "error":
          if (!message.fatal) break;
          clearAll();
          tracker.endAll(now);
          endSelfTurn("cancelled");
          sendList();
          break;
        case "update":
          observeUpdate(message.update, now);
          break;
        case "backgroundTask":
          tracker.taskStarted(message, now);
          sendList();
          break;
        case "backgroundTaskEnded": {
          const command = tracker.taskEnded(message, now);
          if (!command) break;
          ended(command);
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
      if (selfTurn) {
        selfTurn = false;
        if (quietTimer) clearTimeout(quietTimer);
        quietTimer = null;
      }
    },
    cancel() {
      endSelfTurn("cancelled");
    },
    inSelfTurn() {
      return selfTurn;
    },
    mark(ids: string[], waiting: boolean) {
      const result = tracker.mark(ids, waiting);
      sendList();
      return result;
    },
    list: tracker.list,
    candidates: tracker.candidates,
    held() {
      const waiting = tracker
        .list()
        .find(
          (command) =>
            command.awaited && (command.endedAt === null || pendingWakes.has(command.id)),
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
    .transform((method) => method.replace(/^_/, ""))
    .pipe(z.enum(["x.ai/task_backgrounded", "x.ai/task_completed", "x.ai/session_notification"])),
  params: GrokUpdateSchema,
});

export type GrokNotification = z.infer<typeof GrokNotificationSchema>;

export type GrokUpdate = z.input<typeof GrokUpdateSchema>["update"];

const SELF_TURN_PROMPT = /^task-completed-/;

export function grokMessage(
  { params }: GrokNotification,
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
      return SELF_TURN_PROMPT.test(update.prompt_id) ? { type: "selfTurnEnded" } : null;
  }
}
