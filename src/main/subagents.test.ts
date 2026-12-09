import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { expect, test, vi } from "vitest";
import { isLive } from "../shared/subagents";
import {
  applyPaneClosed,
  applyPaneStatus,
  loadSubagents,
  pickStatusRecord,
  type Subagent,
  sessionName,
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

test("the subagents' Rex tab is named after the chat that started them", () => {
  expect(sessionName("Fix the flaky login test", "/w/app")).toBe(
    "Subagents · Fix the flaky login test",
  );
  expect(sessionName(null, "/w/app")).toBe("Subagents · app");
  expect(sessionName("  ", "/w/app")).toBe("Subagents · app");
  const long = sessionName("Move every subagent of a session into a tab named after it", "/w");
  expect(long).toBe("Subagents · Move every subagent of a session into a…");
});

test("a saved list drops the commands that watch_command used to run", () => {
  const state = fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-state-"));
  vi.stubEnv("XDG_STATE_HOME", state);
  const folder = path.join(state, "claudesaurus", "subagents");
  fs.mkdirSync(folder, { recursive: true });
  const command = { ...started, id: "block:2", kind: "command", agentId: "shell" };
  fs.writeFileSync(path.join(folder, "s1.json"), JSON.stringify([started, command]));
  expect(loadSubagents("s1")).toEqual([started]);
  vi.unstubAllEnvs();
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

test("done finishes a starting subagent even if the working event was missed", () => {
  expect(replay([["done", "Finished"]])).toMatchObject({
    status: "done",
    seenWork: true,
    endedAt: 1,
  });
});

test("pickStatusRecord prefers the matching agent app record or the latest updated_at", () => {
  expect(
    pickStatusRecord(
      [
        { app: "shell", state: "idle", updated_at: "2026-12-09T10:00:10Z" },
        { app: "claude-code", state: "working", msg: "Read", updated_at: "2026-12-09T10:00:05Z" },
      ],
      "claude-acp",
    ),
  ).toMatchObject({ app: "claude-code", state: "working", msg: "Read" });

  expect(
    pickStatusRecord(
      [
        { app: "other", state: "idle", updated_at: "2026-12-09T10:00:10Z" },
        { app: "newer", state: "done", msg: null, updated_at: "2026-12-09T10:00:25Z" },
      ],
      "codex-acp",
    ),
  ).toMatchObject({ app: "newer", state: "done" });
});
