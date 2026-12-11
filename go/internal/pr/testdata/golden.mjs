import { ghFailureMessage } from "../../../../src/main/pr/gh.ts";
import * as m from "../../../../src/main/pr/mapping.ts";

const avatar = (login) => `https://avatars.example/${login}`;

const detail = (pr = {}, repo = {}, viewer = { login: "me" }) => ({
  data: {
    viewer,
    repository: {
      nameWithOwner: "owner/repo",
      mergeCommitAllowed: false,
      squashMergeAllowed: true,
      rebaseMergeAllowed: true,
      viewerPermission: "WRITE",
      ...repo,
      pullRequest: {
        number: 7,
        title: "Fix it",
        body: null,
        url: "https://github.com/owner/repo/pull/7",
        state: "OPEN",
        isDraft: true,
        mergeable: "CONFLICTING",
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
        author: { login: "ann", name: "Ann", avatarUrl: avatar("ann") },
        viewerCanUpdate: true,
        viewerDidAuthor: false,
        viewerCanUpdateBranch: false,
        autoMergeRequest: { enabledAt: "2026-01-02T00:00:00Z" },
        labels: {
          nodes: [
            { name: "bug", color: "d73a4a" },
            { name: " " },
            null,
            { name: " docs ", color: " " },
          ],
        },
        reviewRequests: {
          nodes: [{ requestedReviewer: { login: "bob" } }, { requestedReviewer: {} }, null],
        },
        latestReviews: {
          nodes: [{ author: { login: "bob" } }, { author: { login: " cat " } }, { author: null }],
        },
        commits: {
          nodes: [
            {
              commit: {
                statusCheckRollup: {
                  contexts: {
                    nodes: [{ name: "test", status: "COMPLETED", conclusion: "SUCCESS" }, null],
                  },
                },
              },
            },
            null,
            { commit: { statusCheckRollup: null } },
          ],
        },
        ...pr,
      },
    },
  },
});

const checks = [
  {
    name: "build",
    status: "COMPLETED",
    conclusion: "FAILURE",
    completedAt: "2026-01-01T00:00:00Z",
    checkSuite: { workflowRun: { workflow: { name: "CI" } } },
  },
  { context: "ci/legacy", state: "PENDING", targetUrl: "https://ci.example/1" },
  {
    name: "build",
    status: "COMPLETED",
    conclusion: "SUCCESS",
    completedAt: "2026-01-02T00:00:00Z",
    checkSuite: { workflowRun: { workflow: { name: "CI" } } },
  },
  {
    name: "build",
    status: "IN_PROGRESS",
    title: "Building",
    checkSuite: { workflowRun: { workflow: { name: "Release" } } },
  },
  { name: "lint", status: "COMPLETED", conclusion: "ACTION_REQUIRED" },
  { name: "docs", status: "COMPLETED", conclusion: "SKIPPED" },
  null,
  { name: "  ", context: " " },
  { name: "old", status: "COMPLETED", conclusion: "SUCCESS", completedAt: "2026-01-05T00:00:00Z" },
  {
    name: "old",
    status: "COMPLETED",
    conclusion: "FAILURE",
    completedAt: "2026-01-04T00:00:00Z",
    description: "older run",
  },
  {
    name: "untimed",
    status: "completed",
    conclusion: "timed_out",
    completedAt: "0001-01-01T00:00:00Z",
    detailsUrl: " https://x.example/a ",
  },
  { name: "untimed", conclusion: "", state: "SUCCESS", startedAt: "2026-01-01T00:00:00Z" },
  { name: "untimed", conclusion: null, state: "EXPECTED" },
  { context: "status", state: "ERROR", description: " broke ", createdAt: "2026-01-03T00:00:00Z" },
  { name: "queued", status: "QUEUED", conclusion: "SUCCESS" },
  { name: "weird", status: " ", conclusion: "NEUTRAL" },
  {
    name: "cancel",
    conclusion: "CANCELLED",
    checkSuite: { workflowRun: { workflow: { name: " " } } },
  },
  { name: "cancel", conclusion: "STARTUP_FAILURE", checkSuite: { workflowRun: null } },
];

const conversation = {
  comments: [
    {
      id: "IC_1",
      author: { login: "ann" },
      body: "Looks close",
      createdAt: "2026-01-01T02:00:00Z",
      url: "https://github.com/owner/repo/pull/7#issuecomment-1",
    },
    { id: "IC_2", author: null, body: null, createdAt: "2026-01-01T02:00:00Z", url: " " },
    { id: "IC_3", author: { login: "not a login!" }, body: "x", createdAt: "2026-01-01T00:30:00Z" },
  ],
  reviews: [
    {
      id: "PRR_1",
      author: { login: "bob" },
      body: "",
      state: "APPROVED",
      submittedAt: "2026-01-01T04:00:00Z",
    },
    {
      id: "PRR_2",
      author: { login: "bob" },
      body: "",
      state: "COMMENTED",
      submittedAt: "2026-01-01T03:00:00Z",
    },
    {
      id: "PRR_3",
      author: { login: "bot[bot]" },
      body: "<!-- marker -->",
      state: "DISMISSED",
      submittedAt: "2026-01-01T01:00:00Z",
    },
    { id: "PRR_4", author: { login: "cat" }, body: "Pending", state: "PENDING", submittedAt: null },
    {
      id: "PRR_5",
      author: { login: "cat" },
      body: "<!-- a\nb -->\n kept ",
      state: "dismissed",
      submittedAt: "2026-01-01T05:00:00Z",
    },
    {
      id: "PRR_6",
      author: { login: "dan", name: "Dan" },
      body: "  ",
      state: " changes_requested ",
      submittedAt: " 2026-01-01T06:00:00Z ",
    },
    {
      id: "PRR_7",
      author: { login: "dan" },
      body: "<!-- x -->",
      state: "DISMISSED",
      submittedAt: "2026-01-01T07:00:00Z",
    },
    {
      id: "PRR_8",
      author: { login: "eve" },
      body: "Just a note",
      state: "COMMENTED",
      submittedAt: "2026-01-01T02:00:00Z",
    },
  ],
};

function activityPage(threadIds, hasNextPage, more = {}) {
  return {
    data: {
      viewer: { login: "me" },
      repository: {
        pullRequest: {
          reviewThreads: {
            pageInfo: { hasNextPage, endCursor: hasNextPage ? "next" : null },
            nodes: threadIds.map((id) => ({
              id,
              isResolved: id === "T2",
              isOutdated: id === "T3" ? null : false,
              path: id === "T4" ? " " : `src/${id}.ts`,
              line: id === "T2" ? null : id === "T3" ? 0 : 12,
              diffSide: id === "T2" ? "LEFT" : id === "T3" ? "left" : "RIGHT",
              comments: {
                totalCount: id === "T3" ? null : id === "T5" ? 4 : 1,
                pageInfo: { hasNextPage: id === "T5" },
                nodes:
                  id === "T6"
                    ? []
                    : [
                        {
                          id: `C_${id}`,
                          author: { login: "cat", avatarUrl: avatar("cat") },
                          body: id === "T3" ? null : `On ${id}`,
                          createdAt: "2026-01-01T03:00:00Z",
                          url:
                            id === "T5"
                              ? "https://github.com/owner/repo/pull/7#discussion_r5"
                              : null,
                          reactionGroups:
                            id === "T5"
                              ? [
                                  {
                                    content: "heart",
                                    viewerHasReacted: true,
                                    reactors: {
                                      totalCount: 2,
                                      nodes: [{ login: "Me" }, { login: "zed" }],
                                    },
                                  },
                                ]
                              : undefined,
                        },
                      ],
              },
            })),
          },
          author: { login: "ann", avatarUrl: avatar("ann") },
          reactionGroups: [
            {
              content: "ROCKET",
              viewerHasReacted: false,
              reactors: { totalCount: 1, nodes: [{ login: "bob" }] },
            },
          ],
          comments: {
            nodes: [
              {
                id: "IC_1",
                author: { login: "ann", avatarUrl: avatar("ann") },
                reactionGroups: [
                  { content: "EYES", viewerHasReacted: true, reactors: { totalCount: 1 } },
                ],
              },
              null,
              { id: " ", author: { login: "dan", avatarUrl: avatar("dan") } },
            ],
          },
          reviews: {
            nodes: [
              { id: "PRR_1", url: "https://github.com/owner/repo/pull/7#pullrequestreview-1" },
              {
                id: "PRR_8",
                url: " ",
                reactionGroups: [
                  {
                    content: "LAUGH",
                    reactors: { totalCount: 0, nodes: [{ login: "ann" }, null, { login: " " }] },
                  },
                ],
              },
            ],
          },
          reviewRequests: { nodes: [] },
          latestReviews: { nodes: [{ author: { login: "bob" } }] },
          reviewDismissals: {
            nodes: [
              { dismissalMessage: "Stale", review: { id: "PRR_3" } },
              { dismissalMessage: " ", review: { id: "PRR_7" } },
              null,
              { dismissalMessage: "No review" },
            ],
          },
          commits: {
            nodes: [
              {
                commit: {
                  oid: "abc1234",
                  messageHeadline: "Fix it",
                  committedDate: "2026-01-01T00:00:00Z",
                  additions: 3,
                  deletions: 1,
                  authors: {
                    nodes: [
                      { name: "Ann", avatarUrl: avatar("ann"), user: { login: "ann" } },
                      { name: "Unlinked" },
                      null,
                      { name: " " },
                    ],
                  },
                },
              },
              null,
              {
                commit: {
                  oid: "def5678",
                  messageHeadline: null,
                  committedDate: "2026-01-02T00:00:00Z",
                  additions: 0,
                },
              },
              { commit: { oid: "nodate", committedDate: " " } },
            ],
          },
          ...more,
        },
      },
    },
  };
}

const files = [
  { filename: "new.ts", status: "added", patch: "@@ -0,0 +1 @@\n+a", additions: 1, deletions: 0 },
  {
    filename: "gone.ts",
    status: "removed",
    patch: "@@ -1 +0,0 @@\n-a\n",
    additions: 0,
    deletions: 1,
  },
  {
    filename: "to.ts",
    status: "renamed",
    previous_filename: "from.ts",
    additions: 0,
    deletions: 0,
  },
  { filename: "logo.png", status: "modified", additions: 10, deletions: 2 },
  {
    filename: "moved.ts",
    status: " RENAMED ",
    previous_filename: " ",
    patch: "@@ -1 +1 @@\n-a\n+b\n\n",
    additions: 1,
    deletions: 1,
  },
  { filename: "plain.ts", patch: "@@ -1 +1 @@\n-a\n+b" },
  { filename: "big.bin", status: null, additions: null, deletions: 5 },
];

const candidates = {
  data: {
    repository: {
      assignableUsers: {
        pageInfo: { hasNextPage: true },
        nodes: [
          { login: "ann" },
          { login: "bob", name: "Bob" },
          { login: "cat" },
          null,
          { login: " " },
          { login: "bob", name: "Again" },
        ],
      },
      pullRequest: {
        author: { login: "ann" },
        reviewRequests: {
          nodes: [
            { requestedReviewer: { login: "cat", avatarUrl: avatar("cat") } },
            { requestedReviewer: { slug: "core", name: "Core team" } },
            null,
            { requestedReviewer: null },
            { requestedReviewer: { name: "Nobody" } },
            { requestedReviewer: { login: "cat", name: "Cat again" } },
          ],
        },
      },
    },
  },
};

const scope = (node, pr = { id: "PR_1" }) => ({
  data: { repository: pr === null ? null : { pullRequest: pr }, node },
});

const cases = [];
const add = (name, fn, input, run) => {
  let result;
  let error = null;
  try {
    result = run();
  } catch (thrown) {
    error = thrown.message;
  }
  cases.push({ name, fn, input, result: result === undefined ? null : result, error });
};

const reactionGroups = [
  {
    content: "THUMBS_UP",
    viewerHasReacted: true,
    reactors: { totalCount: 3, nodes: [{ login: "me" }, { login: "ann" }] },
  },
  { content: "HEART", viewerHasReacted: false, reactors: { totalCount: 0, nodes: [] } },
  { content: "SOMETHING_NEW", reactors: { totalCount: 1, nodes: [{ login: "bob" }] } },
  { content: " confused ", reactors: { nodes: [{ login: "ME" }, null, { login: " " }, {}] } },
  { content: "EYES", viewerHasReacted: null, reactors: null },
  { content: "HOORAY", reactors: { totalCount: 1 } },
  { content: null },
  { content: "THUMBS_DOWN", reactors: { totalCount: 1, nodes: [{ login: "x" }, { login: "y" }] } },
];
for (const viewer of ["ME", null, "", "nobody"]) {
  add(
    `reactions seen by ${JSON.stringify(viewer)}`,
    "toReactions",
    { groups: reactionGroups, viewer },
    () => m.toReactions(reactionGroups, viewer),
  );
}
add("no reaction groups", "toReactions", { groups: null, viewer: "me" }, () =>
  m.toReactions(null, "me"),
);
add("checks", "toChecks", { checks }, () => m.toChecks(checks));
for (const access of [
  { canWrite: false, canUpdate: true, didAuthor: true, canUpdateBranch: true },
  { canWrite: false, canUpdate: false, didAuthor: false, canUpdateBranch: false },
  { canWrite: true, canUpdate: true, didAuthor: false, canUpdateBranch: false },
  { canWrite: true, canUpdate: false, didAuthor: true, canUpdateBranch: true },
]) {
  add(`permissions ${JSON.stringify(access)}`, "toViewerPermissions", access, () =>
    m.toViewerPermissions(access),
  );
}
const details = {
  "draft with conflicts": detail(),
  "merged by its time": detail({
    state: "OPEN",
    mergedAt: "2026-01-03T00:00:00Z",
    closedAt: " 2026-01-03T00:00:00Z ",
  }),
  "merged by its state": detail({ state: " merged " }),
  closed: detail({
    state: "closed",
    isDraft: null,
    mergeable: " mergeable ",
    autoMergeRequest: null,
  }),
  sparse: detail(
    {
      body: "Text",
      state: null,
      mergeable: null,
      additions: null,
      deletions: null,
      changedFiles: null,
      headRepositoryOwner: null,
      author: null,
      viewerCanUpdate: null,
      viewerDidAuthor: true,
      viewerCanUpdateBranch: true,
      autoMergeRequest: undefined,
      labels: null,
      reviewRequests: null,
      latestReviews: null,
      commits: null,
    },
    { viewerPermission: " admin ", mergeCommitAllowed: true },
    null,
  ),
  "read only": detail(
    { viewerCanUpdate: false, headRepositoryOwner: { login: " " } },
    { viewerPermission: "READ" },
    { login: " " },
  ),
  "maintainer with checks": detail(
    { commits: { nodes: [{ commit: { statusCheckRollup: { contexts: { nodes: checks } } } }] } },
    { viewerPermission: "MAINTAIN" },
  ),
};
for (const [name, response] of Object.entries(details)) {
  add(`head ref: ${name}`, "comparisonHeadRef", { response }, () => m.comparisonHeadRef(response));
  for (const behindBy of [4, 0, null]) {
    add(
      `detail: ${name}, behind by ${behindBy}`,
      "toPullRequestDetail",
      { response, workspaceRoot: "/work", behindBy },
      () => m.toPullRequestDetail(response, "/work", behindBy),
    );
  }
}
const activities = {
  "two pages": [conversation, [activityPage(["T1"], true), activityPage(["T2"], false)], false],
  "cut short": [conversation, [activityPage([], false)], true],
  "odd threads": [conversation, [activityPage(["T1", "T2", "T3", "T4", "T5", "T6"], false)], false],
  "no conversation": [
    {},
    [
      activityPage(["T1"], false, {
        author: null,
        reactionGroups: null,
        comments: null,
        reviews: null,
        reviewRequests: null,
        latestReviews: null,
        reviewDismissals: null,
        commits: null,
      }),
    ],
    false,
  ],
  "null conversation": [
    { comments: null, reviews: null },
    [
      activityPage(["T5"], false, {
        reviewRequests: {
          nodes: [{ requestedReviewer: { login: "zed", avatarUrl: avatar("zed") } }],
        },
      }),
    ],
    false,
  ],
  "no pages": [conversation, [], false],
};
for (const [name, [talk, pages, cut]] of Object.entries(activities)) {
  add(
    `activity: ${name}`,
    "toPullRequestActivity",
    { conversation: talk, pages, threadsCut: cut },
    () => m.toPullRequestActivity(talk, pages, cut),
  );
}
add("files", "filesToPatch", { files }, () => m.filesToPatch(files));
add("no files", "filesToPatch", { files: [] }, () => m.filesToPatch([]));
for (const position of [
  { kind: "added", newLine: 5 },
  { kind: "deleted", oldLine: 4 },
  { kind: "context", oldLine: 8, newLine: 9, side: "left" },
  { kind: "context", oldLine: 8, newLine: 9, side: "right" },
]) {
  const draft = { path: "a.ts", oldPath: "b.ts", position, body: "Why?" };
  add(`draft ${JSON.stringify(position)}`, "toDraftThread", draft, () => m.toDraftThread(draft));
}
add("candidates", "toReviewerCandidates", { response: candidates }, () =>
  m.toReviewerCandidates(candidates),
);
const lone = {
  data: { repository: { assignableUsers: { nodes: [{ login: "ann" }] }, pullRequest: null } },
};
add("candidates without a pull request", "toReviewerCandidates", { response: lone }, () =>
  m.toReviewerCandidates(lone),
);
for (const reviewers of [
  [
    { id: "bob", kind: "user" },
    { id: "core", kind: "team" },
  ],
  [],
  [{ id: "a<b>&c", kind: "user" }],
]) {
  add(`request body ${JSON.stringify(reviewers)}`, "reviewerRequestBody", { reviewers }, () =>
    JSON.parse(m.reviewerRequestBody(reviewers)),
  );
}
for (const [name, response] of Object.entries({
  "its comment": scope({ id: "IC_1", pullRequest: { id: "PR_1" } }),
  itself: scope({ id: "PR_1" }),
  "another's comment": scope({ id: "IC_2", pullRequest: { id: "PR_2" } }),
  nothing: scope(null),
  "no pull request": scope({ id: "PR_1" }, null),
  "no repository": { data: { node: { id: "PR_1" } } },
})) {
  add(`subject: ${name}`, "subjectBelongs", { response }, () => m.subjectBelongs(response));
}
for (const content of [
  "thumbs-up",
  "thumbs-down",
  "laugh",
  "hooray",
  "confused",
  "heart",
  "rocket",
  "eyes",
  "other",
]) {
  add(`reaction ${content}`, "gitHubReactionContent", { content }, () =>
    m.gitHubReactionContent(content),
  );
}
for (const [stderr, exitCode] of [
  ["To get started with GitHub CLI, please run:  gh auth login\n", 4],
  ["gh: Bad credentials (HTTP 401)", 1],
  ["gh: API rate limit exceeded for user", 1],
  ["gh: Could not resolve to a PullRequest with the number of 9.\n", 1],
  ["", 2],
  ["  \n\n", null],
  ["gh:   first\r\n  gh: second \n\nthird", 1],
  ["x".repeat(300), 1],
  ["y".repeat(301), 1],
  [`${"\u{1F600}".repeat(150)}z`, 1],
  ["Not Logged In to any hosts", 1],
]) {
  add(
    `gh failure ${JSON.stringify(stderr.slice(0, 30))}`,
    "ghFailureMessage",
    { stderr, exitCode },
    () => ghFailureMessage(stderr, exitCode),
  );
}

process.stdout.write(`${cases.map((c) => JSON.stringify(c)).join("\n")}\n`);
