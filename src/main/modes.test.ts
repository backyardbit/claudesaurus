import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { expect, test } from "vitest";
import { modeRank, modeWithin } from "./modes";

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

test("keeps a mode at or under the parent's", () => {
  expect(modeWithin(modes("acceptEdits", claude), modeRank("auto"))).toBeNull();
  expect(modeWithin(modes("agent", codex), modeRank("auto"))).toBeNull();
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
});
