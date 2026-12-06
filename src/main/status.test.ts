import { expect, test } from "vitest";
import type { MainMessage } from "../shared/protocol";
import {
  CLEAR_STATUS,
  createStatusReporter,
  encodeNotification,
  encodeStatus,
  type StatusReport,
  statusApp,
} from "./status";

const PREFIX = "\x1b]7501;";
const TERMINATOR = "\x1b\\";

function decode(sequence: string) {
  if (!sequence.startsWith(PREFIX) || !sequence.endsWith(TERMINATOR)) return { other: sequence };
  const body = sequence.slice(PREFIX.length, -TERMINATOR.length);
  const pairs = Object.fromEntries(
    body.split(":").map((pair): [string, string] => {
      const [key = "", value = ""] = pair.split(/=(.*)/s);
      return [key, value];
    }),
  );
  if (pairs.msg) pairs.msg = Buffer.from(pairs.msg, "base64").toString("utf8");
  return pairs;
}

function reporter() {
  const written: string[] = [];
  let time = 0;
  const status = createStatusReporter(
    (sequence) => written.push(sequence),
    () => time,
  );
  return {
    status,
    states: () => written.map(decode),
    advance(ms: number) {
      time += ms;
    },
  };
}

const session: MainMessage = {
  type: "session",
  session: {
    sessionId: "s",
    cwd: "/w",
    agent: { id: "claude-acp", name: "Claude" },
    features: { resume: true, steer: true, systemPrompt: true, embeddedContext: true },
    agentVersion: "1",
    configOptions: [],
    loadingHistory: false,
  },
};
const prompt: MainMessage = { type: "turnStarted", sessionId: "s" };

function tool(title: string): MainMessage {
  return { type: "update", update: { sessionUpdate: "tool_call", toolCallId: title, title } };
}

test("encodes a report with the app name and a base64 message", () => {
  const report: StatusReport = { state: "working", message: "Edit a.ts" };
  expect(encodeStatus(report)).toBe(
    `\x1b]7501;state=working:app=claude-code:msg=${btoa("Edit a.ts")}\x1b\\`,
  );
  expect(encodeStatus({ state: "idle" })).toBe("\x1b]7501;state=idle:app=claude-code\x1b\\");
});

test("keeps control characters and long text out of a report", () => {
  const { msg } = decode(
    encodeStatus({ state: "done", message: `one\ntwo\x1b[0m ${"x".repeat(400)}` }),
  );
  expect(msg).not.toMatch(/\p{Cc}/u);
  expect(msg?.startsWith("one two [0m")).toBe(true);
  expect(msg?.length).toBe(200);
});

test("a notification's text cannot add fields", () => {
  expect(encodeNotification("a;b", "c;d\ne")).toBe("\x1b]777;notify;a,b;c,d e\x1b\\");
});

test("reports idle, then working with what Claude is doing, then done when out of sight", () => {
  const { status, states, advance } = reporter();
  status.focus(false);
  status.observe(session);
  status.observe(prompt);
  status.observe(tool("Read a.ts"));
  advance(100);
  status.observe(tool("Read b.ts"));
  advance(2000);
  status.observe(tool("Edit a.ts"));
  status.observe({ type: "turnEnded", sessionId: "s", stopReason: "end_turn" });
  expect(states()).toMatchObject([
    { state: "idle" },
    { state: "working" },
    { state: "working", msg: "Read a.ts" },
    { state: "working", msg: "Edit a.ts" },
    { state: "done" },
    { other: encodeNotification("Claudesaurus", "Claude finished") },
  ]);
});

test("a turn that ends in view is idle, with no notification", () => {
  const { status, states } = reporter();
  status.focus(true);
  status.observe(prompt);
  status.observe({ type: "turnEnded", sessionId: "s", stopReason: "end_turn" });
  expect(states()).toMatchObject([{ state: "working" }, { state: "idle" }]);
});

test("coming back to a finished turn marks it seen", () => {
  const { status, states } = reporter();
  status.observe(prompt);
  status.observe({ type: "turnEnded", sessionId: "s", stopReason: "end_turn" });
  status.focus(true);
  expect(states().map((state) => state.state)).toEqual(["working", "done", "idle"]);
});

test("a permission prompt blocks until it is answered", () => {
  const { status, states } = reporter();
  status.focus(true);
  status.observe(prompt);
  status.observe({
    type: "permissionRequest",
    requestId: "p",
    toolCall: { toolCallId: "t", title: "rm -rf build" },
    options: [],
  });
  status.observe({ type: "permissionClosed", requestId: "p" });
  expect(states()).toMatchObject([
    { state: "working" },
    { state: "blocked", kind: "permission", msg: "rm -rf build" },
    { state: "working" },
  ]);
});

test("a question blocks until it is answered", () => {
  const { status, states } = reporter();
  status.focus(true);
  status.observe(prompt);
  status.observe({
    type: "question",
    question: {
      kind: "form",
      requestId: "q",
      toolCallId: null,
      message: "Which database?",
      form: { type: "object", properties: {} },
    },
  });
  status.observe({ type: "questionClosed", requestId: "q" });
  expect(states()).toMatchObject([
    { state: "working" },
    { state: "blocked", msg: "Which database?" },
    { state: "working" },
  ]);
});

test("stopping a turn is idle, and a failed one is an error", () => {
  const { status, states } = reporter();
  status.focus(true);
  status.observe(prompt);
  status.observe({ type: "turnEnded", sessionId: "s", stopReason: "cancelled" });
  status.observe(prompt);
  status.observe({ type: "turnEnded", sessionId: "s", stopReason: "error" });
  expect(states().map((state) => state.state)).toEqual(["working", "idle", "working", "error"]);
});

test("history replayed from a past session reports nothing", () => {
  const { status, states } = reporter();
  status.observe(session);
  status.observe(tool("Read a.ts"));
  expect(states()).toMatchObject([{ state: "idle" }]);
});

test("clearing removes the records", () => {
  const { status, states } = reporter();
  status.clear();
  expect(CLEAR_STATUS).toBe("\x1b]7501;state=clear\x1b\\");
  expect(states()).toEqual([{ state: "clear" }]);
});

test("reports each agent under the program name Rex knows it by", () => {
  expect(statusApp("claude-acp")).toBe("claude-code");
  expect(statusApp("codex-acp")).toBe("codex");
  expect(statusApp("grok-build")).toBe("grok-build");
  expect(statusApp("antigravity-acp")).toBe("agy");
  expect(statusApp("gemini")).toBe("gemini");
  expect(statusApp("cursor")).toBe("cursor-agent");
  expect(statusApp("opencode")).toBe("opencode");
  expect(statusApp("goose")).toBe("goose");
  expect(statusApp("an-agent-id-far-too-long-for-the-protocol")).toBe("claude-code");
  expect(statusApp("bad:id")).toBe("claude-code");
});

test("switching agents reports the new agent, idle until it works", () => {
  const { status, states } = reporter();
  status.observe(session);
  status.observe(prompt);
  status.observe({
    type: "connecting",
    agent: { id: "antigravity-acp", name: "Antigravity" },
    detail: null,
  });
  status.observe({
    type: "connecting",
    agent: { id: "antigravity-acp", name: "Antigravity" },
    detail: "Starting…",
  });
  expect(states().map(({ state, app }) => `${state} ${app}`)).toEqual([
    "idle claude-code",
    "working claude-code",
    "idle agy",
  ]);
});
