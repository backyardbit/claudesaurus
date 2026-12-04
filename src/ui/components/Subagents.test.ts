import { expect, test } from "vitest";
import { type Subagent, updateMessage } from "../../main/subagents";
import type { ToolState } from "../store";
import { isSpawnCall, isSubagentUpdate, updateRows } from "./Subagents";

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
    kind: "agent",
    question: null,
    pane: null,
    cwd: null,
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
    {
      subagent: {
        ...subagent("block:e-5", "CI for #39", "done"),
        kind: "command",
        agentName: "Shell",
      },
      reply: "All checks were successful",
    },
  ]);
  expect(isSubagentUpdate(text)).toBe(true);
  expect(text).toContain("All green.");
  const row = (kind: "agent" | "command", title: string, agentName: string, id: string) => ({
    kind,
    title,
    agentName,
    id,
  });
  expect(updateRows(text)).toEqual([
    { ...row("agent", 'Fix "the" tests', "Codex", "block:a-1"), status: "done", question: null },
    { ...row("agent", "Audit", "Codex", "block:b-2"), status: "failed", question: null },
    { ...row("agent", "Docs", "Codex", "block:c-3"), status: "closed", question: null },
    { ...row("agent", "Tests", "Codex", "block:d-4"), status: "blocked", question: null },
    {
      ...row("agent", "Neon worker", "Codex", "block:f-6"),
      status: "asking",
      question: "Tabs or spaces?",
    },
    { ...row("command", "CI for #39", "Shell", "block:e-5"), status: "done", question: null },
  ]);
});

test("knows the spawn call by every agent's name for it", () => {
  const titled = (title: string, toolName: string | null = null) => {
    const tool: ToolState = {
      toolCallId: "1",
      title,
      toolName,
      kind: "other",
      status: "completed",
      content: [],
      locations: [],
      rawInput: undefined,
      input: {},
      output: null,
      response: null,
      startedAt: 0,
      endedAt: null,
      timed: false,
      children: [],
    };
    return isSpawnCall(tool);
  };
  expect(titled("", "mcp__claudesaurus__spawn_subagent")).toBe(true);
  expect(titled("mcp.claudesaurus.spawn_subagent")).toBe(true);
  expect(titled("claudesaurus_spawn_subagent")).toBe(true);
  expect(titled("Bash", "Bash")).toBe(false);
});
