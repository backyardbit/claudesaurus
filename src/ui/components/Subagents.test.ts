import { expect, test } from "vitest";
import { type Subagent, updateMessage } from "../../main/subagents";
import { ToolOutputSchema } from "../../shared/meta";
import { isMessageCall, isSpawnCall } from "../spawnCalls";
import type { ToolState } from "../store";
import { isSubagentUpdate, updateRows } from "./Subagents";

function subagent(id: string, title: string, status: Subagent["status"]): Subagent {
  return {
    id,
    agentId: "codex-acp",
    agentName: "Codex",
    title,
    status,
    activity: status === "failed" ? "Codex stopped" : null,
    startedAt: 0,
    endedAt: 1,
    resultFile: "/nowhere",
    seenWork: true,
    worktree: null,
    question: null,
    pane: null,
    cwd: null,
    host: null,
    link: null,
  };
}

test("the chat reads back the update it sends the agent", () => {
  const text = updateMessage([
    { subagent: subagent("block:a-1", 'Fix "the" tests', "done"), reply: "All green." },
    { subagent: subagent("block:b-2", "Audit", "failed"), reply: "" },
    { subagent: subagent("block:c-3", "Docs", "closed"), reply: "" },
    { subagent: subagent("block:d-4", "Tests", "blocked"), reply: "" },
    {
      subagent: { ...subagent("block:f-6", "Neon worker", "asking"), question: "Tabs or spaces?" },
      reply: "",
    },
  ]);
  expect(isSubagentUpdate(text)).toBe(true);
  expect(text).toContain("All green.");
  const row = (title: string, agentName: string, id: string) => ({
    title,
    agentName,
    id,
  });
  expect(updateRows(text)).toEqual([
    { ...row('Fix "the" tests', "Codex", "block:a-1"), status: "done", question: null },
    { ...row("Audit", "Codex", "block:b-2"), status: "failed", question: null },
    { ...row("Docs", "Codex", "block:c-3"), status: "closed", question: null },
    { ...row("Tests", "Codex", "block:d-4"), status: "blocked", question: null },
    {
      ...row("Neon worker", "Codex", "block:f-6"),
      status: "asking",
      question: "Tabs or spaces?",
    },
  ]);
});

test("knows the spawn and message calls by every agent's name and MCP wrapper", () => {
  const makeTool = (
    title: string,
    toolName: string | null = null,
    rawInput?: Record<string, string | Record<string, string>>,
  ): ToolState => ({
    toolCallId: "1",
    title,
    toolName,
    kind: "other",
    status: "completed",
    content: [],
    locations: [],
    rawInput,
    input: {},
    output: null,
    response: null,
    startedAt: 0,
    endedAt: null,
    timed: false,
    children: [],
  });
  expect(isSpawnCall(makeTool("", "mcp__claudesaurus__spawn_subagent"))).toBe(true);
  expect(isSpawnCall(makeTool("mcp.claudesaurus.spawn_subagent"))).toBe(true);
  expect(isSpawnCall(makeTool("claudesaurus_spawn_subagent"))).toBe(true);
  expect(isSpawnCall(makeTool("claudesaurus/spawn_subagent"))).toBe(true);
  expect(
    isSpawnCall(
      makeTool("call_mcp_tool", "call_mcp_tool", {
        ServerName: "claudesaurus",
        ToolName: "spawn_subagent",
        Arguments: { title: "Review", agent: "claude" },
      }),
    ),
  ).toBe(true);
  expect(
    isMessageCall(
      makeTool("call_mcp_tool", "call_mcp_tool", {
        serverName: "claudesaurus",
        toolName: "message_subagent",
        arguments: { id: "block:1", text: "hi" },
      }),
    ),
  ).toBe(true);
  expect(isSpawnCall(makeTool("Bash", "Bash"))).toBe(false);
});

test("ToolOutputSchema unwraps direct MCP content and result/output objects", () => {
  expect(
    ToolOutputSchema.parse({
      content: [{ type: "text", text: "Started subagent block:abc-123" }],
    }),
  ).toBe("Started subagent block:abc-123");
  expect(ToolOutputSchema.parse({ result: "Started subagent block:def-456" })).toBe(
    "Started subagent block:def-456",
  );
  expect(ToolOutputSchema.parse({ output: "Started subagent block:ghi-789" })).toBe(
    "Started subagent block:ghi-789",
  );
});
