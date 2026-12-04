import { expect, test } from "vitest";
import { isLive } from "../shared/subagents";
import {
  applyExit,
  applyPaneClosed,
  applyPaneStatus,
  type Subagent,
  updateMessage,
} from "./subagents";

const started: Subagent = {
  id: "block:1",
  agentId: "codex-acp",
  agentName: "Codex",
  title: "Fix the tests",
  status: "starting",
  activity: null,
  startedAt: 0,
  endedAt: null,
  resultFile: "/tmp/reply.md",
  seenWork: false,
  worktree: null,
  kind: "agent",
  question: null,
  pane: null,
  cwd: null,
};

function replay(steps: [string, string | null][]) {
  return steps.reduce(
    (subagent, [state, message], index) => applyPaneStatus(subagent, state, message, index + 1),
    started,
  );
}

test("an idle pane before the first turn is still starting", () => {
  expect(replay([["idle", null]]).status).toBe("starting");
});

test("a turn that ends finishes the subagent, whether the pane was focused or not", () => {
  expect(
    replay([
      ["working", "Bash"],
      ["idle", null],
    ]),
  ).toMatchObject({ status: "done", endedAt: 2 });
  expect(
    replay([
      ["working", "Bash"],
      ["done", "Title"],
    ]),
  ).toMatchObject({ status: "done" });
});

test("a permission prompt keeps it live and shows what it asks", () => {
  const blocked = replay([
    ["working", "Read"],
    ["blocked", "Run pnpm test"],
  ]);
  expect(blocked).toMatchObject({ status: "blocked", activity: "Run pnpm test" });
  expect(isLive(blocked)).toBe(true);
});

test("another turn in the pane makes it live again", () => {
  const again = replay([
    ["working", null],
    ["idle", null],
    ["working", "Edit"],
  ]);
  expect(again).toMatchObject({ status: "working", endedAt: null });
});

test("an error fails it", () => {
  expect(replay([["error", "Codex stopped"]])).toMatchObject({ status: "failed" });
});

test("closing the pane ends a live subagent but keeps a finished one", () => {
  expect(applyPaneClosed(replay([["working", null]]), 9)).toMatchObject({ status: "closed" });
  const done = replay([
    ["working", null],
    ["idle", null],
  ]);
  expect(applyPaneClosed(done, 9)).toBe(done);
});

test("a cancelled subagent stays stopped when its pane goes idle, and lives again if worked on", () => {
  const cancelled: Subagent = { ...replay([["working", null]]), status: "cancelled", endedAt: 3 };
  expect(applyPaneStatus(cancelled, "idle", null, 4)).toBe(cancelled);
  expect(applyPaneStatus(cancelled, "working", "Edit", 5)).toMatchObject({ status: "working" });
});

test("the update says who waits on a prompt, and where a worktree subagent's changes are", () => {
  const blocked = replay([
    ["working", null],
    ["blocked", "Run pnpm test"],
  ]);
  const done = {
    ...replay([
      ["working", null],
      ["idle", null],
    ]),
    worktree: { path: "/w/repo-fix-1a2b", branch: "claudesaurus/fix-1a2b" },
  };
  const text = updateMessage([
    { subagent: blocked, reply: "" },
    { subagent: done, reply: "Fixed." },
  ]);
  expect(text).toContain("is waiting on a permission prompt. It asks: Run pnpm test.");
  expect(text).toContain("on branch claudesaurus/fix-1a2b");
  expect(text).toContain("Fixed.");
});

test("a watched command ends with its exit code, and the update carries its output", () => {
  const command: Subagent = {
    ...started,
    kind: "command",
    agentName: "Shell",
    title: "CI for #39",
    status: "working",
    seenWork: true,
  };
  expect(applyExit(command, 0, "All checks passed", 5)).toMatchObject({
    status: "done",
    activity: "All checks passed",
  });
  const failed = applyExit(command, 1, "build failed", 5);
  expect(failed).toMatchObject({ status: "failed", activity: "exit code 1" });
  expect(applyExit(failed, 0, null, 6)).toBe(failed);
  expect(updateMessage([{ subagent: failed, reply: "X build" }])).toContain(
    'Command "CI for #39" (Shell, block:1) failed (exit code 1). The end of its output:\n\nX build',
  );
});

test("a subagent that asked and then went idle is asking, not done, until it gets an answer", () => {
  const working = replay([["working", null]]);
  const asked: Subagent = { ...working, question: "Which file?", status: "asking" };
  expect(applyPaneStatus(asked, "idle", null, 9)).toMatchObject({
    status: "asking",
    endedAt: null,
  });
  expect(isLive(applyPaneStatus(asked, "idle", null, 9))).toBe(true);
  const answered: Subagent = { ...asked, question: null, status: "working" };
  expect(applyPaneStatus(answered, "idle", null, 10)).toMatchObject({ status: "done" });
  expect(updateMessage([{ subagent: asked, reply: "" }])).toContain(
    'Subagent "Fix the tests" (Codex, block:1) asks:\n\nWhich file?',
  );
});
