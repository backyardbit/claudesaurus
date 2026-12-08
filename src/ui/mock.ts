import type { SessionConfigOption, ToolCallStatus, ToolKind } from "@agentclientprotocol/sdk";
import type { SessionUpdate } from "@agentclientprotocol/sdk/unstable";
import type { Bridge, MainMessage, Question, UiMessage } from "../shared/protocol";

type Opt = [value: string, name: string, description?: string];
const sel = (
  id: string,
  name: string,
  category: string,
  currentValue: string,
  opts: Opt[],
): SessionConfigOption => ({
  id,
  name,
  category,
  type: "select",
  currentValue,
  options: opts.map(([value, label, description]) =>
    description ? { value, name: label, description } : { value, name: label },
  ),
});

let configOptions: SessionConfigOption[] = [
  sel("model", "Model", "model", "opus", [
    ["opus", "Opus 5.5", "For complex work and everyday tasks"],
    ["fable", "Fable 5.2", "For your toughest challenges"],
    ["sonnet", "Sonnet 5.5", "Most efficient for simpler tasks"],
    ["haiku", "Haiku 5.5", "Fastest for quick answers"],
  ]),
  sel(
    "effort",
    "Effort",
    "thought_level",
    "medium",
    ["default", "low", "medium", "high", "xhigh", "max"].map((v) => [
      v,
      v.slice(0, 1).toUpperCase() + v.slice(1),
    ]),
  ),
  sel("mode", "Mode", "mode", "default", [
    ["default", "Manual", "Always ask before making changes"],
    ["acceptEdits", "Accept edits", "Automatically accept all file edits"],
    ["plan", "Plan", "Create a plan before making changes"],
    ["auto", "Auto", "Claude handles permission decisions"],
  ]),
  sel("fast", "Fast mode", "speed", "off", [
    ["off", "Off"],
    ["on", "On"],
  ]),
];

const ANSWER = `Fixed. \`TERN_THEME\` now overrides the file:

| Source | Before | After |
| --- | --- | --- |
| \`config.toml\` | wins | loses |
| \`TERN_THEME\` | ignored | **wins** |

The blend weight is $w = \\frac{1}{1 + e^{-k(x - x_0)}}$, and over the whole range:

$$\\int_{-\\infty}^{\\infty} e^{-x^2}\\,dx = \\sqrt{\\pi}$$

Here is a live preview of the picker:

\`\`\`html
<div style="display:flex;gap:10px;align-items:center;font:15px system-ui">
  <button id="b" style="padding:8px 14px;border-radius:8px;border:1px solid #ccc;background:#fff;cursor:pointer">Clicked 0 times</button>
  <canvas id="c" width="260" height="40"></canvas>
</div>
<script>let n=0,t=0;b.onclick=()=>b.textContent="Clicked "+ ++n+" times";const x=c.getContext("2d");setInterval(()=>{x.clearRect(0,0,260,40);x.fillStyle="#d97757";x.fillRect(10+Math.abs(Math.sin(t+=.08))*200,8,36,24)},100);</script>
\`\`\`

\`\`\`ts
export function applyEnv(config: Config) {
  return { ...config, theme: process.env.TERN_THEME ?? config.theme };
}
\`\`\`

Tests pass. <kbd>ctrl</kbd>+<kbd>q</kbd> quits.`;

type Step = [delay: number, message: MainMessage];
const upd = (delay: number, update: SessionUpdate): Step => [delay, { type: "update", update }];
const chunk = (
  delay: number,
  sessionUpdate: "agent_message_chunk" | "agent_thought_chunk",
  text: string,
) => upd(delay, { sessionUpdate, content: { type: "text", text } });
const tc = (
  delay: number,
  toolCallId: string,
  title: string,
  kind: ToolKind,
  status: ToolCallStatus,
  toolName: string,
  extra: Partial<Extract<SessionUpdate, { sessionUpdate: "tool_call" }>> = {},
  parentToolUseId?: string,
) =>
  upd(delay, {
    sessionUpdate: "tool_call",
    toolCallId,
    title,
    kind,
    status,
    ...extra,
    _meta: { claudeCode: { toolName, parentToolUseId } },
  });
const tu = (
  delay: number,
  toolCallId: string,
  status: ToolCallStatus,
  toolName: string,
  rawOutput?: string,
) =>
  upd(delay, {
    sessionUpdate: "tool_call_update",
    toolCallId,
    status,
    rawOutput,
    _meta: { claudeCode: { toolName } },
  });
const planStep = (delay: number, statuses: ("completed" | "in_progress" | "pending")[]) =>
  upd(delay, {
    sessionUpdate: "plan",
    entries: ["Find where the environment is applied", "Swap the load order", "Run the tests"].map(
      (content, i) => ({ content, priority: "medium" as const, status: statuses[i] ?? "pending" }),
    ),
  });

const script = (): Step[] => [
  [
    0,
    {
      type: "userMessage",
      text: "The config loader ignores TERN_THEME. Can you find out why and fix it?",
      images: [],
    },
  ],
  [0, { type: "turnStarted", sessionId: "mock" }],
  upd(300, { sessionUpdate: "session_info_update", title: "Fix TERN_THEME override" }),
  upd(100, { sessionUpdate: "usage_update", used: 64000, size: 200000 }),
  chunk(200, "agent_thought_chunk", "The loader probably applies the environment too early."),
  tc(900, "t1", "grep TERN_THEME", "search", "completed", "Grep", {
    rawInput: { pattern: "TERN_THEME" },
    rawOutput: "README.md\nmain.go",
  }),
  tc(200, "t2", "Read config.go", "read", "completed", "Read", {
    rawInput: { file_path: "/work/my-app/config.go" },
  }),
  planStep(200, ["completed", "in_progress", "pending"]),
  chunk(
    200,
    "agent_message_chunk",
    "Found it: `Load` applies environment overrides **before** reading `config.toml`, so the file wins.\n\nI'll swap the order and add a test.",
  ),
  tc(400, "t3", "Edit config.go", "edit", "completed", "Edit", {
    rawInput: { file_path: "/work/my-app/config.go" },
    content: [
      {
        type: "diff",
        path: "/work/my-app/config.go",
        oldText: "\tapplyEnv(cfg)\n\treadFile(cfg)",
        newText: "\treadFile(cfg)\n\tapplyEnv(cfg) // the environment wins",
      },
    ],
  }),
  tc(300, "t4", "go test ./...", "execute", "pending", "Bash", {
    rawInput: { command: "go test ./...", description: "Run the tests" },
  }),
  [
    300,
    {
      type: "permissionRequest",
      requestId: "p1",
      toolCall: { toolCallId: "t4", title: "go test ./..." },
      options: [
        { optionId: "allow", name: "Allow", kind: "allow_once" },
        { optionId: "always", name: "Always allow go test", kind: "allow_always" },
        { optionId: "reject", name: "Reject", kind: "reject_once" },
      ],
    },
  ],
  [1200, { type: "permissionClosed", requestId: "p1" }],
  tu(600, "t4", "completed", "Bash", "ok  \tconfig\t0.412s\nok  \tcmd/tern\t1.022s"),
  tc(200, "t5", "Check other env overrides", "other", "in_progress", "Agent", {
    rawInput: { description: "Check other env overrides", subagent_type: "Explore" },
  }),
  tc(
    300,
    "t5a",
    "grep os.Getenv",
    "search",
    "completed",
    "Grep",
    { rawInput: { pattern: "os.Getenv" } },
    "t5",
  ),
  tu(300, "t5", "completed", "Agent"),
  planStep(100, ["completed", "completed", "completed"]),
  ...ANSWER.split(/(?<=\s)/).map((text) => chunk(25, "agent_message_chunk", text)),
  upd(50, { sessionUpdate: "usage_update", used: 71000, size: 200000 }),
  [100, { type: "turnEnded", sessionId: "mock", stopReason: "end_turn" }],
];

const mockLink = (): Question => ({
  kind: "link",
  requestId: `l${Date.now()}`,
  toolCallId: null,
  message: "Authenticate with MCP server linear",
  url: "https://mcp.linear.app/authorize?client_id=claudesaurus&state=mock",
  elicitationId: "mock-login",
});

function mockPlanApproval(): Step[] {
  const toolCall = {
    toolCallId: `plan${Date.now()}`,
    title: "Approve Plan",
    kind: "switch_mode" as const,
    status: "pending" as const,
    content: [
      {
        type: "content" as const,
        content: {
          type: "text" as const,
          text: "## Plan: add GREETING.md\n\n- Create `GREETING.md` at the repo root with a short greeting.\n- Run `pnpm check`.\n- Leave the file uncommitted.",
        },
      },
    ],
  };
  return [
    upd(0, { sessionUpdate: "tool_call", ...toolCall }),
    [
      0,
      {
        type: "permissionRequest",
        requestId: `p${Date.now()}`,
        toolCall,
        options: [
          {
            optionId: "exit-plan-default",
            name: "Yes, manually approve edits",
            kind: "allow_once",
          },
          { optionId: "exit-plan-auto", name: "Yes, and use auto mode", kind: "allow_always" },
          { optionId: "reject", name: "No, keep planning", kind: "reject_once" },
        ],
      },
    ],
  ];
}

function mockCompaction(): Step[] {
  const compactionId = `c${Date.now()}`;
  return [
    upd(0, { sessionUpdate: "compaction_update", compactionId, status: "in_progress" }),
    upd(800, {
      sessionUpdate: "compaction_update",
      compactionId,
      status: "completed",
      summary: [
        {
          type: "text",
          text: "1. **Request:** add a greeting file.\n2. **State:** the plan was approved.",
        },
      ],
    }),
  ];
}

const mockQuestion = (): Question => ({
  kind: "form",
  requestId: `q${Date.now()}`,
  toolCallId: null,
  message: "Which store should the cache use?",
  form: {
    type: "object",
    properties: {
      question_0: {
        type: "string",
        title: "Cache",
        oneOf: [
          { const: "Redis", title: "Redis", description: "Shared across instances" },
          {
            const: "In memory",
            title: "In memory",
            description: "Per process, gone on restart",
            _meta: {
              "_claude/askUserQuestionOption": { preview: "```go\ncache := lru.New(1024)\n```" },
            },
          },
        ],
      },
      question_0_custom: {
        type: "string",
        title: "Other",
        description:
          "Type your own answer, or add a note to the option you chose above (optional).",
      },
    },
  },
});

export function createMockBridge(): Bridge {
  const listeners = new Set<(message: MainMessage) => void>();
  const params = new URLSearchParams(location.search);
  const emit = (message: MainMessage) => {
    for (const listener of listeners) listener(message);
  };
  async function play(steps: Step[]) {
    for (const [delay, message] of steps) {
      if (!params.has("static")) await new Promise((r) => window.setTimeout(r, delay));
      emit(message);
    }
  }
  const session = (): MainMessage => ({
    type: "session",
    session: {
      sessionId: "mock",
      cwd: "/home/you/work/my-app",
      agent: { id: "claude-acp", name: "Claude" },
      features: { resume: true, steer: true, systemPrompt: true, embeddedContext: true },
      agentVersion: "mock",
      configOptions,
      loadingHistory: false,
    },
  });

  function onMessage(message: UiMessage) {
    switch (message.type) {
      case "ready":
        emit({ type: "account", account: { label: "Claude Max", email: null } });
        emit(session());
        emit({
          type: "update",
          update: {
            sessionUpdate: "available_commands_update",
            availableCommands: [
              { name: "compact", description: "Summarize the conversation to free up context" },
              { name: "review", description: "Review the current changes" },
              { name: "init", description: "Create a CLAUDE.md for this project" },
            ],
          },
        });
        if (params.has("update")) emit({ type: "updateReady", version: "0.4.0" });
        if (!params.has("empty")) void play(script());
        break;
      case "prompt": {
        const extra: Step[] = [];
        if (/merge/i.test(message.text)) extra.push([0, { type: "celebrate", pr: 28 }]);
        if (/\bask\b/i.test(message.text))
          extra.push([0, { type: "question", question: mockQuestion() }]);
        if (/sign in/i.test(message.text))
          extra.push([0, { type: "question", question: mockLink() }]);
        if (/\bplan\b/i.test(message.text)) extra.push(...mockPlanApproval());
        if (/compact/i.test(message.text)) extra.push(...mockCompaction());
        void play([
          [0, { type: "userMessage", text: message.text, images: message.images }],
          [0, { type: "turnStarted", sessionId: "mock" }],
          chunk(400, "agent_message_chunk", `You said: ${message.text}`),
          [600, { type: "turnEnded", sessionId: "mock", stopReason: "end_turn" }],
          ...extra,
          upd(300, {
            sessionUpdate: "prompt_suggestions_update",
            suggestions: [{ prompt: [{ type: "text", text: "Run the tests" }] }],
          }),
        ]);
        break;
      }
      case "steer":
        emit({ type: "userMessage", text: message.text, images: message.images });
        break;
      case "listSessions": {
        const ago = (h: number) => new Date(Date.now() - h * 3_600_000).toISOString();
        emit({
          type: "sessions",
          sessions: [
            { sessionId: "mock-1", title: "Fix the flaky upload test", updatedAt: ago(2) },
            { sessionId: "mock-2", title: "Add dark mode", updatedAt: ago(30) },
            { sessionId: "mock-3", title: null, updatedAt: ago(216) },
          ],
        });
        break;
      }
      case "resume":
      case "newSession":
        emit(session());
        break;
      case "setConfig":
        configOptions = configOptions.map((o) =>
          o.id === message.configId && o.type === "select"
            ? { ...o, currentValue: String(message.value) }
            : o,
        );
        emit({ type: "configOptions", configOptions });
        break;
      case "permission":
        emit({ type: "permissionClosed", requestId: message.requestId });
        break;
      case "answer":
        if (!(message.requestId.startsWith("l") && message.answer.action === "accept")) {
          emit({ type: "questionClosed", requestId: message.requestId });
        }
        break;
    }
  }

  return {
    send: (message) => void window.setTimeout(() => onMessage(message), 0),
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  };
}
