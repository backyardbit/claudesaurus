import type { SessionUpdate } from "@agentclientprotocol/sdk/unstable";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { MainMessage } from "../shared/protocol";
import {
  createBackgroundWork,
  GrokNotificationSchema,
  type GrokUpdate,
  grokMessage,
} from "./background";

function update(sessionUpdate: SessionUpdate): MainMessage {
  return { type: "update", update: sessionUpdate };
}

function sessionMessage(loadingHistory: boolean): MainMessage {
  return {
    type: "session",
    session: {
      sessionId: "s1",
      cwd: "/w",
      agent: { id: "claude-acp", name: "Claude" },
      agentVersion: "",
      features: { resume: true, steer: true, systemPrompt: true, embeddedContext: true },
      configOptions: [],
      loadingHistory,
    },
  };
}

const session = sessionMessage(false);

function harness() {
  const emitted: MainMessage[] = [];
  const wakes: string[] = [];
  const work = createBackgroundWork({
    emit: (message) => {
      emitted.push(message);
      work.observe(message);
    },
    wake: (text) => wakes.push(text),
    holdChanged: () => {},
  });
  const play = (...messages: MainMessage[]) => {
    for (const message of messages) work.observe(message);
  };
  play(session);
  return { work, emitted, wakes, play };
}

const prompt = (): MainMessage[] => [{ type: "turnStarted", sessionId: "s1" }];
const turnEnd = (): MainMessage => ({ type: "turnEnded", sessionId: "s1", stopReason: "end_turn" });

function claudeBackground(id: string): MainMessage[] {
  return [
    update({
      sessionUpdate: "tool_call",
      toolCallId: id,
      title: "Terminal",
      kind: "execute",
      status: "pending",
      content: [{ type: "terminal", terminalId: id }],
      _meta: { claudeCode: { toolName: "Bash" }, terminal_info: { terminal_id: id } },
    }),
    update({
      sessionUpdate: "tool_call_update",
      toolCallId: id,
      rawInput: { command: "gh pr checks 39 --watch", run_in_background: true },
    }),
    update({
      sessionUpdate: "tool_call_update",
      toolCallId: id,
      _meta: {
        claudeCode: { toolName: "Bash", toolResponse: { stdout: "", backgroundTaskId: "b4h2" } },
      },
    }),
    update({
      sessionUpdate: "tool_call_update",
      toolCallId: id,
      _meta: {
        terminal_output: { terminal_id: id, data: "Command running in background with ID: b4h2." },
      },
    }),
    update({ sessionUpdate: "tool_call_update", toolCallId: id, status: "completed" }),
  ];
}

const claudeExit = (id: string) =>
  update({
    sessionUpdate: "tool_call_update",
    toolCallId: id,
    _meta: { terminal_exit: { terminal_id: id, exit_code: null, signal: null } },
  });

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

test("a Claude command left running in the background is listed until its terminal exits", () => {
  const { work, play } = harness();
  play(...prompt(), ...claudeBackground("ci"), turnEnd());
  expect(work.list()).toMatchObject([{ id: "ci", taskId: "b4h2", endedAt: null }]);
  play(claudeExit("ci"));
  expect(work.list()[0]?.endedAt).not.toBeNull();
});

test("a foreground command is never listed", () => {
  const { work, play } = harness();
  play(
    ...prompt(),
    update({
      sessionUpdate: "tool_call",
      toolCallId: "ls",
      title: "Terminal",
      kind: "execute",
      status: "pending",
      _meta: { terminal_info: { terminal_id: "ls" } },
    }),
    update({
      sessionUpdate: "tool_call_update",
      toolCallId: "ls",
      status: "completed",
      _meta: { terminal_exit: { terminal_id: "ls", exit_code: 0, signal: null } },
    }),
    turnEnd(),
  );
  expect(work.list()).toEqual([]);
});

test("waiting holds until the command ends and Claude wakes itself, so the chat sends no wake", () => {
  const { work, wakes, emitted, play } = harness();
  play(...prompt(), ...claudeBackground("ci"), turnEnd());
  expect(work.mark(["b4h2"], true).matched).toHaveLength(1);
  expect(work.held()).toBe("Waiting on gh pr checks 39 --watch");
  play(claudeExit("ci"));
  expect(work.held()).not.toBeNull();
  play(update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Green." } }));
  expect(work.inSelfTurn()).toBe(true);
  expect(emitted).toContainEqual({ type: "turnStarted", sessionId: "s1" });
  expect(work.held()).toBeNull();
  play(
    update({
      sessionUpdate: "usage_update",
      used: 1,
      size: 2,
      cost: { amount: 1, currency: "USD" },
    }),
  );
  expect(work.inSelfTurn()).toBe(false);
  expect(emitted).toContainEqual({ type: "turnEnded", sessionId: "s1", stopReason: "end_turn" });
  vi.advanceTimersByTime(60_000);
  expect(wakes).toEqual([]);
});

test("if Claude does not wake itself, the chat wakes it", () => {
  const { work, wakes, play } = harness();
  play(...prompt(), ...claudeBackground("ci"), turnEnd());
  work.mark(["ci"], true);
  play(claudeExit("ci"));
  vi.advanceTimersByTime(10_000);
  expect(wakes).toHaveLength(1);
  expect(wakes[0]).toContain('Command "gh pr checks 39 --watch" (b4h2) finished.');
  expect(work.held()).toBeNull();
});

test("Codex can wait on a command still running in its turn, and the chat wakes it when it ends", () => {
  const { work, wakes, play } = harness();
  play(
    ...prompt(),
    update({
      sessionUpdate: "tool_call",
      toolCallId: "exec-1",
      title: "/tmp/ticks.sh",
      kind: "execute",
      status: "in_progress",
      rawInput: { command: "/tmp/ticks.sh", cwd: "/tmp" },
      content: [{ type: "terminal", terminalId: "exec-1" }],
      _meta: { terminal_info: { terminal_id: "exec-1" } },
    }),
  );
  expect(work.mark(["/tmp/ticks.sh"], true).matched).toHaveLength(1);
  play(turnEnd());
  expect(work.list()).toMatchObject([{ id: "exec-1", endedAt: null, awaited: true }]);
  play(
    update({
      sessionUpdate: "tool_call_update",
      toolCallId: "exec-1",
      _meta: { terminal_output: { terminal_id: "exec-1", data: "tick 2\n" } },
    }),
    update({
      sessionUpdate: "tool_call_update",
      toolCallId: "exec-1",
      status: "completed",
      rawOutput: { exit_code: 3 },
    }),
  );
  vi.advanceTimersByTime(0);
  expect(wakes).toHaveLength(1);
  expect(wakes[0]).toContain("exited with code 3. The end of its output:\n\ntick 2");
});

test("an unmarked command that ends wakes nobody", () => {
  const { wakes, play } = harness();
  play(...prompt(), ...claudeBackground("dev"), turnEnd(), claudeExit("dev"));
  vi.advanceTimersByTime(60_000);
  expect(wakes).toEqual([]);
});

test("Grok's own task notifications start and end its background commands and its turn", () => {
  const { work, wakes, emitted, play } = harness();
  const grok = (update: GrokUpdate, method: string) =>
    grokMessage(
      GrokNotificationSchema.parse({ method, params: { sessionId: "s1", update } }),
      "s1",
    );
  const started = grok(
    {
      sessionUpdate: "task_backgrounded",
      tool_call_id: "call-1",
      task_id: "e8eb",
      command: "/tmp/ticks.sh",
    },
    "_x.ai/task_backgrounded",
  );
  const ended = grok(
    {
      sessionUpdate: "task_completed",
      task_snapshot: { task_id: "e8eb", exit_code: 0, output: "ticks done\n" },
    },
    "_x.ai/task_completed",
  );
  const turnOver = grok(
    { sessionUpdate: "turn_completed", prompt_id: "task-completed-e8eb" },
    "_x.ai/session_notification",
  );
  expect(started && ended && turnOver).toBeTruthy();
  if (!started || !ended || !turnOver) return;
  play(...prompt(), started, turnEnd());
  work.mark(["e8eb"], true);
  expect(work.held()).toBe("Waiting on /tmp/ticks.sh");
  play(ended);
  play(update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Done." } }));
  play(turnOver);
  expect(emitted.filter((message) => message.type === "turnEnded")).toHaveLength(1);
  vi.advanceTimersByTime(60_000);
  expect(wakes).toEqual([]);
  expect(work.list()[0]).toMatchObject({ exitCode: 0, output: "ticks done\n" });
});

test("a turn Grok starts for something else is not taken for a self-started turn's end", () => {
  const notification = (sessionId: string, update: GrokUpdate) =>
    GrokNotificationSchema.parse({
      method: "_x.ai/session_notification",
      params: { sessionId, update },
    });
  const own = notification("s1", { sessionUpdate: "turn_completed", prompt_id: "e777" });
  expect(grokMessage(own, "s1")).toBeNull();
  const other = notification("s2", {
    sessionUpdate: "turn_completed",
    prompt_id: "task-completed-1",
  });
  expect(grokMessage(other, "s1")).toBeNull();
});

test("history replay starts no self-started turn", () => {
  const { work, play } = harness();
  play(
    sessionMessage(true),
    update({ sessionUpdate: "agent_message_chunk", content: { type: "text", text: "Old." } }),
  );
  expect(work.inSelfTurn()).toBe(false);
});

test("an id the chat cannot see matches nothing, and the command still running in the turn is offered", () => {
  const { work, play } = harness();
  play(
    ...prompt(),
    update({
      sessionUpdate: "tool_call",
      toolCallId: "exec-2",
      title: "bash /tmp/ticks.sh",
      kind: "execute",
      status: "in_progress",
      rawInput: { command: "bash /tmp/ticks.sh" },
    }),
  );
  expect(work.mark(["80434"], true)).toMatchObject({ matched: [], unmatched: ["80434"] });
  expect(work.candidates().map((command) => command.command)).toEqual(["bash /tmp/ticks.sh"]);
  expect(work.mark(["bash /tmp/ticks.sh"], true).matched).toHaveLength(1);
});
