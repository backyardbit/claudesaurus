import { expect, test } from "vitest";
import { toChecks } from "../main/pr/mapping";
import {
  groupPullRequestTimelineConversations,
  type PullRequestTimelineEvent,
} from "./components/pullRequest/pullRequestDetail.logic";
import { orderDiffFiles } from "./components/pullRequest/pullRequestFileOrder.logic";
import { getRenderablePatch } from "./lib/diffRendering";

function seeded(seed: number) {
  let state = seed;
  return (below: number) => {
    state = (state * 1103515245 + 12345) % 2147483648;
    return Math.floor((state / 2147483648) * below);
  };
}

const PATHS = [
  "src/app.ts",
  "src/app.test.ts",
  "src/util.ts",
  "src/util.spec.ts",
  "lib/util.ts",
  "lib/deep/thing.tsx",
  "README.md",
  "pnpm-lock.yaml",
  "dist/bundle.js",
  "x.ts",
  "a/x.ts",
  "b/x.ts",
  "b/b/x.ts",
];

function filePatch(file: string, lines: string[]) {
  return [
    `diff --git a/${file} b/${file}`,
    "index 1111111..2222222 100644",
    `--- a/${file}`,
    `+++ b/${file}`,
    `@@ -1 +1,${lines.length} @@`,
    ...lines.map((line) => `+${line}`),
    "",
  ].join("\n");
}

function namesOf(patch: string) {
  const renderable = getRenderablePatch(patch);
  if (renderable?.kind !== "files") throw new Error("the patch did not parse");
  return {
    input: renderable.files.map((file) => file.name),
    output: orderDiffFiles(renderable.files).map((file) => file.name),
  };
}

function sorted(names: string[]) {
  return names.toSorted((a, b) => a.localeCompare(b));
}

test("PullRequest.orderDiffFiles_perm: the Code tab shows every file once", () => {
  for (let seed = 1; seed <= 200; seed += 1) {
    const pick = seeded(seed);
    const files = PATHS.filter(() => pick(2) === 0).flatMap((file) =>
      pick(6) === 0 ? [file, file] : [file],
    );
    if (files.length === 0) continue;
    const patch = files
      .map((file) =>
        filePatch(
          file,
          Array.from({ length: 1 + pick(3) }, () => {
            const target = PATHS[pick(PATHS.length)] ?? "x.ts";
            return `import { a } from "./${target.replace(/\.[^.]+$/, "")}";`;
          }),
        ),
      )
      .join("");
    const { input, output } = namesOf(patch);
    expect(sorted(output)).toEqual(sorted(input));
  }
});

test("PullRequest.orderDiffFiles_perm: a file under a top-level b/ folder keeps its path", () => {
  const { input, output } = namesOf(filePatch("b/x.ts", ["a"]) + filePatch("x.ts", ["b"]));
  expect(sorted(output)).toEqual(["b/x.ts", "x.ts"]);
  expect(sorted(input)).toEqual(["b/x.ts", "x.ts"]);
});

test("PullRequest: a plain unified diff loses its a/ and b/ prefixes once", () => {
  const plain = "--- a/b/x.ts\n+++ b/b/x.ts\n@@ -1 +1 @@\n-a\n+b\n";
  expect(namesOf(plain).output).toEqual(["b/x.ts"]);
});

test("PullRequest.check_key_injective: distinct workflow jobs stay distinct checks", () => {
  const checks = toChecks([
    {
      name: "lint node",
      status: "COMPLETED",
      conclusion: "FAILURE",
      completedAt: "2026-01-01T00:00:00Z",
      checkSuite: { workflowRun: { workflow: { name: "CI" } } },
    },
    {
      name: "node",
      status: "COMPLETED",
      conclusion: "SUCCESS",
      completedAt: "2026-01-02T00:00:00Z",
      checkSuite: { workflowRun: { workflow: { name: "CI lint" } } },
    },
  ]);
  expect(checks).toHaveLength(2);
});

const KINDS = ["opened", "commit", "comment", "review", "merged", "closed"] as const;

function timelineEvent(id: number, kind: (typeof KINDS)[number]): PullRequestTimelineEvent {
  return {
    id: `e${id}`,
    at: "2026-01-01T00:00:00Z",
    kind,
    title: kind,
    body: null,
    markdown: false,
    url: null,
    actor: null,
    commitAuthors: [],
    additions: null,
    deletions: null,
    path: null,
    reviewState: null,
    reactions: [],
  };
}

test("PullRequest.group_keeps_events: timeline rows hold every event once, in order", () => {
  for (let seed = 1; seed <= 300; seed += 1) {
    const pick = seeded(seed);
    const events = Array.from({ length: pick(20) }, (_, id) =>
      timelineEvent(id, KINDS[pick(KINDS.length)] ?? "comment"),
    );
    const rows = groupPullRequestTimelineConversations(events);
    expect(rows.flatMap((row) => (row.kind === "event" ? [row.event] : row.events))).toEqual(
      events,
    );
    rows.forEach((row, index) => {
      if (row.kind !== "comments") return;
      expect(row.events.length).toBeGreaterThan(0);
      expect(rows[index + 1]?.kind).not.toBe("comments");
    });
  }
});
