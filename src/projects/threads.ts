import type { ProjectMessage } from "../shared/projects";

export type ThreadSectionId = "review" | "needs" | "running" | "idle" | "later" | "done";

export const THREAD_SECTIONS = [
  { id: "review", heading: "Ready for review", firstRows: 5 },
  { id: "needs", heading: "Waiting on you", firstRows: 5 },
  { id: "running", heading: "Working", firstRows: 5 },
  { id: "idle", heading: "Idle", firstRows: 5 },
  { id: "later", heading: "Reminder set", firstRows: 5 },
  { id: "done", heading: "Resolved", firstRows: 20 },
] as const satisfies readonly { id: ThreadSectionId; heading: string; firstRows: number }[];

export const MORE_ROWS = 20;

export const STATUS_WORDS = {
  review: "Ready for review",
  needs: "Needs attention",
  running: "Working",
  idle: "Idle",
  later: "Reminder set",
  done: "Resolved",
} as const satisfies Record<ThreadSectionId, string>;

export function threadSection(thread: ProjectMessage, now: number): ThreadSectionId {
  if (thread.resolvedAt !== null) return "done";
  const buckets = thread.sessions.map((session) => session.bucket);
  const primary = buckets[0] ?? null;
  const unresolved = (): ThreadSectionId => {
    if (primary === "failed" || (buckets.length === 0 && thread.startFailed)) return "needs";
    if (buckets.includes("working") || thread.threadStatus === "working") return "running";
    if (
      thread.threadStatus === "needs_input" ||
      thread.threadStatus === "failed" ||
      buckets.includes("blocked")
    ) {
      return "needs";
    }
    if (thread.threadStatus === "resolved" || thread.threadStatus === "archived") return "done";
    return primary === "review_ready" ? "review" : "idle";
  };
  const section = unresolved();
  if (section !== "done" && thread.remindAt !== null && Date.parse(thread.remindAt) > now) {
    return "later";
  }
  return section;
}

const plainLine = (body: string) =>
  (body.split("\n").find((line) => line.trim()) ?? "")
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/[*_`~#>]+/g, "")
    .replace(/\s+/g, " ")
    .trim();

export function threadTitle(thread: ProjectMessage): string {
  const fromBody = plainLine(thread.body);
  const title =
    thread.displayName ||
    thread.sessions[0]?.title ||
    (fromBody.length > 80 ? `${fromBody.slice(0, 79)}…` : fromBody);
  return title || "Untitled thread";
}

export const threadActivityAt = (thread: ProjectMessage) =>
  Math.max(Date.parse(thread.createdAt) || 0, Date.parse(thread.lastReplyAt ?? "") || 0);

export function threadSummary(thread: ProjectMessage, section: ThreadSectionId): string {
  const session = thread.sessions[0];
  if (section === "running" && session?.currentStep) {
    return session.stepsCompleted !== null && session.stepsTotal !== null
      ? `Step ${Math.min(session.stepsCompleted + 1, session.stepsTotal)} of ${session.stepsTotal}: ${session.currentStep}`
      : session.currentStep;
  }
  return thread.preview ?? STATUS_WORDS[section];
}

export type ThreadGroup = {
  id: ThreadSectionId;
  heading: string;
  firstRows: number;
  threads: ProjectMessage[];
};

export function groupThreads(threads: ProjectMessage[], now: number, query: string): ThreadGroup[] {
  const wanted = query.trim().toLowerCase();
  const matching = threads.filter(
    (thread) =>
      thread.isThread &&
      thread.notice === null &&
      (wanted === "" ||
        threadTitle(thread).toLowerCase().includes(wanted) ||
        thread.body.toLowerCase().includes(wanted)),
  );
  const newestFirst = [...matching].sort((a, b) => threadActivityAt(b) - threadActivityAt(a));
  return THREAD_SECTIONS.map((section) => ({
    ...section,
    threads: newestFirst.filter((thread) => threadSection(thread, now) === section.id),
  })).filter((group) => group.threads.length > 0);
}
