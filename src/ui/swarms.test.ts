import { expect, test } from "vitest";
import type { MainMessage, SubagentInfo } from "../shared/protocol";
import { type Item, initialState, reduce, type State, type ToolState } from "./store";
import { deriveSwarms } from "./swarms";
import { advanceWorkflow, parseWorkflowText, scriptMeta } from "./workflow";

const PROGRESS = `Review the diff

Last activity: verify:a

12,000 tokens · 9 tool calls · 40s

**Review**
- bugs: done · 8,000 tokens · 5 tool calls · 20s
- perf: failed (attempt 2) · 1,000 tokens · 1 tool call · 4s

**Verify**
- verify:a: running · 3,000 tokens · 3 tool calls · 12s · Bash: pnpm test · --run

**Report**
- not started`;

function tool(toolCallId: string, extra: Partial<ToolState> = {}): ToolState {
  return {
    toolCallId,
    title: toolCallId,
    toolName: null,
    kind: "other",
    status: "in_progress",
    content: [],
    locations: [],
    rawInput: undefined,
    input: {},
    output: null,
    response: null,
    startedAt: 0,
    endedAt: null,
    timed: true,
    children: [],
    ...extra,
  };
}

const toolItem = (t: ToolState): Item => ({ kind: "tool", id: t.toolCallId, tool: t });
const user = (id: string, text: string): Item => ({
  kind: "user",
  id,
  messageId: null,
  text,
  images: [],
});

function subagent(id: string, status: SubagentInfo["status"], startedAt: number): SubagentInfo {
  return {
    id,
    agentId: "codex-acp",
    agentName: "Codex",
    title: id,
    status,
    activity: null,
    startedAt,
    endedAt: status === "done" ? startedAt + 5 : null,
    branch: null,
    host: null,
  };
}

const spawn = (id: string, block: string) =>
  tool(id, { title: "mcp__claudesaurus__spawn_subagent", output: `Started subagent ${block}` });

test("reads the phases and agents of Claude's workflow progress", () => {
  const snapshot = parseWorkflowText(PROGRESS);
  expect(snapshot.summary).toBe("Review the diff");
  expect(snapshot.tokens).toBe(12000);
  expect(snapshot.phases.map((p) => p.title)).toEqual(["Review", "Verify", "Report"]);
  expect(snapshot.agents).toEqual([
    expect.objectContaining({ label: "bugs", state: "done", phase: 0, tokens: 8000 }),
    expect.objectContaining({ label: "perf", state: "failed", attempt: 2, toolCalls: 1 }),
    expect.objectContaining({
      label: "verify:a",
      state: "working",
      phase: 1,
      durationMs: 12000,
      activity: "Bash: pnpm test · --run",
    }),
  ]);
});

test("reads a workflow script's name, description and phases before any progress", () => {
  const meta = scriptMeta(`export const meta = {
    name: 'review-changes',
    description: "Find bugs, then verify them",
    phases: [{ title: 'Review', detail: 'name: nope' }, { title: \`Verify\` }],
  }
  const x = { name: 'later' }`);
  expect(meta).toEqual({
    name: "review-changes",
    description: "Find bugs, then verify them",
    phases: [
      { index: 0, title: "Review" },
      { index: 1, title: "Verify" },
    ],
  });
});

test("a workflow agent keeps the time it was first seen and ends when it settles", () => {
  const text = (state: string, seconds: number) =>
    `**Review**\n- bugs: ${state} · 1 tokens · 1 tool calls · ${seconds}s`;
  const call = (body: string) =>
    tool("wf", {
      toolName: "Workflow",
      content: [{ type: "content", content: { type: "text", text: body } }],
    });
  const first = advanceWorkflow(undefined, call(text("running", 3)), 10_000);
  expect(first.members[0]).toMatchObject({ startedAt: 7_000, endedAt: null });
  const later = advanceWorkflow(first, call(text("done", 8)), 20_000);
  expect(later.members[0]).toMatchObject({ startedAt: 7_000, endedAt: 15_000, state: "done" });
  const result = advanceWorkflow(later, call("All findings verified."), 30_000);
  expect(result.members).toEqual(later.members);
  expect(result.phases).toEqual(later.phases);
});

test("subagents and agent calls of one prompt form a run; wake-ups stay in it", () => {
  const items = [
    user("u1", "Review this branch\nwith detail"),
    toolItem(spawn("s1", "block:a")),
    user("u2", "<subagent-update>\nSubagent finished"),
    toolItem(spawn("s2", "block:b")),
    toolItem(tool("t1", { toolName: "Agent", rawInput: { description: "Explore" } })),
    user("u3", "Next thing"),
    toolItem(spawn("s3", "block:c")),
  ];
  const swarms = deriveSwarms(
    items,
    [
      subagent("block:a", "done", 1),
      subagent("block:b", "asking", 2),
      subagent("block:c", "working", 3),
    ],
    {},
    { id: "claude-acp", name: "Claude" },
  );
  expect(swarms).toHaveLength(1);
  expect(swarms[0]).toMatchObject({
    id: "subagents:u1",
    title: "Review this branch",
    status: "asking",
    endedAt: null,
  });
  expect(swarms[0]?.members.map((m) => [m.label, m.toolCallId])).toEqual([
    ["block:a", "s1"],
    ["block:b", "s2"],
  ]);
});

test("parallel agent calls from Claude, Cursor and OpenCode each make a run", () => {
  const claude = [
    toolItem(tool("a1", { toolName: "Agent", rawInput: { description: "Find uses" } })),
    toolItem(tool("a2", { toolName: "Task", status: "completed", endedAt: 4 })),
  ];
  const cursor = [
    toolItem(tool("c1", { title: "Task: Read docs", rawInput: { _toolName: "task" } })),
    toolItem(tool("c2", { title: "Task: Fix lint" })),
  ];
  const opencode = [
    toolItem(
      tool("o1", {
        kind: "think",
        rawInput: { agent: "explore", prompt: "x", description: "Map" },
      }),
    ),
    toolItem(tool("o2", { kind: "think", rawInput: { agent: "general", prompt: "y" } })),
  ];
  const swarms = deriveSwarms(
    [user("u1", "a"), ...claude, user("u2", "b"), ...cursor, user("u3", "c"), ...opencode],
    [],
    {},
    null,
  );
  expect(swarms.map((s) => s.members.map((m) => [m.label, m.agentName]))).toEqual(
    expect.arrayContaining([
      [
        ["Find uses", "Agent"],
        ["a2", "Agent"],
      ],
      [
        ["Read docs", "Agent"],
        ["Fix lint", "Agent"],
      ],
      [
        ["Map", "explore"],
        ["o2", "general"],
      ],
    ]),
  );
});

test("a workflow call is a run that the end of the turn does not fail", () => {
  const messages: MainMessage[] = [
    {
      type: "session",
      session: {
        sessionId: "s",
        cwd: "/w",
        agent: { id: "claude-acp", name: "Claude" },
        agentVersion: "1",
        features: { resume: true, steer: true, systemPrompt: true, embeddedContext: true },
        configOptions: [],
        loadingHistory: false,
      },
    },
    { type: "userMessage", text: "go", images: [] },
    { type: "turnStarted", sessionId: "s" },
    {
      type: "update",
      update: {
        sessionUpdate: "tool_call",
        toolCallId: "wf",
        title: "Workflow",
        status: "in_progress",
        rawInput: { script: "export const meta = { name: 'probe', phases: [{ title: 'One' }] }" },
        _meta: { claudeCode: { toolName: "Workflow" } },
      },
    },
    { type: "turnEnded", sessionId: "s", stopReason: "end_turn" },
    {
      type: "update",
      update: {
        sessionUpdate: "tool_call_update",
        toolCallId: "wf",
        content: [{ type: "content", content: { type: "text", text: PROGRESS } }],
      },
    },
  ];
  const state = messages.reduce<State>((s, m, i) => reduce(s, m, 1000 * (i + 1)), initialState);
  const [swarm] = deriveSwarms(state.items, [], state.workflows, state.agent);
  expect(swarm).toMatchObject({ id: "workflow:wf", title: "probe", status: "working" });
  expect(swarm?.phases.map((p) => p.title)).toEqual(["Review", "Verify", "Report"]);
  expect(swarm?.members).toHaveLength(3);
});

test("a workflow launched in the background runs until its report ends it", () => {
  const session: MainMessage = {
    type: "session",
    session: {
      sessionId: "s",
      cwd: "/w",
      agent: { id: "claude-acp", name: "Claude" },
      agentVersion: "1",
      features: { resume: true, steer: true, systemPrompt: true, embeddedContext: true },
      configOptions: [],
      loadingHistory: false,
    },
  };
  const launched: MainMessage = {
    type: "update",
    update: {
      sessionUpdate: "tool_call",
      toolCallId: "wf",
      title: "Workflow",
      status: "completed",
      rawInput: { script: "export const meta = { name: 'count', phases: [{ title: 'Count' }] }" },
      content: [
        {
          type: "content",
          content: { type: "text", text: "Workflow launched in background. Task ID: t1" },
        },
      ],
      _meta: { claudeCode: { toolName: "Workflow" } },
    },
  };
  const report = (status: "running" | "completed", endedAt: number | null): MainMessage => ({
    type: "workflowRun",
    toolCallId: "wf",
    report: {
      status,
      name: null,
      description: null,
      phases: ["Count"],
      startedAt: 1500,
      endedAt,
      agents: [
        {
          label: "count:ui",
          phase: "Count",
          state: endedAt === null ? "working" : "done",
          startedAt: 2000,
          endedAt,
          tokens: null,
          toolCalls: null,
          activity: null,
          attempt: 1,
        },
      ],
    },
  });
  const swarmAfter = (messages: MainMessage[]) => {
    const state = messages.reduce<State>((s, m, i) => reduce(s, m, 1000 * (i + 1)), initialState);
    return deriveSwarms(state.items, [], state.workflows, state.agent)[0];
  };
  expect(swarmAfter([session, launched])).toMatchObject({ status: "working", title: "count" });
  expect(swarmAfter([session, launched, report("running", null)])).toMatchObject({
    status: "working",
    endedAt: null,
    members: [expect.objectContaining({ label: "count:ui", phase: 0, status: "working" })],
  });
  expect(
    swarmAfter([session, launched, report("running", null), report("completed", 9000)]),
  ).toMatchObject({ status: "done", startedAt: 1500, endedAt: 9000 });
});
