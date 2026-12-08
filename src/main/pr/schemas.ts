import { z } from "zod";

const o = z.object;
const opt = <T extends { [k: string]: z.core.$ZodType }>(f: T) => o(f).nullish();
const arr = z.array;
const str = z.string();
const num = z.number();
const bool = z.boolean();
const text = str.nullish();
const flag = bool.nullish();
const count = num.nullish();
const loginOpt = opt({ login: text });
const nodes = <T extends z.ZodType>(item: T) => opt({ nodes: arr(item.nullish()) });

const ActorSchema = o({ login: text, name: text, avatarUrl: text });
const actor = ActorSchema.nullish();
export type RawActor = z.infer<typeof actor>;

const ReactionGroupsSchema = arr(
  o({
    content: text,
    viewerHasReacted: flag,
    reactors: opt({ totalCount: count, nodes: arr(loginOpt).nullish() }),
  }),
).nullish();
export type RawReactionGroups = z.infer<typeof ReactionGroupsSchema>;

const ReviewRequestsSchema = nodes(o({ requestedReviewer: actor }));
const LatestReviewsSchema = nodes(o({ author: actor }));
export type RawReviewRequests = z.infer<typeof ReviewRequestsSchema>;
export type RawLatestReviews = z.infer<typeof LatestReviewsSchema>;

const CheckSchema = o({
  name: text,
  status: text,
  conclusion: text,
  title: text,
  detailsUrl: text,
  startedAt: text,
  completedAt: text,
  checkSuite: opt({ workflowRun: opt({ workflow: opt({ name: text }) }) }),
  context: text,
  state: text,
  description: text,
  targetUrl: text,
  createdAt: text,
});
export type RawCheck = z.infer<typeof CheckSchema>;

export const DetailResponseSchema = o({
  data: o({
    viewer: loginOpt,
    repository: o({
      nameWithOwner: str,
      mergeCommitAllowed: bool,
      squashMergeAllowed: bool,
      rebaseMergeAllowed: bool,
      viewerPermission: text,
      pullRequest: o({
        number: num,
        title: str,
        body: text,
        url: str,
        state: text,
        isDraft: flag,
        mergeable: text,
        additions: count,
        deletions: count,
        changedFiles: count,
        headRefName: str,
        baseRefName: str,
        createdAt: str,
        updatedAt: str,
        mergedAt: text,
        closedAt: text,
        headRepositoryOwner: loginOpt,
        author: actor,
        viewerCanUpdate: flag,
        viewerDidAuthor: flag,
        viewerCanUpdateBranch: flag,
        autoMergeRequest: opt({ enabledAt: text }),
        labels: nodes(o({ name: text, color: text })),
        reviewRequests: ReviewRequestsSchema,
        latestReviews: LatestReviewsSchema,
        commits: nodes(
          o({
            commit: o({
              statusCheckRollup: opt({ contexts: o({ nodes: arr(CheckSchema.nullish()) }) }),
            }),
          }),
        ),
      }),
    }),
  }),
});
export type DetailResponse = z.infer<typeof DetailResponseSchema>;

export const BaseComparisonSchema = o({
  data: o({
    repository: opt({
      pullRequest: opt({ baseRef: opt({ compare: opt({ behindBy: num }) }) }),
    }),
  }),
});

const ReactableSchema = o({
  id: text,
  author: actor,
  url: text,
  reactionGroups: ReactionGroupsSchema,
});

export const ActivityResponseSchema = o({
  data: o({
    viewer: loginOpt,
    repository: o({
      pullRequest: o({
        reviewThreads: o({
          pageInfo: opt({ hasNextPage: flag, endCursor: text }),
          nodes: arr(
            o({
              id: text,
              isResolved: flag,
              isOutdated: flag,
              path: text,
              line: count,
              diffSide: text,
              comments: o({
                totalCount: count,
                pageInfo: opt({ hasNextPage: flag }),
                nodes: arr(
                  o({
                    id: str,
                    author: actor,
                    body: text,
                    createdAt: str,
                    url: text,
                    reactionGroups: ReactionGroupsSchema,
                  }),
                ),
              }),
            }),
          ),
        }),
        author: actor,
        reactionGroups: ReactionGroupsSchema,
        comments: nodes(ReactableSchema),
        reviews: nodes(ReactableSchema),
        reviewRequests: ReviewRequestsSchema,
        latestReviews: LatestReviewsSchema,
        reviewDismissals: nodes(o({ dismissalMessage: text, review: opt({ id: text }) })),
        commits: nodes(
          o({
            commit: o({
              oid: str,
              messageHeadline: text,
              committedDate: text,
              additions: count,
              deletions: count,
              authors: nodes(o({ name: text, avatarUrl: text, user: loginOpt })),
            }),
          }),
        ),
      }),
    }),
  }),
});
export type ActivityResponse = z.infer<typeof ActivityResponseSchema>;

export const ConversationSchema = o({
  comments: arr(o({ id: str, author: actor, body: text, createdAt: str, url: text })).nullish(),
  reviews: arr(o({ id: str, author: actor, body: text, state: text, submittedAt: text })).nullish(),
});
export type Conversation = z.infer<typeof ConversationSchema>;

export const ReviewerCandidatesSchema = o({
  data: o({
    repository: o({
      assignableUsers: o({ pageInfo: opt({ hasNextPage: flag }), nodes: arr(actor) }),
      pullRequest: opt({
        author: actor,
        reviewRequests: nodes(
          o({ requestedReviewer: ActorSchema.extend({ slug: text }).nullish() }),
        ),
      }),
    }),
  }),
});
export type ReviewerCandidatesResponse = z.infer<typeof ReviewerCandidatesSchema>;

export const PullRequestIdSchema = o({
  data: o({ repository: o({ pullRequest: o({ id: str }) }) }),
});

export const SubjectScopeSchema = o({
  data: o({
    repository: opt({ pullRequest: opt({ id: str }) }),
    node: opt({ id: str, pullRequest: opt({ id: str }) }),
  }),
});
export type SubjectScope = z.infer<typeof SubjectScopeSchema>;

export const FilesSchema = arr(
  o({
    filename: str,
    status: text,
    previous_filename: text,
    patch: text,
    additions: count,
    deletions: count,
  }),
);
export type ChangedFile = z.infer<typeof FilesSchema>[number];
