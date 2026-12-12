import fs from "node:fs";
import path from "node:path";

const images = [{ data: "aGk=", mimeType: "image/png" }];
const odd = 'a <b>&</b> "q" \\    é 😀\n\t\u0001';

const ui = [
  { type: "ready" },
  { type: "prompt", text: odd, images },
  { type: "prompt", text: "", images: [] },
  { type: "steer", text: "go on", images: [] },
  { type: "cancel" },
  { type: "permission", requestId: "r1", optionId: "allow" },
  { type: "permission", requestId: "r1", optionId: null },
  {
    type: "answer",
    requestId: "q1",
    answer: { action: "accept", content: { question_0: "b", a: ["x", "y"], n: 2, ok: true } },
  },
  { type: "answer", requestId: "q1", answer: { action: "accept" } },
  { type: "answer", requestId: "q1", answer: { action: "decline" } },
  { type: "answer", requestId: "q1", answer: { action: "cancel" } },
  { type: "setConfig", configId: "mode", value: "auto" },
  { type: "setConfig", configId: "fast", value: true },
  { type: "setConfig", configId: "fast", value: false },
  { type: "newSession" },
  { type: "listSessions" },
  { type: "resume", sessionId: "s1" },
  { type: "listAgents" },
  { type: "checkConnectors" },
  { type: "updateConnector", agentId: "codex-acp" },
  { type: "listProjects" },
  { type: "openProject", projectId: "chan_01abc" },
  { type: "switchAgent", agentId: "codex-acp" },
  { type: "authenticate", methodId: "claude-login" },
  { type: "retryAuth" },
  { type: "setDrawing", drawing: "patches" },
  { type: "copy", text: odd },
  { type: "openLink", url: "https://example.com/?a=1&b=<2>" },
  { type: "focusSubagent", id: "sub-1" },
  { type: "looked" },
  { type: "restart" },
  { type: "quit" },
];

const agent = { id: "claude-acp", name: "Claude" };
const configOptions = [
  {
    id: "model",
    name: "Model",
    description: "Which model answers",
    category: "model",
    type: "select",
    currentValue: "opus",
    options: [
      { value: "opus", name: "Opus", description: "Most capable" },
      { value: "haiku", name: "Haiku", _meta: { fast: true } },
    ],
  },
  {
    id: "mode",
    name: "Mode",
    category: "mode",
    type: "select",
    currentValue: "default",
    options: [
      { group: "safe", name: "Safe", options: [{ value: "default", name: "Manual" }] },
      { group: "fast", name: "Fast", options: [{ value: "auto", name: "Auto" }] },
    ],
  },
  {
    id: "fast",
    name: "Fast mode",
    type: "boolean",
    currentValue: false,
    somethingNew: [1, 2.5, null],
  },
];

const main = [
  { type: "connecting", agent, detail: null },
  { type: "connecting", agent, detail: "Starting Claude…" },
  {
    type: "auth",
    auth: {
      methods: [
        { id: "login", name: "Log in", description: null, kind: "terminal" },
        { id: "api", name: "API key", description: "Use a key", kind: "agent" },
      ],
      status: "Trying again…",
      command: null,
    },
  },
  { type: "auth", auth: { methods: [], status: null, command: "claude 'log in'" } },
  {
    type: "agents",
    agents: [
      {
        id: "claude-acp",
        name: "Claude",
        version: "0.110.0",
        description: "Anthropic's Claude Code, built in",
      },
      { id: "kiro", name: "Kiro", version: "3.0.0", description: null },
    ],
  },
  {
    type: "connectors",
    state: {
      connectors: [
        {
          id: "codex-acp",
          name: "Codex",
          version: "2.14.0",
          cli: "0.176.1",
          changes: ["2.14.0 → 2.16.0", "CLI 0.176.1 → 0.177.3"],
          status: "failed",
          problem: "Connector stopped during initialization.",
        },
        {
          id: "claude-acp",
          name: "Claude",
          version: "0.110.0",
          cli: null,
          changes: [],
          status: "current",
        },
      ],
      checking: true,
      problem: "Could not check connector registry or Codex CLI. Try again later.",
    },
  },
  { type: "connectors", state: { connectors: [], checking: false, problem: null } },
  {
    type: "projects",
    projects: [
      {
        id: "chan_01abc",
        name: "Field notes",
        icon: "Beaker",
        color: "aqua",
        hasUnread: true,
        waitingCount: 2,
        lastActivityAt: "2026-12-11T10:00:00.000Z",
      },
      {
        id: "chan_02",
        name: "Plain",
        icon: null,
        color: null,
        hasUnread: false,
        waitingCount: 0,
        lastActivityAt: null,
      },
    ],
    problem: null,
    iconFont:
      "file:///Applications/Claude.app/Contents/Resources/fonts/anthropicons-variable.woff2",
  },
  { type: "projects", projects: [], problem: null, iconFont: null },
  {
    type: "projects",
    projects: null,
    problem:
      "Claude Code is not signed in to claude.ai. Run `claude` and /login, then reopen this.",
    iconFont: null,
  },
  {
    type: "session",
    session: {
      sessionId: "s1",
      cwd: "/work/project",
      agent,
      agentVersion: "0.110.0",
      features: { resume: true, steer: true, systemPrompt: true, embeddedContext: false },
      configOptions,
      loadingHistory: false,
    },
  },
  {
    type: "session",
    session: {
      sessionId: "s2",
      cwd: "/w",
      agent,
      agentVersion: "",
      features: { resume: false, steer: false, systemPrompt: false, embeddedContext: false },
      configOptions: [],
      loadingHistory: true,
    },
  },
  { type: "account", account: { label: "Claude Max", email: "someone@example.com" } },
  { type: "account", account: { label: "Claude", email: null } },
  { type: "historyLoaded" },
  { type: "updateReady", version: "1.2.3" },
  { type: "draft", text: odd },
  { type: "toast", text: "Link copied" },
  { type: "celebrate", pr: 64 },
  { type: "celebrate", pr: null },
  {
    type: "subagents",
    subagents: [
      {
        id: "sub-1",
        agentId: "codex-acp",
        agentName: "Codex",
        title: "Port the tests",
        status: "working",
        activity: "Read a.ts",
        startedAt: 1795543200000,
        endedAt: null,
        branch: "claudesaurus/port-tests",
        host: "odyssey",
      },
      {
        id: "sub-2",
        agentId: "claude-acp",
        agentName: "Claude",
        title: "Review",
        status: "done",
        activity: null,
        startedAt: 1795543200000,
        endedAt: 1795543260000,
        branch: null,
        host: null,
      },
    ],
  },
  { type: "subagents", subagents: [] },
  {
    type: "background",
    commands: [
      {
        id: "ci",
        command: "gh pr checks 39 --watch",
        description: null,
        startedAt: 1,
        endedAt: null,
        exitCode: null,
        awaited: true,
      },
      {
        id: "t",
        command: null,
        description: "Run the tests",
        startedAt: 1,
        endedAt: 2,
        exitCode: 3,
        awaited: false,
      },
    ],
  },
  { type: "background", commands: [] },
  {
    type: "workflowRun",
    toolCallId: "wf-1",
    report: {
      status: "completed",
      name: "count-ts-files",
      description: "Count .ts files under src/ui and src/main in parallel",
      phases: ["Count"],
      startedAt: 1000,
      endedAt: 6890,
      agents: [
        {
          label: "count:src/ui",
          phase: "Count",
          state: "done",
          startedAt: 1030,
          endedAt: 4387.5,
          tokens: 34123,
          toolCalls: 2,
          activity: "StructuredOutput: src/ui",
          attempt: 1,
        },
        {
          label: "a2",
          phase: null,
          state: "working",
          startedAt: 1795543200000,
          endedAt: null,
          tokens: null,
          toolCalls: null,
          activity: null,
          attempt: 2,
        },
      ],
    },
  },
  {
    type: "workflowRun",
    toolCallId: "wf-2",
    report: {
      status: "running",
      name: null,
      description: null,
      phases: [],
      startedAt: null,
      endedAt: null,
      agents: [],
    },
  },
  { type: "backgroundTask", toolCallId: "call-1", taskId: "e8eb", command: "/tmp/ticks.sh" },
  { type: "backgroundTask", toolCallId: "call-1", taskId: "e8eb", command: null },
  { type: "backgroundTaskEnded", taskId: "e8eb", exitCode: 0, output: "ticks done\n" },
  { type: "backgroundTaskEnded", taskId: "e8eb", exitCode: null, output: null },
  { type: "selfTurnEnded" },
  {
    type: "sessions",
    sessions: [
      { sessionId: "a", title: "Fix the build", updatedAt: "2026-12-11T10:00:00.000Z" },
      { sessionId: "b", title: null, updatedAt: null },
    ],
  },
  { type: "sessions", sessions: [] },
  { type: "configOptions", configOptions },
  { type: "configOptions", configOptions: [] },
  { type: "userMessage", text: "Reply with the word pong", images: [] },
  { type: "userMessage", text: "", images },
  {
    type: "update",
    update: {
      sessionUpdate: "agent_message_chunk",
      content: { type: "text", text: odd },
      messageId: "m1",
    },
  },
  {
    type: "update",
    update: {
      sessionUpdate: "tool_call",
      toolCallId: "t1",
      title: "Write hello.txt",
      kind: "edit",
      status: "completed",
      rawInput: { file_path: "/work/project/hello.txt", content: "hello\n" },
      content: [
        { type: "diff", path: "/work/project/hello.txt", oldText: null, newText: "hello\n" },
      ],
      _meta: { claudeCode: { toolName: "Write" } },
    },
  },
  {
    type: "update",
    update: {
      sessionUpdate: "usage_update",
      used: 1200,
      size: 200000,
      cost: { amount: 0.25, currency: "USD" },
    },
  },
  {
    type: "update",
    update: { sessionUpdate: "a_variant_from_the_future", anything: { goes: [1, "two", null] } },
  },
  {
    type: "permissionRequest",
    requestId: "p1",
    toolCall: {
      toolCallId: "t2",
      title: "rm -rf build",
      kind: "execute",
      rawInput: { command: "rm -rf build" },
    },
    options: [
      { optionId: "allow", name: "Allow", kind: "allow_once" },
      { optionId: "reject", name: "Reject", kind: "reject_once", _meta: { why: "<none>" } },
    ],
  },
  { type: "permissionRequest", requestId: "p2", toolCall: { toolCallId: "t3" }, options: [] },
  { type: "permissionClosed", requestId: "p1" },
  {
    type: "question",
    question: {
      requestId: "q1",
      kind: "form",
      toolCallId: null,
      message: "Which color?",
      form: {
        type: "object",
        properties: {
          zebra: { type: "string", oneOf: [{ const: "Blue", title: "Blue" }] },
          apple: { type: "boolean" },
        },
        required: ["zebra"],
      },
    },
  },
  {
    type: "question",
    question: {
      requestId: "q2",
      kind: "link",
      toolCallId: "t4",
      message: "Sign in to Linear",
      url: "https://example.com/login?next=<home>&x=1",
      elicitationId: "login",
    },
  },
  { type: "questionClosed", requestId: "q1" },
  { type: "turnStarted", sessionId: "s1" },
  { type: "turnEnded", sessionId: "s1", stopReason: "end_turn" },
  { type: "turnEnded", sessionId: "s1", stopReason: "error" },
  { type: "error", fatal: false, message: "Could not change mode: no such option" },
  { type: "error", fatal: true, message: "Claude exited (code 1).\nboom" },
];

const here = import.meta.dirname;
const lines = (messages) => `${messages.map((m) => JSON.stringify(m)).join("\n")}\n`;
fs.writeFileSync(path.join(here, "ui.jsonl"), lines(ui));
fs.writeFileSync(path.join(here, "main.jsonl"), lines(main));
