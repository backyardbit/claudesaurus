import { describe, expect, it } from "vitest";
import type { ProjectMessage, ProjectNotice } from "../shared/projects";
import { buildRows, mergeMessages } from "./rows";
import { groupThreads, threadSection, threadSummary, threadTitle } from "./threads";

const NOW = Date.parse("2026-12-11T12:00:00Z");

function message(id: string, changes: Partial<ProjectMessage> = {}): ProjectMessage {
  return {
    id,
    threadId: id,
    clientMessageId: null,
    authorAccountId: "user_1",
    sessionId: null,
    body: "Write the report",
    notice: null,
    createdAt: "2026-12-11T10:00:00Z",
    editedAt: null,
    inTimeline: true,
    inReplyToId: null,
    isThread: true,
    displayName: null,
    preview: null,
    replyCount: 0,
    lastReplyAt: null,
    threadStatus: "idle",
    resolvedAt: null,
    remindAt: null,
    startFailed: false,
    hasUnread: false,
    sessions: [],
    files: [],
    attachments: [],
    reactions: [],
    ...changes,
  };
}

const session = (bucket: string, changes: Partial<ProjectMessage["sessions"][number]> = {}) => ({
  id: "cse_1",
  title: null,
  bucket,
  currentStep: null,
  stepsCompleted: null,
  stepsTotal: null,
  ...changes,
});

const notice = (id: string, value: ProjectNotice, createdAt = "2026-12-11T10:00:00Z") =>
  message(id, { notice: value, body: "", authorAccountId: null, isThread: false, createdAt });

describe("where a thread goes on the project home", () => {
  it("puts a resolved thread under Resolved whatever its session is doing", () => {
    const thread = message("a", { resolvedAt: "2026-12-10", sessions: [session("working")] });
    expect(threadSection(thread, NOW)).toBe("done");
  });

  it("follows the session and the thread status, in the desktop app's order", () => {
    expect(threadSection(message("a", { sessions: [session("failed")] }), NOW)).toBe("needs");
    expect(threadSection(message("a", { startFailed: true }), NOW)).toBe("needs");
    expect(threadSection(message("a", { sessions: [session("working")] }), NOW)).toBe("running");
    expect(threadSection(message("a", { threadStatus: "working" }), NOW)).toBe("running");
    expect(threadSection(message("a", { threadStatus: "needs_input" }), NOW)).toBe("needs");
    expect(threadSection(message("a", { sessions: [session("blocked")] }), NOW)).toBe("needs");
    expect(threadSection(message("a", { sessions: [session("review_ready")] }), NOW)).toBe(
      "review",
    );
    expect(threadSection(message("a", { sessions: [session("completed")] }), NOW)).toBe("idle");
  });

  it("holds an open thread under Reminder set until its reminder passes", () => {
    const later = message("a", { remindAt: "2026-12-12T00:00:00Z" });
    expect(threadSection(later, NOW)).toBe("later");
    expect(threadSection({ ...later, remindAt: "2026-12-10T00:00:00Z" }, NOW)).toBe("idle");
    expect(threadSection({ ...later, resolvedAt: "2026-12-10" }, NOW)).toBe("done");
  });

  it("titles a thread by its name, then its session, then its first line", () => {
    const thread = message("a", { body: "\n**Fix** the [login](https://x.test) page\nmore" });
    expect(threadTitle(thread)).toBe("Fix the login page");
    expect(threadTitle({ ...thread, sessions: [session("idle", { title: "Login fix" })] })).toBe(
      "Login fix",
    );
    expect(threadTitle({ ...thread, displayName: "Renamed" })).toBe("Renamed");
    expect(threadTitle(message("a", { body: "" }))).toBe("Untitled thread");
    expect(threadTitle(message("a", { body: "x".repeat(200) }))).toHaveLength(80);
  });

  it("summarises a working thread by its current step", () => {
    const working = message("a", {
      sessions: [session("working", { currentStep: "Draft", stepsCompleted: 2, stepsTotal: 5 })],
    });
    expect(threadSummary(working, "running")).toBe("Step 3 of 5: Draft");
    expect(threadSummary(message("a", { preview: "All done" }), "idle")).toBe("All done");
    expect(threadSummary(message("a"), "idle")).toBe("Idle");
  });

  it("groups threads in section order, newest activity first, and searches them", () => {
    const threads = [
      message("old", { createdAt: "2026-12-01T00:00:00Z" }),
      message("new", { createdAt: "2026-12-02T00:00:00Z", body: "Ship the invoice export" }),
      message("bumped", { createdAt: "2026-11-01T00:00:00Z", lastReplyAt: "2026-12-03T00:00:00Z" }),
      message("busy", { sessions: [session("working")] }),
      message("closed", { resolvedAt: "2026-12-01" }),
      message("plain", { isThread: false }),
      message("card", { notice: { kind: "text", text: "A card’s button presses" } }),
    ];
    const groups = groupThreads(threads, NOW, "");
    expect(
      groups.map((group) => [group.heading, group.threads.map((thread) => thread.id)]),
    ).toEqual([
      ["Working", ["busy"]],
      ["Idle", ["bumped", "new", "old"]],
      ["Resolved", ["closed"]],
    ]);
    expect(groupThreads(threads, NOW, " invoice ").flatMap((group) => group.threads)).toEqual([
      threads[1],
    ]);
  });
});

describe("the rows of a conversation", () => {
  it("hides routing notices and marks the messages they routed", () => {
    const { rows } = buildRows([
      message("m1", { isThread: false }),
      notice("n1", { kind: "routed", threadId: "t1", messageIds: ["m1"] }),
      notice("n2", { kind: "hidden" }),
    ]);
    expect(rows).toEqual([
      { kind: "message", id: "m1", message: message("m1", { isThread: false }), routedTo: ["t1"] },
    ]);
  });

  it("keeps only the newest status, as the checklist", () => {
    const step = (text: string) => ({ state: "pending" as const, text });
    const { rows, checklist } = buildRows([
      notice("s1", { kind: "status", title: "Plan", steps: [step("one")] }),
      notice("s2", { kind: "status", title: "Plan", steps: [step("one"), step("two")] }, "later"),
    ]);
    expect(rows).toEqual([]);
    expect(checklist).toEqual({ title: "Plan", steps: [step("one"), step("two")], at: "later" });
  });

  it("folds consecutive activity notices into one row", () => {
    const activity = (text: string): ProjectNotice => ({
      kind: "activity",
      tool: "send_message",
      text,
      detail: null,
      threadId: null,
    });
    const { rows } = buildRows([
      notice("a1", activity("From coordinator")),
      notice("a2", activity("Updated project memory")),
      message("m1", { isThread: false }),
      notice("a3", activity("Resolved this thread")),
    ]);
    expect(rows.map((row) => (row.kind === "activity" ? row.items.length : row.kind))).toEqual([
      2,
      "message",
      1,
    ]);
  });

  it("turns decisions, cards, thread starts and errors into their own rows", () => {
    const decision = { question: "Go?", options: [], recommended: null, reason: null };
    const { rows } = buildRows([
      notice("d", { kind: "decision", decision, outcome: null }),
      notice("c", {
        kind: "card",
        text: "Card",
        blocks: [{ type: "divider" }],
        open: true,
        decisionThreadId: null,
      }),
      notice("t", { kind: "thread-started", threadId: "t1" }),
      notice("e", { kind: "error", text: "Thread couldn’t start" }),
      notice("x", { kind: "text", text: "Note" }),
    ]);
    expect(rows.map((row) => row.kind)).toEqual([
      "decision",
      "card",
      "thread-started",
      "note",
      "note",
    ]);
    expect(rows[3]).toMatchObject({ failed: true });
    expect(rows[4]).toMatchObject({ failed: false });
  });

  it("merges lists oldest first, keeping the first copy of a message", () => {
    const fetched = message("a", { body: "fetched", createdAt: "2026-12-11T10:00:02Z" });
    const arrived = message("a", { body: "arrived", createdAt: "2026-12-11T10:00:02Z" });
    const earlier = message("b", { createdAt: "2026-12-11T10:00:01Z" });
    expect(mergeMessages([fetched], [arrived, earlier])).toEqual([earlier, fetched]);
  });
});
