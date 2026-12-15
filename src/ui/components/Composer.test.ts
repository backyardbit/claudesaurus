import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { expect, test } from "vitest";
import type { AgentChoice, PastSession } from "../../shared/protocol";
import { formatAge } from "../format";
import {
  matchAgents,
  matchCommands,
  matchConfigChoices,
  matchSessions,
  moveInGrid,
} from "./Composer";
import { choices, modelOptions } from "./ConfigChips";

const sessions: PastSession[] = [
  { sessionId: "aaaa-1", title: "Fix the scroll jump", updatedAt: "2026-11-23T10:00:00Z" },
  { sessionId: "bbbb-2", title: "Add a resume picker", updatedAt: "2026-11-22T10:00:00Z" },
  { sessionId: "cccc-3", title: null, updatedAt: null },
];

function ids(query: string, currentId: string | null = null) {
  return matchSessions(sessions, query, currentId).map((past) => past.sessionId);
}

test("lists every session but the open one when nothing is typed", () => {
  expect(ids("")).toEqual(["aaaa-1", "bbbb-2", "cccc-3"]);
  expect(ids("", "aaaa-1")).toEqual(["bbbb-2", "cccc-3"]);
});

test("keeps sessions whose title or id holds every typed word", () => {
  expect(ids("RESUME")).toEqual(["bbbb-2"]);
  expect(ids("the jump")).toEqual(["aaaa-1"]);
  expect(ids("cccc")).toEqual(["cccc-3"]);
  expect(ids("scroll picker")).toEqual([]);
});

test("says how long ago in the largest whole unit", () => {
  const now = Date.parse("2026-11-24T12:00:00Z");
  expect(formatAge("2026-11-24T11:59:30Z", now)).toBe("just now");
  expect(formatAge("2026-11-24T11:55:00Z", now)).toBe("5m ago");
  expect(formatAge("2026-11-24T09:00:00Z", now)).toBe("3h ago");
  expect(formatAge("2026-11-20T12:00:00Z", now)).toBe("4d ago");
  expect(formatAge("not a date", now)).toBe("");
});

test("finds agents by name, id or description", () => {
  const agents: AgentChoice[] = [
    { id: "claude-acp", name: "Claude", version: "1", description: "Anthropic's Claude Code" },
    { id: "codex-acp", name: "Codex", version: "2", description: "OpenAI's coding assistant" },
    { id: "grok-build", name: "Grok Build", version: "1", description: null },
  ];
  const names = (query: string) => matchAgents(agents, query).map((agent) => agent.id);
  expect(names("")).toEqual(["claude-acp", "codex-acp", "grok-build"]);
  expect(names("GROK")).toEqual(["grok-build"]);
  expect(names("openai")).toEqual(["codex-acp"]);
  expect(names("acp")).toEqual(["claude-acp", "codex-acp"]);
});

const modelOption: SessionConfigOption = {
  id: "model",
  name: "Model",
  category: "model",
  type: "select",
  currentValue: "sonnet",
  options: [
    { value: "opus", name: "Opus 5.5", description: "For complex work and everyday tasks" },
    { value: "sonnet", name: "Sonnet 5.5", description: "Most efficient for simpler tasks" },
    { value: "haiku", name: "Haiku 5.5", description: "Fastest for quick answers" },
    { value: "fast-preview", name: "Fast Preview", description: "Experimental low-latency" },
  ],
};

function models(query: string) {
  return matchConfigChoices(choices(modelOption), query).map((model) => model.value);
}

test("lists every model when nothing is typed", () => {
  expect(models("")).toEqual(["opus", "sonnet", "haiku", "fast-preview"]);
  expect(models("   ")).toEqual(["opus", "sonnet", "haiku", "fast-preview"]);
});

test("finds models by name, value or description, words in any order", () => {
  expect(models("SONNET")).toEqual(["sonnet"]);
  expect(models("5.5 complex")).toEqual(["opus"]);
  expect(models("answers quick")).toEqual(["haiku"]);
  expect(models("opus haiku")).toEqual([]);
});

test("ranks name and value matches ahead of description-only ones, so Enter picks them", () => {
  expect(models("fast")).toEqual(["fast-preview", "haiku"]);
  expect(models("opus")[0]).toBe("opus");
});

test("offers no /model when the agent has no model option", () => {
  const effort: SessionConfigOption = { ...modelOption, id: "effort", category: "thought_level" };
  expect(modelOptions([effort])).toEqual([]);
  expect(matchCommands([], "/model", true, null, false)).toEqual([]);
});

test("moves through the agent tiles by row and column", () => {
  expect(moveInGrid(0, "ArrowRight", 9, 3)).toBe(1);
  expect(moveInGrid(0, "ArrowLeft", 9, 3)).toBe(8);
  expect(moveInGrid(1, "ArrowDown", 9, 3)).toBe(4);
  expect(moveInGrid(7, "ArrowDown", 9, 3)).toBe(7);
  expect(moveInGrid(4, "ArrowUp", 9, 3)).toBe(1);
  expect(moveInGrid(1, "ArrowUp", 9, 3)).toBe(1);
  expect(moveInGrid(4, "ArrowDown", 5, 3)).toBe(4);
});

test("offers /resume only to an agent that can reopen sessions", () => {
  const names = (canResume: boolean) =>
    matchCommands([], "/res", canResume).map((command) => command.name);
  expect(names(true)).toContain("resume");
  expect(names(false)).not.toContain("resume");
  expect(matchCommands([], "/age", false).map((command) => command.name)).toEqual([
    "agent",
    "usage",
  ]);
});

test("offers /model only when the agent has a model to choose, and over the agent's own", () => {
  const agentModel = { name: "model", description: "The agent's own" };
  const offered = (canPickModel: boolean) =>
    matchCommands([agentModel], "/mo", true, null, canPickModel);
  expect(offered(true)).toEqual([{ name: "model", description: "Choose the model" }]);
  expect(offered(false)).toEqual([]);
});

test("offers /restart and puts it first with the version when an update is ready", () => {
  const plain = matchCommands([], "/restart", true);
  expect(plain).toHaveLength(1);
  expect(plain[0]?.name).toBe("restart");

  const withUpdate = matchCommands([], "/", true, "0.4.0");
  expect(withUpdate[0]?.name).toBe("restart");
  expect(withUpdate[0]?.description).toContain("0.4.0");
});

test("offers local /effort when supported and preserves a native command otherwise", () => {
  const native = { name: "effort", description: "Agent effort" };
  expect(matchCommands([], "/eff", true)).toEqual([]);
  expect(matchCommands([native], "/eff", true)).toEqual([native]);
  expect(matchCommands([native], "/eff", true, null, false, false, true)).toEqual([
    { name: "effort", description: "Choose the reasoning effort" },
  ]);
});

test("prefers an exact effort level over a partial name or description", () => {
  const levels = [
    { name: "Extra High", value: "xhigh", description: null },
    { name: "High", value: "high", description: null },
  ];
  expect(matchConfigChoices(levels, " HIGH ")[0]?.value).toBe("high");
  expect(matchConfigChoices(levels, "xhigh")).toEqual([levels[0]]);
  expect(matchConfigChoices(levels, "unknown")).toEqual([]);
});

test("offers the local usage dashboard even if the agent provides /usage", () => {
  expect(matchCommands([{ name: "usage", description: "remote" }], "/usage", false)).toEqual([
    { name: "usage", description: "View local token usage and estimated costs" },
  ]);
});
