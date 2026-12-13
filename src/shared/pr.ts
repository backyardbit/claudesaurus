export type PullRequestState = "open" | "closed" | "merged";
export type PullRequestMergeability = "mergeable" | "conflicting" | "unknown";
export type PullRequestMergeMethod = "merge" | "squash" | "rebase";
export type PullRequestUpdateMethod = "merge" | "rebase";
export type PullRequestBaseComparison = "up-to-date" | "behind" | "unknown";
export type PullRequestChecksState = "passing" | "failing" | "pending";
export type PullRequestDiffSide = "left" | "right";
export type PullRequestReviewVerdict = "comment" | "approve" | "request-changes";
export type PullRequestReviewerKind = "user" | "team";
export type PullRequestAction =
  | "merge"
  | "ready"
  | "draft"
  | "close"
  | "reopen"
  | "update-branch"
  | "enable-auto-merge"
  | "disable-auto-merge";
export type PullRequestCheckStatus =
  | "pending"
  | "success"
  | "failure"
  | "skipped"
  | "neutral"
  | "cancelled";
export type PullRequestReactionContent =
  | "thumbs-up"
  | "thumbs-down"
  | "laugh"
  | "hooray"
  | "confused"
  | "heart"
  | "rocket"
  | "eyes";

export type PullRequestRef = { repository: string; number: number };
export type PullRequestActor = { login: string; name: string | null; avatarUrl: string | null };
export type PullRequestLabel = { name: string; color: string | null };
export type PullRequestCheck = {
  name: string;
  status: PullRequestCheckStatus;
  description: string | null;
  url: string | null;
};
export type PullRequestReaction = {
  content: PullRequestReactionContent;
  count: number;
  actors: string[];
  viewerHasReacted: boolean;
};

export type PullRequestThreadComment = {
  id: string;
  author: PullRequestActor | null;
  body: string;
  createdAt: string;
  url: string | null;
  reactions?: PullRequestReaction[];
};

export type PullRequestComment = PullRequestThreadComment & {
  kind: "issue-comment" | "review-comment" | "review";
  path: string | null;
  reviewState: string | null;
};

export type PullRequestReviewThread = {
  id: string;
  path: string;
  line: number | null;
  side: PullRequestDiffSide;
  isResolved: boolean;
  isOutdated: boolean;
  comments: PullRequestThreadComment[];
};

export type PullRequestReviewerCandidate = PullRequestActor & {
  id: string;
  kind: PullRequestReviewerKind;
  isRequested: boolean;
};

export type PullRequestReviewerCandidateList = {
  candidates: PullRequestReviewerCandidate[];
  truncated: boolean;
};

export type PullRequestCommit = {
  oid: string;
  messageHeadline: string;
  committedDate: string;
  additions?: number;
  deletions?: number;
  authors?: PullRequestActor[];
};

export type PullRequestViewerPermissions = {
  actions: PullRequestAction[];
  comment: boolean;
  resolve: boolean;
  verdicts: PullRequestReviewVerdict[];
  requestReviewers: boolean;
  updateMethods?: PullRequestUpdateMethod[];
};

export type PullRequestDetail = PullRequestRef & {
  provider: "github";
  viewerPermissions: PullRequestViewerPermissions;
  workspaceRoot: string;
  title: string;
  body: string;
  url: string;
  author: PullRequestActor | null;
  state: PullRequestState;
  isDraft: boolean;
  mergeability: PullRequestMergeability;
  additions: number;
  deletions: number;
  changedFiles: number;
  headBranch: string;
  baseBranch: string;
  createdAt: string;
  updatedAt: string;
  mergedAt: string | null;
  closedAt: string | null;
  reviewers: PullRequestActor[];
  labels: PullRequestLabel[];
  checks: PullRequestCheck[];
  mergeCapabilities: { merge: boolean; squash: boolean; rebase: boolean };
  viewer?: string;
  baseComparison?: PullRequestBaseComparison;
  behindBy?: number;
  autoMergeEnabled?: boolean;
};

export type PullRequestActivity = {
  author?: PullRequestActor | null;
  reviewers?: PullRequestActor[];
  comments: PullRequestComment[];
  commentCount: number;
  commentsTruncated: boolean;
  reviewThreads: PullRequestReviewThread[];
  commits: PullRequestCommit[];
  reactions?: PullRequestReaction[];
};

export type PullRequestDetailView = PullRequestDetail &
  PullRequestActivity & { author: PullRequestActor | null; reviewers: PullRequestActor[] };

export type PullRequestOmittedFileStat = { path: string; additions: number; deletions: number };

export type PullRequestDiffResult = {
  patch: string;
  truncated: boolean;
  nextCursor: string | null;
  omittedFileStats?: PullRequestOmittedFileStat[];
};

export type PullRequestReviewPosition =
  | { kind: "added"; newLine: number }
  | { kind: "deleted"; oldLine: number }
  | { kind: "context"; oldLine: number; newLine: number; side: PullRequestDiffSide };

export type PullRequestReviewCommentDraft = {
  path: string;
  oldPath?: string;
  position: PullRequestReviewPosition;
  body: string;
};

export type PullRequestApi = {
  detail(input: PullRequestRef): PullRequestDetail;
  activity(input: PullRequestRef): PullRequestActivity;
  diff(input: PullRequestRef & { cursor?: string; commit?: string }): PullRequestDiffResult;
  diffFileContents(
    input: PullRequestRef & {
      commit?: string;
      changeType: "change" | "rename-pure" | "rename-changed" | "new" | "deleted";
      oldPath: string;
      newPath: string;
    },
  ): { oldContents: string; newContents: string };
  runAction(
    input: PullRequestRef & {
      action: PullRequestAction;
      mergeMethod?: PullRequestMergeMethod;
      updateMethod?: PullRequestUpdateMethod;
    },
  ): null;
  comment(input: PullRequestRef & { body: string }): null;
  update(input: PullRequestRef & { title?: string; body?: string }): null;
  updateComment(
    input: PullRequestRef & {
      commentId: string;
      kind: "issue-comment" | "review-comment";
      body: string;
    },
  ): null;
  submitReview(
    input: PullRequestRef & {
      verdict: PullRequestReviewVerdict;
      body: string;
      comments: PullRequestReviewCommentDraft[];
    },
  ): null;
  replyToThread(input: PullRequestRef & { threadId: string; body: string }): null;
  setThreadResolution(input: PullRequestRef & { threadId: string; resolved: boolean }): null;
  setReaction(
    input: PullRequestRef & {
      subjectId?: string;
      content: PullRequestReactionContent;
      reacted: boolean;
    },
  ): null;
  reviewerCandidates(input: PullRequestRef): PullRequestReviewerCandidateList;
  requestReviewers(
    input: PullRequestRef & {
      reviewers: { id: string; kind: PullRequestReviewerKind }[];
      requested: boolean;
    },
  ): null;
};

export type PullRequestMethod = keyof PullRequestApi;

export const PULL_REQUEST_METHODS = [
  "detail",
  "activity",
  "diff",
  "diffFileContents",
  "runAction",
  "comment",
  "update",
  "updateComment",
  "submitReview",
  "replyToThread",
  "setThreadResolution",
  "setReaction",
  "reviewerCandidates",
  "requestReviewers",
] as const satisfies readonly PullRequestMethod[];

export const PR_CHANNEL = "claudesaurus:pr";

export type PrContext = { reference: PullRequestRef; openedFromChat: boolean };
export type PrHandoff = {
  reference: PullRequestRef;
  prompt: string | null;
  checkout: "worktree" | "local" | null;
};
export type PrHandoffResult = {
  chat: "opened-from" | "new";
  cwd: string;
  branch: string | null;
  isOnPullRequestHead: boolean;
};

export type PrBridge = {
  target(): Promise<PrContext>;
  call<M extends PullRequestMethod>(
    method: M,
    input: Parameters<PullRequestApi[M]>[0],
  ): Promise<ReturnType<PullRequestApi[M]>>;
  handoff(input: PrHandoff): Promise<PrHandoffResult>;
  copy(text: string): void;
  quit(): void;
};

const GITHUB_PR_URL =
  /^https?:\/\/(?:www\.)?github\.com\/([A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\/[A-Za-z0-9._-]+)\/pull\/(\d+)(?:[/?#].*)?$/i;

export function parsePullRequestUrl(url: string): PullRequestRef | null {
  const match = GITHUB_PR_URL.exec(url.trim());
  if (!match) return null;
  const repository = match[1];
  const number = Number(match[2]);
  if (!repository || !Number.isSafeInteger(number) || number <= 0) return null;
  return { repository, number };
}
