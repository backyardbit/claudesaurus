import type { SubagentStatus } from "./protocol";

const LIVE: ReadonlySet<SubagentStatus> = new Set(["starting", "working", "blocked"]);

export const UPDATE_TAG = "<subagent-update>";

export function isLive(subagent: { status: SubagentStatus }) {
  return LIVE.has(subagent.status);
}
