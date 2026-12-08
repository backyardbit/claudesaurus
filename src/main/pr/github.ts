import { z } from "zod";
import type {
  PullRequestAction,
  PullRequestApi,
  PullRequestDiffResult,
  PullRequestMergeMethod,
  PullRequestMethod,
  PullRequestUpdateMethod,
} from "../../shared/pr";
import { decodeJson, type GraphQlVariables, ghJson, graphql, graphqlWrite, runGh } from "./gh";
import {
  comparisonHeadRef,
  filesToPatch,
  gitHubReactionContent,
  REVIEW_EVENTS,
  reviewerRequestBody,
  subjectBelongs,
  toDraftThread,
  toPullRequestActivity,
  toPullRequestDetail,
  toReviewerCandidates,
} from "./mapping";
import * as Q from "./queries";
import {
  type ActivityResponse,
  ActivityResponseSchema,
  BaseComparisonSchema,
  ConversationSchema,
  DetailResponseSchema,
  FilesSchema,
  PullRequestIdSchema,
  ReviewerCandidatesSchema,
  SubjectScopeSchema,
} from "./schemas";
import { checkNumber, splitRepository } from "./target";

export { resolvePullRequestTarget } from "./target";

type GitHubPullRequests = {
  [M in PullRequestMethod]: (
    input: Parameters<PullRequestApi[M]>[0],
  ) => Promise<ReturnType<PullRequestApi[M]>>;
};

const DIFF_MAX_BYTES = 8 * 1024 * 1024;
const FILE_MAX_BYTES = 1024 * 1024;
const FILES_PAGE_SIZE = 100;
const THREAD_PAGES = 10;

const checkCommit = (commit: string) => {
  if (!/^[0-9a-f]{7,64}$/i.test(commit)) throw new Error(`"${commit}" is not a commit sha.`);
  return commit;
};

const cursorPage = (cursor: string) => {
  if (!/^[1-9][0-9]{0,6}$/.test(cursor))
    throw new Error("That diff cursor is not one GitHub gave.");
  return Number(cursor);
};

function contentsPath(path: string) {
  const segments = path.split("/");
  if (segments.some((s) => s === "" || s === "." || s === "..")) {
    throw new Error(`"${path}" is not a file path in the repository.`);
  }
  return segments.map(encodeURIComponent).join("/");
}

function actionArgs(
  action: PullRequestAction,
  mergeMethod?: PullRequestMergeMethod,
  updateMethod?: PullRequestUpdateMethod,
) {
  const method = `--${mergeMethod ?? "merge"}`;
  if (action === "merge") return ["merge", method];
  if (action === "enable-auto-merge") return ["merge", "--auto", method];
  if (action === "disable-auto-merge") return ["merge", "--disable-auto"];
  if (action === "update-branch") {
    return updateMethod === "rebase" ? ["update-branch", "--rebase"] : ["update-branch"];
  }
  return action === "draft" ? ["ready", "--undo"] : [action];
}

const RevisionsSchema = z.object({ base: z.string().nullable(), head: z.string() });
const MergeBaseSchema = z.object({ base: z.string() });

export function createGitHub({ cwd }: { cwd: string }): GitHubPullRequests {
  const gql = <S extends z.ZodType>(q: string, vars: GraphQlVariables, schema: S, what: string) =>
    graphql(cwd, q, vars, schema, what);
  const gqlNull = async (q: string, vars: GraphQlVariables) => {
    await graphqlWrite(cwd, q, vars);
    return null;
  };
  const json = <S extends z.ZodType>(args: string[], schema: S, what: string) =>
    ghJson(cwd, args, schema, what);
  const target = (input: { repository: string; number: number }) => ({
    ...splitRepository(input.repository),
    number: checkNumber(input.number),
    repository: input.repository,
  });
  type Target = ReturnType<typeof target>;
  const repoPath = (ref: Target, sub: string) => `repos/${ref.owner}/${ref.name}/${sub}`;
  const prCmd = (sub: string, ref: Target, ...rest: string[]) => [
    "pr",
    sub,
    String(ref.number),
    "--repo",
    ref.repository,
    ...rest,
  ];
  const refVars = ({ owner, name, number }: Target) => ({ owner, name, number });

  const pullRequestId = async (ref: Target) =>
    (await gql(Q.PULL_REQUEST_ID_QUERY, refVars(ref), PullRequestIdSchema, "the pull request's id"))
      .data.repository.pullRequest.id;

  async function requireSubject(ref: Target, subjectId: string) {
    const scope = await gql(
      Q.SUBJECT_SCOPE_QUERY,
      { ...refVars(ref), subjectId },
      SubjectScopeSchema,
      "where the comment belongs",
    );
    if (!subjectBelongs(scope))
      throw new Error("That comment does not belong to this pull request.");
  }

  async function filesPage(ref: Target, page: number, commit?: string) {
    const paging = `per_page=${FILES_PAGE_SIZE}&page=${page}`;
    const args = commit
      ? ["api", repoPath(ref, `commits/${commit}?${paging}`), "--jq", ".files // []"]
      : ["api", repoPath(ref, `pulls/${ref.number}/files?${paging}`)];
    const output = await runGh(args, { cwd, maxBytes: DIFF_MAX_BYTES });
    if (output.truncated)
      throw new Error(`Page ${page} of the changed files is too large to read.`);
    const files = decodeJson(FilesSchema, output.stdout.toString("utf8"), "the changed files");
    const { patch, truncated, omittedFileStats } = filesToPatch(files);
    const result: PullRequestDiffResult = {
      patch,
      truncated,
      nextCursor: files.length >= FILES_PAGE_SIZE ? String(page + 1) : null,
    };
    if (omittedFileStats.length > 0) result.omittedFileStats = omittedFileStats;
    return result;
  }

  async function revisions(ref: Target, commit?: string) {
    if (commit) {
      const read = await json(
        ["api", repoPath(ref, `commits/${commit}`), "--jq", "{base: .parents[0].sha, head: .sha}"],
        RevisionsSchema,
        "the commit's revisions",
      );
      return { old: read.base, new: checkCommit(read.head) };
    }
    const read = await json(
      ["api", repoPath(ref, `pulls/${ref.number}`), "--jq", "{base: .base.sha, head: .head.sha}"],
      RevisionsSchema,
      "the pull request's revisions",
    );
    const head = checkCommit(read.head);
    const mergeBase = await json(
      [
        "api",
        repoPath(ref, `compare/${checkCommit(read.base ?? "")}...${head}?per_page=1`),
        "--jq",
        "{base: .merge_base_commit.sha}",
      ],
      MergeBaseSchema,
      "the merge base",
    );
    return { old: checkCommit(mergeBase.base), new: head };
  }

  async function readFile(ref: Target, revision: string, path: string) {
    const output = await runGh(
      [
        "api",
        "-H",
        "Accept: application/vnd.github.raw+json",
        repoPath(ref, `contents/${contentsPath(path)}?ref=${revision}`),
      ],
      { cwd, maxBytes: FILE_MAX_BYTES },
    );
    if (output.truncated) throw new Error(`${path} is over 1 MB, too large to expand.`);
    const binary = new Error(`${path} is a binary file, which cannot be expanded.`);
    if (output.stdout.includes(0)) throw binary;
    try {
      return new TextDecoder("utf-8", { fatal: true }).decode(output.stdout);
    } catch {
      throw binary;
    }
  }

  return {
    async detail(input) {
      const ref = target(input);
      const response = await gql(
        Q.DETAIL_QUERY,
        refVars(ref),
        DetailResponseSchema,
        "the pull request",
      );
      const headRef = comparisonHeadRef(response);
      const behindBy =
        headRef === null
          ? null
          : await gql(
              Q.BASE_COMPARISON_QUERY,
              { ...refVars(ref), headRef },
              BaseComparisonSchema,
              "the base comparison",
            ).then(
              (r) => r.data.repository?.pullRequest?.baseRef?.compare?.behindBy ?? null,
              () => null,
            );
      return toPullRequestDetail(
        response,
        cwd,
        behindBy !== null && behindBy >= 0 ? behindBy : null,
      );
    },

    async activity(input) {
      const ref = target(input);
      const [conversation, threads] = await Promise.all([
        json(
          prCmd("view", ref, "--json", "comments,reviews"),
          ConversationSchema,
          "the conversation",
        ),
        (async () => {
          const pages: ActivityResponse[] = [];
          let cursor: string | null = null;
          do {
            const page: ActivityResponse = await gql(
              Q.ACTIVITY_QUERY,
              { ...refVars(ref), cursor },
              ActivityResponseSchema,
              "the review threads",
            );
            pages.push(page);
            const info = page.data.repository.pullRequest.reviewThreads.pageInfo;
            cursor = info?.hasNextPage === true ? (info.endCursor ?? null) : null;
          } while (cursor !== null && pages.length < THREAD_PAGES);
          return { pages, cut: cursor !== null };
        })(),
      ]);
      return toPullRequestActivity(conversation, threads.pages, threads.cut);
    },

    async diff(input) {
      const ref = target(input);
      const commit = input.commit === undefined ? undefined : checkCommit(input.commit);
      if (input.cursor !== undefined) return filesPage(ref, cursorPage(input.cursor), commit);
      if (commit !== undefined) return filesPage(ref, 1, commit);
      try {
        const output = await runGh(prCmd("diff", ref, "--color", "never"), {
          cwd,
          maxBytes: DIFF_MAX_BYTES,
        });
        return output.truncated
          ? filesPage(ref, 1)
          : { patch: output.stdout.toString("utf8"), truncated: false, nextCursor: null };
      } catch (error) {
        return filesPage(ref, 1).catch(() => Promise.reject(error));
      }
    },

    async diffFileContents(input) {
      const ref = target(input);
      const sides = await revisions(
        ref,
        input.commit === undefined ? undefined : checkCommit(input.commit),
      );
      if (sides.old === null && input.changeType !== "new") {
        throw new Error("This commit has no parent to compare the file against.");
      }
      const [oldContents, newContents] = await Promise.all([
        input.changeType === "new" || sides.old === null
          ? ""
          : readFile(ref, checkCommit(sides.old), input.oldPath),
        input.changeType === "deleted" ? "" : readFile(ref, sides.new, input.newPath),
      ]);
      return { oldContents, newContents };
    },

    async runAction(input) {
      const [sub = "", ...flags] = actionArgs(input.action, input.mergeMethod, input.updateMethod);
      await runGh(prCmd(sub, target(input), ...flags), { cwd });
      return null;
    },

    async comment(input) {
      await runGh(prCmd("comment", target(input), "--body-file", "-"), { cwd, stdin: input.body });
      return null;
    },

    async update(input) {
      const variables: GraphQlVariables = { pullRequestId: await pullRequestId(target(input)) };
      if (input.title !== undefined) variables.title = input.title;
      if (input.body !== undefined) variables.body = input.body;
      return gqlNull(Q.UPDATE_PULL_REQUEST, variables);
    },

    async updateComment(input) {
      await requireSubject(target(input), input.commentId);
      return gqlNull(
        input.kind === "issue-comment" ? Q.UPDATE_ISSUE_COMMENT : Q.UPDATE_REVIEW_COMMENT,
        { commentId: input.commentId, body: input.body },
      );
    },

    async submitReview(input) {
      const variables: GraphQlVariables = {
        pullRequestId: await pullRequestId(target(input)),
        event: REVIEW_EVENTS[input.verdict],
        threads: input.comments.map(toDraftThread),
      };
      if (input.body.trim()) variables.body = input.body;
      return gqlNull(Q.ADD_REVIEW, variables);
    },

    async replyToThread(input) {
      target(input);
      return gqlNull(Q.REPLY_TO_THREAD, { threadId: input.threadId, body: input.body });
    },

    async setThreadResolution(input) {
      target(input);
      return gqlNull(input.resolved ? Q.RESOLVE_THREAD : Q.UNRESOLVE_THREAD, {
        threadId: input.threadId,
      });
    },

    async setReaction(input) {
      const ref = target(input);
      const subjectId = input.subjectId === undefined ? await pullRequestId(ref) : input.subjectId;
      if (input.subjectId !== undefined) await requireSubject(ref, input.subjectId);
      return gqlNull(input.reacted ? Q.ADD_REACTION : Q.REMOVE_REACTION, {
        subjectId,
        content: gitHubReactionContent(input.content),
      });
    },

    async reviewerCandidates(input) {
      return toReviewerCandidates(
        await gql(
          Q.REVIEWER_CANDIDATES_QUERY,
          refVars(target(input)),
          ReviewerCandidatesSchema,
          "the reviewers",
        ),
      );
    },

    async requestReviewers(input) {
      const ref = target(input);
      await runGh(
        [
          "api",
          "--method",
          input.requested ? "POST" : "DELETE",
          repoPath(ref, `pulls/${ref.number}/requested_reviewers`),
          "--input",
          "-",
        ],
        { cwd, stdin: reviewerRequestBody(input.reviewers) },
      );
      return null;
    },
  };
}
