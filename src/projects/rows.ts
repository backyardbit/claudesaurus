import type {
  ProjectCardBlock,
  ProjectDecision,
  ProjectMessage,
  ProjectStep,
} from "../shared/projects";

export type ActivityItem = {
  tool: string | null;
  text: string;
  detail: string | null;
  threadId: string | null;
};
export type Checklist = { title: string; steps: ProjectStep[]; at: string };

export type Row =
  | { kind: "message"; id: string; message: ProjectMessage; routedTo: string[] }
  | { kind: "activity"; id: string; at: string; items: ActivityItem[] }
  | { kind: "thread-started"; id: string; at: string; threadId: string | null }
  | {
      kind: "decision";
      id: string;
      at: string;
      threadId: string;
      decision: ProjectDecision;
      outcome: string | null;
    }
  | {
      kind: "card";
      id: string;
      at: string;
      text: string;
      blocks: ProjectCardBlock[];
      open: boolean;
      decisionThreadId: string | null;
    }
  | { kind: "note"; id: string; at: string; text: string; failed: boolean };

export type Conversation = { rows: Row[]; checklist: Checklist | null };

export function buildRows(oldestFirst: ProjectMessage[]): Conversation {
  const routed = new Map<string, string[]>();
  for (const { notice } of oldestFirst) {
    if (notice?.kind !== "routed" || notice.threadId === null) continue;
    for (const messageId of notice.messageIds) {
      routed.set(messageId, [...(routed.get(messageId) ?? []), notice.threadId]);
    }
  }

  const rows: Row[] = [];
  let checklist: Checklist | null = null;
  for (const message of oldestFirst) {
    const { notice, id, createdAt: at } = message;
    if (notice === null) {
      rows.push({ kind: "message", id, message, routedTo: routed.get(id) ?? [] });
    } else if (notice.kind === "status") {
      checklist = { title: notice.title, steps: notice.steps, at };
    } else if (notice.kind === "activity") {
      const item = {
        tool: notice.tool,
        text: notice.text,
        detail: notice.detail,
        threadId: notice.threadId,
      };
      const last = rows.at(-1);
      if (last?.kind === "activity") last.items.push(item);
      else rows.push({ kind: "activity", id, at, items: [item] });
    } else if (notice.kind === "thread-started") {
      rows.push({ kind: "thread-started", id, at, threadId: notice.threadId });
    } else if (notice.kind === "decision") {
      rows.push({
        kind: "decision",
        id,
        at,
        threadId: message.threadId,
        decision: notice.decision,
        outcome: notice.outcome,
      });
    } else if (notice.kind === "card") {
      rows.push({
        kind: "card",
        id,
        at,
        text: notice.text,
        blocks: notice.blocks,
        open: notice.open,
        decisionThreadId: notice.decisionThreadId,
      });
    } else if (notice.kind === "error" || notice.kind === "text") {
      rows.push({ kind: "note", id, at, text: notice.text, failed: notice.kind === "error" });
    }
  }
  return { rows, checklist };
}

export function mergeMessages(...lists: ProjectMessage[][]): ProjectMessage[] {
  const byId = new Map<string, ProjectMessage>();
  for (const list of lists) {
    for (const message of list) if (!byId.has(message.id)) byId.set(message.id, message);
  }
  return [...byId.values()].sort((a, b) => a.createdAt.localeCompare(b.createdAt));
}
