import type {
  PullRequestActor,
  PullRequestCheck,
  PullRequestCheckStatus,
  PullRequestComment,
  PullRequestCommit,
  PullRequestDetail,
  PullRequestMergeability,
  PullRequestOmittedFileStat,
  PullRequestReaction,
  PullRequestReactionContent,
  PullRequestReviewCommentDraft,
  PullRequestReviewerCandidate,
  PullRequestReviewerCandidateList,
  PullRequestReviewerKind,
  PullRequestReviewThread,
  PullRequestReviewVerdict,
  PullRequestState,
  PullRequestViewerPermissions,
} from "../../shared/pr";
import type {
  ActivityResponse,
  ChangedFile,
  Conversation,
  DetailResponse,
  RawActor,
  RawCheck,
  RawLatestReviews,
  RawReactionGroups,
  RawReviewRequests,
  ReviewerCandidatesResponse,
  SubjectScope,
} from "./schemas";

const trimmed = (value: string | null | undefined) => value?.trim() || null;

function toActor(raw: RawActor): PullRequestActor | null {
  const login = trimmed(raw?.login);
  return login ? { login, name: trimmed(raw?.name), avatarUrl: trimmed(raw?.avatarUrl) } : null;
}

const loginAvatarUrl = (login: string) =>
  /^[a-z0-9][a-z0-9-]{0,38}$/i.test(login) ? `https://github.com/${login}.png?size=80` : null;

const REACTIONS: readonly (readonly [string, PullRequestReactionContent])[] = [
  ["THUMBS_UP", "thumbs-up"],
  ["THUMBS_DOWN", "thumbs-down"],
  ["LAUGH", "laugh"],
  ["HOORAY", "hooray"],
  ["CONFUSED", "confused"],
  ["HEART", "heart"],
  ["ROCKET", "rocket"],
  ["EYES", "eyes"],
];
const REACTION_FROM_GH = new Map<string, PullRequestReactionContent>(REACTIONS);
const REACTION_TO_GH = new Map<PullRequestReactionContent, string>(
  REACTIONS.map(([gh, content]) => [content, gh] as const),
);

export const gitHubReactionContent = (content: PullRequestReactionContent) =>
  REACTION_TO_GH.get(content) ?? "THUMBS_UP";

export function toReactions(groups: RawReactionGroups, viewer: string | null) {
  const me = viewer?.toLowerCase() ?? null;
  const reactions: PullRequestReaction[] = [];
  for (const group of groups ?? []) {
    const content = REACTION_FROM_GH.get(trimmed(group.content)?.toUpperCase() ?? "");
    if (!content) continue;
    const logins = (group.reactors?.nodes ?? []).flatMap((node) => trimmed(node?.login) ?? []);
    const count = Math.max(group.reactors?.totalCount ?? logins.length, logins.length);
    if (count <= 0) continue;
    reactions.push({
      content,
      count,
      actors: me ? logins.filter((login) => login.toLowerCase() !== me) : logins,
      viewerHasReacted: group.viewerHasReacted === true,
    });
  }
  return reactions;
}

function toState(
  state: string | null | undefined,
  mergedAt: string | null | undefined,
): PullRequestState {
  const value = state?.trim().toUpperCase();
  if (trimmed(mergedAt) || value === "MERGED") return "merged";
  return value === "CLOSED" ? "closed" : "open";
}

function toMergeability(value: string | null | undefined): PullRequestMergeability {
  const upper = value?.trim().toUpperCase();
  return upper === "MERGEABLE" ? "mergeable" : upper === "CONFLICTING" ? "conflicting" : "unknown";
}

const CONCLUSION_STATUS = new Map<string, PullRequestCheckStatus>([
  ["SUCCESS", "success"],
  ["FAILURE", "failure"],
  ["ERROR", "failure"],
  ["TIMED_OUT", "failure"],
  ["STARTUP_FAILURE", "failure"],
  ["ACTION_REQUIRED", "failure"],
  ["CANCELLED", "cancelled"],
  ["SKIPPED", "skipped"],
  ["PENDING", "pending"],
  ["EXPECTED", "pending"],
]);

function toCheckStatus(raw: RawCheck): PullRequestCheckStatus {
  const status = raw.status?.trim().toUpperCase();
  if (status && status !== "COMPLETED") return "pending";
  return (
    CONCLUSION_STATUS.get((raw.conclusion ?? raw.state)?.trim().toUpperCase() ?? "") ?? "neutral"
  );
}

const realTimestamp = (value: string | null | undefined) => {
  const at = trimmed(value);
  return !at || at === "0001-01-01T00:00:00Z" ? null : at;
};

export function toChecks(raw: (RawCheck | null | undefined)[]) {
  const newest = new Map<
    string,
    { check: PullRequestCheck; workflow: string | null; at: string | null }
  >();
  for (const node of raw) {
    if (!node) continue;
    const name = trimmed(node.name) ?? trimmed(node.context);
    if (!name) continue;
    const workflow = trimmed(node.checkSuite?.workflowRun?.workflow?.name);
    const at =
      realTimestamp(node.completedAt) ??
      realTimestamp(node.startedAt) ??
      realTimestamp(node.createdAt);
    const key = JSON.stringify([workflow, name]);
    const kept = newest.get(key);
    if (!kept || (at === null ? kept.at === null : kept.at === null || at >= kept.at)) {
      newest.set(key, {
        check: {
          name,
          status: toCheckStatus(node),
          description: trimmed(node.title) ?? trimmed(node.description),
          url: trimmed(node.detailsUrl) ?? trimmed(node.targetUrl),
        },
        workflow,
        at,
      });
    }
  }
  const survivors = [...newest.values()];
  const counts = new Map<string, number>();
  for (const entry of survivors)
    counts.set(entry.check.name, (counts.get(entry.check.name) ?? 0) + 1);
  return survivors.map((entry) =>
    entry.workflow && (counts.get(entry.check.name) ?? 0) > 1
      ? { ...entry.check, name: `${entry.workflow} / ${entry.check.name}` }
      : entry.check,
  );
}

function toReviewers(requests: RawReviewRequests, latest: RawLatestReviews) {
  const reviewers = new Map<string, PullRequestActor>();
  for (const raw of [
    ...(requests?.nodes ?? []).map((n) => n?.requestedReviewer),
    ...(latest?.nodes ?? []).map((n) => n?.author),
  ]) {
    const person = toActor(raw);
    if (person && !reviewers.has(person.login)) reviewers.set(person.login, person);
  }
  return [...reviewers.values()];
}

const ALL_VERDICTS: PullRequestReviewVerdict[] = ["comment", "approve", "request-changes"];

export function toViewerPermissions(access: {
  canWrite: boolean;
  canUpdate: boolean;
  didAuthor: boolean;
  canUpdateBranch: boolean;
}): PullRequestViewerPermissions {
  const permissions: PullRequestViewerPermissions = {
    actions: [
      ...(access.canWrite ? (["merge", "enable-auto-merge", "disable-auto-merge"] as const) : []),
      ...(access.canUpdate ? (["ready", "draft", "close", "reopen"] as const) : []),
      ...(access.canUpdateBranch ? (["update-branch"] as const) : []),
    ],
    comment: true,
    resolve: access.canWrite || access.didAuthor,
    verdicts: access.didAuthor ? ["comment"] : ALL_VERDICTS,
    requestReviewers: access.canWrite,
  };
  if (access.canUpdateBranch) permissions.updateMethods = ["merge", "rebase"];
  return permissions;
}

export function comparisonHeadRef(response: DetailResponse) {
  const pr = response.data.repository.pullRequest;
  const owner = trimmed(pr.headRepositoryOwner?.login);
  return owner && toState(pr.state, pr.mergedAt) === "open" ? `${owner}:${pr.headRefName}` : null;
}

export function toPullRequestDetail(
  response: DetailResponse,
  workspaceRoot: string,
  behindBy: number | null,
): PullRequestDetail {
  const repo = response.data.repository;
  const pr = repo.pullRequest;
  const role = repo.viewerPermission?.trim().toUpperCase();
  const detail: PullRequestDetail = {
    provider: "github",
    viewerPermissions: toViewerPermissions({
      canWrite: role === "ADMIN" || role === "MAINTAIN" || role === "WRITE",
      canUpdate: pr.viewerCanUpdate !== false,
      didAuthor: pr.viewerDidAuthor === true,
      canUpdateBranch: pr.viewerCanUpdateBranch === true,
    }),
    workspaceRoot,
    repository: repo.nameWithOwner,
    number: pr.number,
    title: pr.title,
    body: pr.body ?? "",
    url: pr.url,
    author: toActor(pr.author),
    state: toState(pr.state, pr.mergedAt),
    isDraft: pr.isDraft === true,
    mergeability: toMergeability(pr.mergeable),
    additions: pr.additions ?? 0,
    deletions: pr.deletions ?? 0,
    changedFiles: pr.changedFiles ?? 0,
    headBranch: pr.headRefName,
    baseBranch: pr.baseRefName,
    createdAt: pr.createdAt,
    updatedAt: pr.updatedAt,
    mergedAt: trimmed(pr.mergedAt),
    closedAt: trimmed(pr.closedAt),
    reviewers: toReviewers(pr.reviewRequests, pr.latestReviews),
    labels: (pr.labels?.nodes ?? []).flatMap((l) => {
      const name = trimmed(l?.name);
      return name ? [{ name, color: trimmed(l?.color) }] : [];
    }),
    checks: toChecks(
      (pr.commits?.nodes ?? []).flatMap((n) => n?.commit.statusCheckRollup?.contexts.nodes ?? []),
    ),
    mergeCapabilities: {
      merge: repo.mergeCommitAllowed,
      squash: repo.squashMergeAllowed,
      rebase: repo.rebaseMergeAllowed,
    },
    baseComparison: behindBy === null ? "unknown" : behindBy > 0 ? "behind" : "up-to-date",
    autoMergeEnabled: pr.autoMergeRequest != null,
  };
  const viewer = trimmed(response.data.viewer?.login);
  if (viewer) detail.viewer = viewer;
  if (behindBy !== null) detail.behindBy = behindBy;
  return detail;
}

const VERDICT_STATES = new Set(["APPROVED", "CHANGES_REQUESTED", "DISMISSED"]);

export function toPullRequestActivity(
  conversation: Conversation,
  pages: ActivityResponse[],
  threadsCut: boolean,
) {
  const [first] = pages;
  if (!first) throw new Error("No activity was read.");
  const viewer = trimmed(first.data.viewer?.login);
  const pr = first.data.repository.pullRequest;

  const avatars = new Map<string, string>();
  for (const raw of [
    pr.author,
    ...(pr.comments?.nodes ?? []).map((n) => n?.author),
    ...(pr.reviewRequests?.nodes ?? []).map((n) => n?.requestedReviewer),
    ...(pr.latestReviews?.nodes ?? []).map((n) => n?.author),
    ...pages.flatMap((p) =>
      p.data.repository.pullRequest.reviewThreads.nodes.flatMap((t) =>
        t.comments.nodes.map((c) => c.author),
      ),
    ),
  ]) {
    const login = trimmed(raw?.login);
    const avatarUrl = trimmed(raw?.avatarUrl);
    if (login && avatarUrl) avatars.set(login, avatarUrl);
  }
  const withAvatar = (raw: RawActor) => {
    const person = toActor(raw);
    return !person || person.avatarUrl
      ? person
      : { ...person, avatarUrl: avatars.get(person.login) ?? loginAvatarUrl(person.login) };
  };

  const reactionsById = new Map<string, PullRequestReaction[]>();
  const reviewUrls = new Map<string, string>();
  for (const node of [...(pr.comments?.nodes ?? []), ...(pr.reviews?.nodes ?? [])]) {
    const id = trimmed(node?.id);
    if (!id) continue;
    reactionsById.set(id, toReactions(node?.reactionGroups, viewer));
    const url = trimmed(node?.url);
    if (url) reviewUrls.set(id, url);
  }
  const dismissals = new Map<string, string>();
  for (const node of pr.reviewDismissals?.nodes ?? []) {
    const id = trimmed(node?.review?.id);
    const message = trimmed(node?.dismissalMessage);
    if (id && message) dismissals.set(id, message);
  }

  const reviewThreads: PullRequestReviewThread[] = [];
  let threadCommentCount = 0;
  let truncated = threadsCut;
  for (const page of pages) {
    for (const thread of page.data.repository.pullRequest.reviewThreads.nodes) {
      const id = trimmed(thread.id);
      const path = trimmed(thread.path);
      if (!id || !path || thread.comments.nodes.length === 0) continue;
      threadCommentCount += thread.comments.totalCount ?? thread.comments.nodes.length;
      if (thread.comments.pageInfo?.hasNextPage === true) truncated = true;
      reviewThreads.push({
        id,
        path,
        line: thread.line != null && thread.line > 0 ? thread.line : null,
        side: thread.diffSide?.toUpperCase() === "LEFT" ? "left" : "right",
        isResolved: thread.isResolved === true,
        isOutdated: thread.isOutdated === true,
        comments: thread.comments.nodes.map((c) => ({
          id: c.id,
          author: withAvatar(c.author),
          body: c.body ?? "",
          createdAt: c.createdAt,
          url: trimmed(c.url),
          reactions: toReactions(c.reactionGroups, viewer),
        })),
      });
    }
  }

  const issueComments: PullRequestComment[] = (conversation.comments ?? []).map((c) => ({
    id: c.id,
    kind: "issue-comment",
    author: withAvatar(c.author),
    body: c.body ?? "",
    createdAt: c.createdAt,
    url: trimmed(c.url),
    path: null,
    reviewState: null,
    reactions: reactionsById.get(c.id) ?? [],
  }));
  const reviews = (conversation.reviews ?? []).flatMap((r): PullRequestComment[] => {
    const submittedAt = trimmed(r.submittedAt);
    const reviewState = trimmed(r.state);
    const body = r.body ?? "";
    if (!submittedAt || (!body.trim() && !VERDICT_STATES.has(reviewState?.toUpperCase() ?? ""))) {
      return [];
    }
    const emptyBody = !body.replace(/<!--[\s\S]*?-->/g, "").trim();
    return [
      {
        id: r.id,
        kind: "review",
        author: withAvatar(r.author),
        body:
          reviewState?.toUpperCase() === "DISMISSED" && emptyBody
            ? (dismissals.get(r.id) ?? body)
            : body,
        createdAt: submittedAt,
        url: reviewUrls.get(r.id) ?? null,
        path: null,
        reviewState,
        reactions: reactionsById.get(r.id) ?? [],
      },
    ];
  });
  const lineComments: PullRequestComment[] = reviewThreads.flatMap((t) =>
    t.comments.map((c) => ({
      ...c,
      kind: "review-comment" as const,
      path: t.path,
      reviewState: null,
    })),
  );

  const commits = (pr.commits?.nodes ?? []).flatMap((node): PullRequestCommit[] => {
    const c = node?.commit;
    const committedDate = trimmed(c?.committedDate);
    if (!c || !committedDate) return [];
    const entry: PullRequestCommit = {
      oid: c.oid,
      messageHeadline: c.messageHeadline ?? "",
      committedDate,
      authors: (c.authors?.nodes ?? []).flatMap((a) => {
        const login = trimmed(a?.user?.login) ?? trimmed(a?.name);
        return login ? [{ login, name: trimmed(a?.name), avatarUrl: trimmed(a?.avatarUrl) }] : [];
      }),
    };
    if (c.additions != null) entry.additions = c.additions;
    if (c.deletions != null) entry.deletions = c.deletions;
    return [entry];
  });

  return {
    author: withAvatar(pr.author),
    reviewers: toReviewers(pr.reviewRequests, pr.latestReviews),
    comments: [...issueComments, ...reviews, ...lineComments].toSorted((a, b) =>
      a.createdAt.localeCompare(b.createdAt),
    ),
    commentCount: issueComments.length + reviews.length + threadCommentCount,
    commentsTruncated: truncated,
    reviewThreads,
    commits,
    reactions: toReactions(pr.reactionGroups, viewer),
  };
}

export function filesToPatch(files: ChangedFile[]) {
  const sections: string[] = [];
  const omittedFileStats: PullRequestOmittedFileStat[] = [];
  for (const file of files) {
    const hunks = file.patch ?? "";
    const status = file.status?.trim().toLowerCase();
    if (!hunks && (file.additions ?? 0) + (file.deletions ?? 0) > 0) {
      omittedFileStats.push({
        path: file.filename,
        additions: file.additions ?? 0,
        deletions: file.deletions ?? 0,
      });
    }
    const oldPath =
      status === "renamed" ? (trimmed(file.previous_filename) ?? file.filename) : file.filename;
    const header = [
      `diff --git a/${oldPath} b/${file.filename}`,
      ...(status === "added" ? ["new file mode 100644"] : []),
      ...(status === "removed" ? ["deleted file mode 100644"] : []),
      ...(status === "renamed" ? [`rename from ${oldPath}`, `rename to ${file.filename}`] : []),
      `--- ${status === "added" ? "/dev/null" : `a/${oldPath}`}`,
      `+++ ${status === "removed" ? "/dev/null" : `b/${file.filename}`}`,
    ].join("\n");
    sections.push(hunks ? `${header}\n${hunks.replace(/\n?$/, "\n")}` : `${header}\n`);
  }
  return { patch: sections.join(""), truncated: omittedFileStats.length > 0, omittedFileStats };
}

export const REVIEW_EVENTS = {
  comment: "COMMENT",
  approve: "APPROVE",
  "request-changes": "REQUEST_CHANGES",
} satisfies Record<PullRequestReviewVerdict, string>;

export function toDraftThread({ path, position, body }: PullRequestReviewCommentDraft) {
  const anchor =
    position.kind === "added"
      ? { line: position.newLine, side: "RIGHT" as const }
      : position.kind === "deleted"
        ? { line: position.oldLine, side: "LEFT" as const }
        : position.side === "left"
          ? { line: position.oldLine, side: "LEFT" as const }
          : { line: position.newLine, side: "RIGHT" as const };
  return { path, ...anchor, body };
}

export function toReviewerCandidates(
  response: ReviewerCandidatesResponse,
): PullRequestReviewerCandidateList {
  const repo = response.data.repository;
  const author = trimmed(repo.pullRequest?.author?.login);
  const candidates = new Map<string, PullRequestReviewerCandidate>();
  for (const node of repo.pullRequest?.reviewRequests?.nodes ?? []) {
    const raw = node?.requestedReviewer;
    const slug = trimmed(raw?.slug);
    const id = slug ?? trimmed(raw?.login);
    if (!id) continue;
    const kind: PullRequestReviewerKind = slug ? "team" : "user";
    candidates.set(`${kind} ${id}`, {
      id,
      kind,
      login: id,
      name: trimmed(raw?.name),
      avatarUrl: trimmed(raw?.avatarUrl),
      isRequested: true,
    });
  }
  for (const node of repo.assignableUsers.nodes) {
    const login = trimmed(node?.login);
    if (!login || login === author || candidates.has(`user ${login}`)) continue;
    candidates.set(`user ${login}`, {
      id: login,
      kind: "user",
      login,
      name: trimmed(node?.name),
      avatarUrl: trimmed(node?.avatarUrl),
      isRequested: false,
    });
  }
  return {
    candidates: [...candidates.values()],
    truncated: repo.assignableUsers.pageInfo?.hasNextPage === true,
  };
}

export function reviewerRequestBody(reviewers: { id: string; kind: PullRequestReviewerKind }[]) {
  return JSON.stringify({
    reviewers: reviewers.filter((r) => r.kind === "user").map((r) => r.id),
    team_reviewers: reviewers.filter((r) => r.kind === "team").map((r) => r.id),
  });
}

export function subjectBelongs(response: SubjectScope) {
  const expected = response.data.repository?.pullRequest?.id ?? null;
  const node = response.data.node;
  const actual = node ? (node.pullRequest?.id ?? node.id) : null;
  return expected !== null && expected === actual;
}
