import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { selectChoices } from "./capabilities";

const RANKS = new Map([
  ["plan", 0],
  ["read-only", 0],
  ["default", 1],
  ["acceptEdits", 2],
  ["accept-edits", 2],
  ["auto_edit", 2],
  ["autoEdit", 2],
  ["workspace-write", 2],
  ["auto", 3],
  ["agent", 3],
  ["yolo", 3],
  ["bypassPermissions", 4],
  ["agent-full-access", 4],
  ["full-access", 4],
]);

export const modeRank = (value: string) => RANKS.get(value) ?? 1;

const ASKS_IN_AUTO = new Map([["antigravity-acp", "auto"]]);

export const approvesEverything = (agentId: string, mode: string | null) =>
  mode !== null && ASKS_IN_AUTO.get(agentId) === mode;

export function modeOption(options: SessionConfigOption[]) {
  const option = options.find((c) => c.category === "mode");
  return option?.type === "select" ? option : null;
}

const byRank = (choices: ReturnType<typeof selectChoices>, highest: boolean) =>
  choices.reduce((best, c) => (modeRank(c.value) > modeRank(best.value) === highest ? c : best));

export function autoMode(options: SessionConfigOption[], ceiling: number | null = null) {
  const option = modeOption(options);
  if (!option) return null;
  const choices = selectChoices(option);
  const allowed = ceiling === null ? choices : choices.filter((c) => modeRank(c.value) <= ceiling);
  const pick =
    allowed.find((c) => modeRank(c.value) === 3) ??
    allowed.find((c) => modeRank(c.value) === 4) ??
    (ceiling === null || allowed.length === 0 ? null : byRank(allowed, true));
  return pick && pick.value !== option.currentValue
    ? { configId: option.id, value: pick.value }
    : null;
}

export function modeWithin(options: SessionConfigOption[], ceiling: number) {
  const option = modeOption(options);
  if (!option || modeRank(option.currentValue) <= ceiling) return null;
  const choices = selectChoices(option);
  if (choices.length === 0) return null;
  const allowed = choices.filter((c) => modeRank(c.value) <= ceiling);
  const pick = allowed.length ? byRank(allowed, true) : byRank(choices, false);
  return { configId: option.id, value: pick.value };
}
