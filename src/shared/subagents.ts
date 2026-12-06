import type { SubagentStatus } from "./protocol";

const LIVE: ReadonlySet<SubagentStatus> = new Set(["starting", "working", "blocked", "asking"]);

export const UPDATE_TAG = "<subagent-update>";

export const PARENT_TAG = "<parent-message>";

export const BACKGROUND_TAG = "<background-update>";

export function parentMessage(text: string) {
  return `${PARENT_TAG}\n${text}\n</parent-message>`;
}

export function isLive(subagent: { status: SubagentStatus }) {
  return LIVE.has(subagent.status);
}
