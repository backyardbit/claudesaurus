import { execFile, execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { promisify } from "node:util";
import { afterEach, expect, test, vi } from "vitest";
import { isLive } from "../shared/subagents";
import {
  applyPaneClosed,
  applyPaneStatus,
  blockExists,
  claimWorktree,
  folderOnHost,
  loadSubagents,
  occupy,
  paneFile,
  pickStatusRecord,
  reclaimWorktree,
  release,
  type Subagent,
  sessionName,
  takeWorktree,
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
  host: null,
  link: null,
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

test("another machine finds the chat's folder by its path under the home folder", () => {
  expect(folderOnHost("/Users/me/workspace/app", "/Users/me")).toBe("workspace/app");
  expect(folderOnHost("/Users/me", "/Users/me")).toBe(".");
  expect(folderOnHost("/opt/app", "/Users/me")).toBe("/opt/app");
  expect(folderOnHost("/Users/meadow/app", "/Users/me")).toBe("/Users/meadow/app");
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

const scratches: string[] = [];

afterEach(() => {
  vi.unstubAllEnvs();
  for (const folder of scratches.splice(0)) fs.rmSync(folder, { recursive: true, force: true });
});

const git = (cwd: string, ...args: string[]) =>
  execFileSync("git", ["-C", cwd, ...args], { encoding: "utf8" }).trim();

function commit(cwd: string, file: string, text = "") {
  fs.writeFileSync(path.join(cwd, file), text);
  git(cwd, "add", file);
  const quiet = ["-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"];
  git(cwd, ...quiet, "commit", "-q", "-m", file);
}

function scratch() {
  const base = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "claudesaurus-pool-")));
  scratches.push(base);
  vi.stubEnv("XDG_STATE_HOME", path.join(base, "state"));
  return base;
}

function repository(parent = scratch()) {
  const repo = path.join(parent, "app");
  fs.mkdirSync(repo, { recursive: true });
  git(repo, "init", "-q");
  commit(repo, ".gitignore", "node_modules/\n");
  return repo;
}

const open = async () => true;
const closed = async () => false;

async function finished(repo: string, title: string, pane: string) {
  const taken = await takeWorktree(repo, title, open);
  fs.writeFileSync(paneFile(taken.worktree.path), pane);
  return taken.worktree;
}

test("a worktree subagent reuses a free worktree on a new branch, with its ignored files", async () => {
  const repo = repository();
  const first = await finished(repo, "Fix the tests", "block:1");
  fs.mkdirSync(path.join(first.path, "node_modules"));
  fs.writeFileSync(path.join(first.path, "node_modules", "kept"), "");
  commit(first.path, "work");

  const second = await takeWorktree(repo, "Write the docs", closed);
  expect(second.worktree.path).toBe(first.path);
  expect(second.cwd).toBe(first.path);
  expect(git(first.path, "branch", "--show-current")).toBe(second.worktree.branch);
  expect(git(first.path, "rev-parse", "HEAD")).toBe(git(repo, "rev-parse", "HEAD"));
  expect(fs.existsSync(path.join(first.path, "node_modules", "kept"))).toBe(true);
  expect(fs.existsSync(path.join(first.path, "work"))).toBe(false);
  expect(git(repo, "log", "-1", "--format=%s", first.branch)).toBe("work");

  fs.writeFileSync(paneFile(first.path), "block:2");
  await takeWorktree(repo, "Third", closed);
  expect(git(repo, "branch", "--list", second.worktree.branch)).toBe("");
  expect(git(repo, "branch", "--list", first.branch)).not.toBe("");
});

test("a worktree is not reused while its pane is open, it holds uncommitted work, or nothing says who had it", async () => {
  const repo = repository();
  const live = await finished(repo, "Live", "block:1");
  const starting = await takeWorktree(repo, "Starting", open);
  expect(starting.worktree.path).not.toBe(live.path);

  fs.writeFileSync(path.join(live.path, "draft"), "unsaved");
  const third = await takeWorktree(repo, "Third", closed);
  expect([live.path, starting.worktree.path]).not.toContain(third.worktree.path);
  expect(fs.readFileSync(path.join(live.path, "draft"), "utf8")).toBe("unsaved");
  expect(git(live.path, "branch", "--show-current")).toBe(live.branch);

  fs.rmSync(paneFile(third.worktree.path));
  const fourth = await takeWorktree(repo, "Fourth", closed);
  expect(fs.existsSync(third.worktree.path)).toBe(true);
  expect(fourth.worktree.path).not.toBe(third.worktree.path);
});

test("two subagents spawned at once get different worktrees", async () => {
  const repo = repository();
  const free = await finished(repo, "Done", "block:1");
  const [a, b] = await Promise.all([
    takeWorktree(repo, "One", closed),
    takeWorktree(repo, "Two", closed),
  ]);
  expect(a.worktree.path).not.toBe(b.worktree.path);
  expect([a.worktree.path, b.worktree.path]).toContain(free.path);
  expect(git(a.worktree.path, "branch", "--show-current")).toBe(a.worktree.branch);
  expect(git(b.worktree.path, "branch", "--show-current")).toBe(b.worktree.branch);
});

test("a spawn copes with a folder deleted by hand, a detached HEAD and another repository of the same name", async () => {
  const base = scratch();
  const repo = repository(path.join(base, "one"));
  const other = repository(path.join(base, "two"));
  const theirs = await finished(other, "Theirs", "block:1");
  const gone = await finished(repo, "Gone", "block:2");
  fs.rmSync(gone.path, { recursive: true });
  commit(repo, "more");
  git(repo, "checkout", "-q", "--detach");

  const taken = await takeWorktree(repo, "Next", closed);
  expect([theirs.path, gone.path]).not.toContain(taken.worktree.path);
  expect(git(taken.worktree.path, "rev-parse", "HEAD")).toBe(git(repo, "rev-parse", "HEAD"));
  expect(git(repo, "worktree", "list")).not.toContain(gone.path);
  expect(git(theirs.path, "branch", "--show-current")).toBe(theirs.branch);
});

test("a spawn keeps two free worktrees to spare and removes the rest", async () => {
  const repo = repository();
  const first = await finished(repo, "Task", "block:1");
  const second = await finished(repo, "Task", "block:2");
  const third = await finished(repo, "Task", "block:3");
  const unsaved = await finished(repo, "Task", "block:4");
  fs.writeFileSync(path.join(unsaved.path, "draft"), "unsaved");
  const left = (worktrees: { path: string }[]) =>
    worktrees.filter((worktree) => fs.existsSync(worktree.path)).length;

  const taken = await takeWorktree(repo, "Next", closed);
  expect([first.path, second.path, third.path]).toContain(taken.worktree.path);
  expect(left([first, second, third, unsaved])).toBe(4);

  const fifth = await finished(repo, "Task", "block:5");
  fs.writeFileSync(paneFile(taken.worktree.path), "block:6");
  const last = await takeWorktree(repo, "Last", closed);
  expect(left([first, second, third, fifth])).toBe(3);
  expect(fs.existsSync(unsaved.path)).toBe(true);
  expect(fs.existsSync(last.worktree.path)).toBe(true);
  expect(git(repo, "worktree", "list").split("\n")).toHaveLength(5);
});

test("a reopened subagent gets its worktree back on its branch, unless another has it", async () => {
  const repo = repository();
  const first = await finished(repo, "Fix the tests", "block:1");
  commit(first.path, "work");
  const subagent = { ...started, worktree: first };
  const second = await takeWorktree(repo, "Write the docs", closed);
  expect(second.worktree.path).toBe(first.path);

  fs.writeFileSync(paneFile(first.path), "block:2");
  await expect(reclaimWorktree(repo, subagent, open)).rejects.toThrow(
    `Its commits are on branch ${first.branch}`,
  );
  expect(git(first.path, "branch", "--show-current")).toBe(second.worktree.branch);

  await reclaimWorktree(repo, subagent, closed);
  expect(git(first.path, "branch", "--show-current")).toBe(first.branch);
  expect(fs.existsSync(path.join(first.path, "work"))).toBe(true);

  git(first.path, "checkout", "-q", "-b", "own-branch");
  fs.writeFileSync(paneFile(first.path), "block:1");
  await reclaimWorktree(repo, subagent, open);
  expect(git(first.path, "branch", "--show-current")).toBe("own-branch");

  fs.rmSync(first.path, { recursive: true });
  await reclaimWorktree(repo, subagent, closed);
  expect(git(first.path, "branch", "--show-current")).toBe(first.branch);
  expect(fs.existsSync(path.join(first.path, "work"))).toBe(true);
});

const failing = (code: number, message: string) => () =>
  promisify(execFile)("sh", ["-c", `echo '${message}' >&2; exit ${code}`]);

test("a pane counts as gone only when Rex says its block is not found", async () => {
  const missing = failing(3, 'Error: block target "block:1" not found');
  const unreachable = failing(4, "Error: no Rex server is running at /tmp/rex.sock.");
  expect(await blockExists("block:1", missing)).toBe(false);
  expect(await blockExists("block:1", unreachable)).toBe(true);

  const repo = repository();
  const first = await finished(repo, "Fix the tests", "block:1");
  const spares = [
    await finished(repo, "Spare", "block:2"),
    await finished(repo, "Spare", "block:3"),
    await finished(repo, "Spare", "block:4"),
  ];
  const rexDown = (pane: string) => blockExists(pane, unreachable);
  const taken = await takeWorktree(repo, "Next", rexDown);
  expect([first, ...spares].map((worktree) => worktree.path)).not.toContain(taken.worktree.path);
  expect([first, ...spares].every((worktree) => fs.existsSync(worktree.path))).toBe(true);
  expect(git(first.path, "branch", "--show-current")).toBe(first.branch);

  const second = await takeWorktree(repo, "Write the docs", closed);
  fs.writeFileSync(paneFile(second.worktree.path), "block:5");
  const subagent = { ...started, worktree: second.worktree, pane: "block:9" };
  git(second.worktree.path, "checkout", "-q", "-b", "someone-else");
  await expect(reclaimWorktree(repo, subagent, rexDown)).rejects.toThrow("cannot be reopened now");
  expect(git(second.worktree.path, "branch", "--show-current")).toBe("someone-else");
});

test("a pull request checkout is detached in the pool, held by every chat in it, and freed when they close", async () => {
  const repo = repository();
  const checkout = await claimWorktree(repo, "pr-7-abcd", null, closed);
  expect(path.dirname(checkout)).toBe(
    fs.realpathSync(path.join(process.env.XDG_STATE_HOME ?? "", "claudesaurus", "worktrees")),
  );
  expect(git(checkout, "branch", "--show-current")).toBe("");
  expect(git(checkout, "rev-parse", "HEAD")).toBe(git(repo, "rev-parse", "HEAD"));
  occupy(checkout, "block:1");
  occupy(checkout, "block:2");

  const second = await takeWorktree(repo, "Task", async (pane) => pane === "block:2");
  expect(second.worktree.path).not.toBe(checkout);

  fs.writeFileSync(paneFile(second.worktree.path), "block:3");
  const third = await takeWorktree(repo, "Task", async (pane) => pane === "block:3");
  expect(third.worktree.path).toBe(checkout);
  expect(git(checkout, "branch", "--show-current")).toBe(third.worktree.branch);
});

test("a detached worktree is not reused while its commit is on no branch, and a released claim is", async () => {
  const repo = repository();
  const checkout = await claimWorktree(repo, "pr-8-abcd", null, closed);
  occupy(checkout, "block:1");
  commit(checkout, "fix");
  const lost = git(checkout, "rev-parse", "HEAD");
  const other = await claimWorktree(repo, "pr-9-abcd", null, closed);
  expect(other).not.toBe(checkout);
  expect(git(checkout, "rev-parse", "HEAD")).toBe(lost);

  release(other);
  expect(await claimWorktree(repo, "pr-10-abcd", null, closed)).toBe(other);
});

test("a treehouse slot inside the pool folder is never reused or removed", async () => {
  const repo = repository();
  const pool = path.join(process.env.XDG_STATE_HOME ?? "", "claudesaurus", "worktrees");
  const slot = path.join(pool, ".treehouse", "app-1a2b3c", "1", "app");
  fs.mkdirSync(path.dirname(slot), { recursive: true });
  git(repo, "worktree", "add", "-q", "-b", "slot-work", slot);
  fs.writeFileSync(paneFile(slot), "block:1");
  for (let spawn = 0; spawn < 5; spawn += 1) {
    const taken = await takeWorktree(repo, "Task", closed);
    expect(taken.worktree.path).not.toBe(slot);
    fs.writeFileSync(paneFile(taken.worktree.path), `block:${spawn + 2}`);
  }
  expect(git(slot, "branch", "--show-current")).toBe("slot-work");
});
