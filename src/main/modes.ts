import type { SessionConfigOption } from "@agentclientprotocol/sdk";
import { selectChoices } from "./capabilities";

const RANKS = new Map([
  ["plan", 0],
  ["read-only", 0],
  ["default", 1],
  ["acceptEdits", 2],
  ["workspace-write", 2],
  ["auto", 3],
  ["agent", 3],
  ["bypassPermissions", 4],
  ["agent-full-access", 4],
  ["full-access", 4],
]);

const UNKNOWN_RANK = 1;

export function modeRank(value: string) {
  return RANKS.get(value) ?? UNKNOWN_RANK;
}

export function modeOption(options: SessionConfigOption[]) {
  const option = options.find((candidate) => candidate.category === "mode");
  return option?.type === "select" ? option : null;
}

export function modeWithin(options: SessionConfigOption[], ceiling: number) {
  const option = modeOption(options);
  if (!option || modeRank(option.currentValue) <= ceiling) return null;
  const choices = selectChoices(option);
  const allowed = choices.filter((choice) => modeRank(choice.value) <= ceiling);
  const pick = allowed.length
    ? allowed.reduce((best, choice) =>
        modeRank(choice.value) > modeRank(best.value) ? choice : best,
      )
    : choices.reduce((lowest, choice) =>
        modeRank(choice.value) < modeRank(lowest.value) ? choice : lowest,
      );
  return pick ? { configId: option.id, value: pick.value } : null;
}
