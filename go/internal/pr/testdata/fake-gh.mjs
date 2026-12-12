import fs from "node:fs";

const args = process.argv.slice(2);
const stdin = fs.readFileSync(0, "utf8");

const actor = (login) => ({
  login,
  name: login.toUpperCase(),
  avatarUrl: `https://avatars.example/${login}`,
});

function graphql() {
  const { query, variables } = JSON.parse(stdin);
  const repo = variables.name;
  if (repo === "noauth")
    return fail(4, "To get started with GitHub CLI, please run:  gh auth login\n");
  if (query.includes("mergeCommitAllowed")) {
    return {
      data: {
        viewer: { login: "me" },
        repository: {
          nameWithOwner: `${variables.owner}/${repo}`,
          mergeCommitAllowed: true,
          squashMergeAllowed: true,
          rebaseMergeAllowed: false,
          viewerPermission: "WRITE",
          pullRequest: {
            number: variables.number,
            title: "Fix it",
            body: "Body",
            url: `https://github.com/${variables.owner}/${repo}/pull/${variables.number}`,
            state: repo === "merged" ? "MERGED" : "OPEN",
            isDraft: false,
            mergeable: "MERGEABLE",
            additions: 3,
            deletions: 1,
            changedFiles: 2,
            headRefName: "fix",
            baseRefName: "main",
            createdAt: "2026-01-01T00:00:00Z",
            updatedAt: "2026-01-02T00:00:00Z",
            mergedAt: null,
            closedAt: null,
            headRepositoryOwner: { login: "fork" },
            author: actor("ann"),
            viewerCanUpdate: true,
            viewerDidAuthor: false,
            viewerCanUpdateBranch: true,
            autoMergeRequest: null,
            labels: { nodes: [{ name: "bug", color: "d73a4a" }] },
            reviewRequests: { nodes: [{ requestedReviewer: actor("bob") }] },
            latestReviews: { nodes: [] },
            commits: {
              nodes: [
                {
                  commit: {
                    statusCheckRollup: {
                      contexts: {
                        nodes: [{ name: "test", status: "COMPLETED", conclusion: "SUCCESS" }],
                      },
                    },
                  },
                },
              ],
            },
          },
        },
      },
    };
  }
  if (query.includes("behindBy")) {
    if (repo === "nocompare") return fail(1, "gh: Something went wrong\n");
    if (repo === "ahead")
      return { data: { repository: { pullRequest: { baseRef: { compare: { behindBy: 0 } } } } } };
    if (repo === "nobase") return { data: { repository: { pullRequest: { baseRef: null } } } };
    return { data: { repository: { pullRequest: { baseRef: { compare: { behindBy: 2 } } } } } };
  }
  if (query.includes("reviewThreads")) {
    const cursor = variables.cursor;
    const pages = repo === "endless" ? 99 : 2;
    const page = cursor === null ? 1 : Number(cursor.slice(1)) + 1;
    return {
      data: {
        viewer: { login: "me" },
        repository: {
          pullRequest: {
            reviewThreads: {
              pageInfo: { hasNextPage: page < pages, endCursor: page < pages ? `c${page}` : null },
              nodes: [
                {
                  id: `T${page}`,
                  isResolved: false,
                  isOutdated: false,
                  path: `src/f${page}.ts`,
                  line: page,
                  diffSide: "RIGHT",
                  comments: {
                    totalCount: 1,
                    pageInfo: { hasNextPage: false },
                    nodes: [
                      {
                        id: `C${page}`,
                        author: actor("cat"),
                        body: `On ${page}`,
                        createdAt: `2026-01-01T03:00:${String(page).padStart(2, "0")}Z`,
                        url: null,
                        reactionGroups: [],
                      },
                    ],
                  },
                },
              ],
            },
            author: actor("ann"),
            reactionGroups: [],
            comments: { nodes: [] },
            reviews: { nodes: [] },
            reviewRequests: { nodes: [] },
            latestReviews: { nodes: [] },
            reviewDismissals: { nodes: [] },
            commits: { nodes: [] },
          },
        },
      },
    };
  }
  if (query.includes("assignableUsers")) {
    return {
      data: {
        repository: {
          assignableUsers: {
            pageInfo: { hasNextPage: false },
            nodes: [actor("ann"), actor("bob")],
          },
          pullRequest: {
            author: { login: "ann" },
            reviewRequests: { nodes: [{ requestedReviewer: { slug: "core", name: "Core" } }] },
          },
        },
      },
    };
  }
  if (query.includes("node(id: $subjectId)")) {
    const mine = variables.subjectId.startsWith("OK");
    return {
      data: {
        repository: { pullRequest: { id: "PR_1" } },
        node: { id: variables.subjectId, pullRequest: { id: mine ? "PR_1" : "PR_2" } },
      },
    };
  }
  if (query.startsWith("query(")) return { data: { repository: { pullRequest: { id: "PR_1" } } } };
  if (variables.body === "refuse me") return fail(1, "gh: Body is too long\n");
  return { data: {} };
}

function fail(code, stderr) {
  return { failed: true, code, stderr };
}

function print(text) {
  return { printed: true, text };
}

function answer() {
  const path = args.find((arg) => arg.startsWith("repos/")) ?? "";
  const repo = args.includes("--repo")
    ? args[args.indexOf("--repo") + 1]
    : path.split("/").slice(1, 3).join("/");
  if (args[0] === "api" && args[1] === "graphql") return graphql();
  if (args[0] === "repo") return { nameWithOwner: "owner/repo" };
  if (args[0] === "pr" && args[1] === "view") {
    return {
      comments: [
        {
          id: "IC_1",
          author: { login: "ann" },
          body: "Looks close",
          createdAt: "2026-01-01T02:00:00Z",
          url: "https://github.com/owner/repo/pull/7#issuecomment-1",
        },
      ],
      reviews: [
        {
          id: "PRR_1",
          author: { login: "bob" },
          body: "",
          state: "APPROVED",
          submittedAt: "2026-01-01T04:00:00Z",
        },
      ],
    };
  }
  if (args[0] === "pr" && args[1] === "diff") {
    if (repo.endsWith("fail"))
      return fail(
        1,
        "gh: could not find pull request diff: HTTP 406: Sorry, the diff exceeded the maximum number of files (300)\n",
      );
    return print("diff --git a/a.ts b/a.ts\n--- a/a.ts\n+++ b/a.ts\n@@ -1 +1 @@\n-a\n+b\n");
  }
  if (args[0] === "pr") {
    if (repo === "owner/protected")
      return fail(
        1,
        "gh: Pull request is not mergeable: the base branch policy prohibits the merge.\n",
      );
    return print("");
  }
  if (args[0] === "api" && args[1] === "--method") return print("{}");
  if (path.includes("/contents/")) {
    if (path.includes("binary")) return print("\u0000PNG");
    if (path.includes("bom")) return print("﻿with a mark\n");
    return print(`contents of ${path}\n`);
  }
  if (path.includes("/compare/")) return { base: "ccccccc3" };
  if (/\/commits\/[^/?]+$/.test(path))
    return { base: path.includes("0000000") ? null : "aaaaaaa1", head: path.split("/").pop() };
  if (/\/pulls\/\d+$/.test(path)) return { base: "aaaaaaa1", head: "bbbbbbb2" };
  if (path.includes("/files?") || path.includes("/commits/")) {
    if (repo === "owner/bothfail") return fail(1, "gh: Not Found (HTTP 404)\n");
    const page = Number(new URLSearchParams(path.split("?")[1]).get("page"));
    const files = [
      {
        filename: `page${page}.ts`,
        status: "modified",
        patch: "@@ -1 +1 @@\n-a\n+b",
        additions: 1,
        deletions: 1,
      },
      { filename: "logo.png", status: "added", additions: 0, deletions: 0 },
    ];
    if (page === 2)
      for (let i = 0; i < 100; i += 1)
        files.push({ filename: `gen/${i}.ts`, status: "added", additions: 1, deletions: 0 });
    return files;
  }
  return fail(1, `gh: the fake gh has no answer for ${args.join(" ")}\n`);
}

const answered = answer();
const failed = answered.failed === true;
const stdout = failed ? "" : answered.printed === true ? answered.text : JSON.stringify(answered);
const env = {};
for (const name of [
  "GH_PROMPT_DISABLED",
  "GH_NO_UPDATE_NOTIFIER",
  "GH_SPINNER_DISABLED",
  "NO_COLOR",
]) {
  env[name] = process.env[name] ?? null;
}
fs.appendFileSync(
  process.env.GH_LOG,
  `${JSON.stringify({ args, stdin, cwd: process.cwd(), env, stdout, stderr: failed ? answered.stderr : "", code: failed ? answered.code : 0 })}\n`,
);
if (failed) {
  process.stderr.write(answered.stderr);
  process.exit(answered.code);
}
process.stdout.write(stdout);
