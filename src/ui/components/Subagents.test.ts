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
  };
}

test("the chat reads back the update it sends the agent", () => {
  const text = updateMessage([
    { subagent: subagent("block:a-1", 'Fix "the" tests', "done"), reply: "All green." },
    { subagent: subagent("block:b-2", "Audit", "failed"), reply: "" },
    { subagent: subagent("block:c-3", "Docs", "closed"), reply: "" },
    { subagent: subagent("block:d-4", "Tests", "blocked"), reply: "" },
  ]);
  expect(isSubagentUpdate(text)).toBe(true);
  expect(text).toContain("All green.");
  expect(updateRows(text)).toEqual([
    { title: 'Fix "the" tests', agentName: "Codex", id: "block:a-1", status: "done" },
    { title: "Audit", agentName: "Codex", id: "block:b-2", status: "failed" },
    { title: "Docs", agentName: "Codex", id: "block:c-3", status: "closed" },
    { title: "Tests", agentName: "Codex", id: "block:d-4", status: "blocked" },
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
