import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { expect, test } from "vitest";
import { approvesEverything, autoMode, modeRank, modeWithin } from "./modes";

function modes(currentValue: string, values: string[]): SessionConfigOption[] {
  return [
    {
      id: "mode",
      name: "Mode",
      category: "mode",
      type: "select",
      currentValue,
      options: values.map((value) => ({ value, name: value })),
    },
  ];
}

const claude = ["default", "acceptEdits", "plan", "auto", "bypassPermissions"];
const codex = ["read-only", "workspace-write", "agent", "agent-full-access"];
const antigravity = ["default", "auto_edit", "yolo"];
const gemini = ["default", "autoEdit", "yolo", "plan"];
const antigravity15 = ["default", "accept-edits", "auto", "plan"];

test("keeps a mode at or under the parent's", () => {
  expect(modeWithin(modes("acceptEdits", claude), modeRank("auto"))).toBeNull();
  expect(modeWithin(modes("agent", codex), modeRank("auto"))).toBeNull();
  expect(modeWithin(modes("auto_edit", antigravity), modeRank("auto"))).toBeNull();
  expect(modeWithin(modes("yolo", antigravity), modeRank("auto"))).toBeNull();
});

test("lowers a broader mode to the broadest one the parent allows", () => {
  expect(modeWithin(modes("bypassPermissions", claude), modeRank("acceptEdits"))).toEqual({
    configId: "mode",
    value: "acceptEdits",
  });
  expect(modeWithin(modes("agent", codex), modeRank("default"))).toEqual({
    configId: "mode",
    value: "read-only",
  });
  expect(modeWithin(modes("agent-full-access", codex), modeRank("auto"))).toEqual({
    configId: "mode",
    value: "agent",
  });
  expect(modeWithin(modes("yolo", antigravity), modeRank("acceptEdits"))).toEqual({
    configId: "mode",
    value: "auto_edit",
  });
  expect(modeWithin(modes("bypassPermissions", claude), modeRank("yolo"))).toEqual({
    configId: "mode",
    value: "auto",
  });
});

test("picks each agent's auto mode, falling back to yolo when there is no auto mode", () => {
  expect(autoMode(modes("default", claude))).toEqual({ configId: "mode", value: "auto" });
  expect(autoMode(modes("workspace-write", codex))).toEqual({ configId: "mode", value: "agent" });
  expect(autoMode(modes("default", antigravity))).toEqual({ configId: "mode", value: "yolo" });
  expect(autoMode(modes("default", gemini))).toEqual({ configId: "mode", value: "yolo" });
  expect(autoMode([])).toBeNull();
});

test("returns null when already in the target mode", () => {
  expect(autoMode(modes("auto", claude))).toBeNull();
  expect(autoMode(modes("yolo", antigravity))).toBeNull();
});

test("respects a subagent mode ceiling when choosing an auto mode", () => {
  expect(autoMode(modes("default", claude), modeRank("yolo"))).toEqual({
    configId: "mode",
    value: "auto",
  });
  expect(autoMode(modes("default", antigravity), modeRank("yolo"))).toEqual({
    configId: "mode",
    value: "yolo",
  });
  expect(autoMode(modes("default", antigravity), modeRank("auto"))).toEqual({
    configId: "mode",
    value: "yolo",
  });
  expect(autoMode(modes("default", antigravity), modeRank("acceptEdits"))).toEqual({
    configId: "mode",
    value: "auto_edit",
  });
  expect(autoMode(modes("default", claude), modeRank("acceptEdits"))).toEqual({
    configId: "mode",
    value: "acceptEdits",
  });
  expect(autoMode(modes("default", claude), modeRank("plan"))).toEqual({
    configId: "mode",
    value: "plan",
  });
});

test("picks Antigravity 1.5's auto mode and ranks its accept-edits with acceptEdits", () => {
  expect(autoMode(modes("default", antigravity15), modeRank("auto"))).toEqual({
    configId: "mode",
    value: "auto",
  });
  expect(autoMode(modes("default", antigravity15), modeRank("acceptEdits"))).toEqual({
    configId: "mode",
    value: "accept-edits",
  });
  expect(modeWithin(modes("auto", antigravity15), modeRank("default"))).toEqual({
    configId: "mode",
    value: "default",
  });
});

test("approves everything only for Antigravity in its auto mode", () => {
  expect(approvesEverything("antigravity-acp", "auto")).toBe(true);
  expect(approvesEverything("antigravity-acp", "default")).toBe(false);
  expect(approvesEverything("antigravity-acp", "accept-edits")).toBe(false);
  expect(approvesEverything("antigravity-acp", null)).toBe(false);
  expect(approvesEverything("claude-acp", "auto")).toBe(false);
  expect(approvesEverything("codex-acp", "auto")).toBe(false);
});
