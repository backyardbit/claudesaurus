package pr

// The GraphQL queries and mutations of src/main/pr/queries.ts, byte for byte: a test compares
// them with what that file evaluates to.

const (
	actorFields    = "login avatarUrl ... on User { name }"
	reactionGroups = `reactionGroups { content viewerHasReacted reactors(first: 10) { totalCount nodes { ... on User { login } ... on Bot { login } ... on Organization { login } ... on Mannequin { login } } } }`
	reviewers      = `reviewRequests(first: 50) { nodes { requestedReviewer { ... on User { login name avatarUrl } ... on Bot { login avatarUrl } } } } latestReviews(first: 50) { nodes { author { ` + actorFields + ` } } }`
)

const detailQuery = `query($owner: String!, $name: String!, $number: Int!) {
  viewer { login }
  repository(owner: $owner, name: $name) {
    nameWithOwner mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed viewerPermission
    pullRequest(number: $number) {
      number title body url state isDraft mergeable additions deletions changedFiles
      headRefName baseRefName createdAt updatedAt mergedAt closedAt
      headRepositoryOwner { login }
      author { ` + actorFields + ` }
      viewerCanUpdate viewerDidAuthor viewerCanUpdateBranch
      autoMergeRequest { enabledAt }
      labels(first: 50) { nodes { name color } }
      ` + reviewers + `
      commits(last: 1) {
        nodes { commit { statusCheckRollup { contexts(first: 100) { nodes {
          ... on CheckRun { name status conclusion title detailsUrl startedAt completedAt checkSuite { workflowRun { workflow { name } } } }
          ... on StatusContext { context state description targetUrl createdAt }
        } } } } }
      }
    }
  }
}`

const baseComparisonQuery = `query($owner: String!, $name: String!, $number: Int!, $headRef: String!) {
  repository(owner: $owner, name: $name) { pullRequest(number: $number) { baseRef { compare(headRef: $headRef) { behindBy } } } }
}`

const activityQuery = `query($owner: String!, $name: String!, $number: Int!, $cursor: String) {
  viewer { login }
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      reviewThreads(first: 100, after: $cursor) {
        pageInfo { hasNextPage endCursor }
        nodes {
          id isResolved isOutdated path line diffSide
          comments(first: 100) { totalCount pageInfo { hasNextPage } nodes { id author { ` + actorFields + ` } body createdAt url ` + reactionGroups + ` } }
        }
      }
      author { ` + actorFields + ` }
      ` + reactionGroups + `
      comments(first: 100) { nodes { id author { ` + actorFields + ` } ` + reactionGroups + ` } }
      reviews(first: 100) { nodes { id url ` + reactionGroups + ` } }
      ` + reviewers + `
      reviewDismissals: timelineItems(itemTypes: [REVIEW_DISMISSED_EVENT], first: 100) {
        nodes { ... on ReviewDismissedEvent { dismissalMessage review { id } } }
      }
      commits(last: 100) {
        nodes { commit { oid messageHeadline committedDate additions deletions authors(first: 3) { nodes { name avatarUrl user { login } } } } }
      }
    }
  }
}`

const reviewerCandidatesQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    assignableUsers(first: 100) { pageInfo { hasNextPage } nodes { login name avatarUrl } }
    pullRequest(number: $number) {
      author { login }
      reviewRequests(first: 100) {
        nodes { requestedReviewer { ... on User { login name avatarUrl } ... on Team { slug name avatarUrl } ... on Bot { login avatarUrl } } }
      }
    }
  }
}`

const pullRequestIDQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) { pullRequest(number: $number) { id } }
}`

const subjectScopeQuery = `query($owner: String!, $name: String!, $number: Int!, $subjectId: ID!) {
  repository(owner: $owner, name: $name) { pullRequest(number: $number) { id } }
  node(id: $subjectId) {
    id
    ... on IssueComment { pullRequest { id } }
    ... on PullRequestReviewComment { pullRequest { id } }
    ... on PullRequestReview { pullRequest { id } }
  }
}`

const (
	addReaction         = `mutation($subjectId: ID!, $content: ReactionContent!) { addReaction(input: { subjectId: $subjectId, content: $content }) { reaction { content } } }`
	removeReaction      = `mutation($subjectId: ID!, $content: ReactionContent!) { removeReaction(input: { subjectId: $subjectId, content: $content }) { reaction { content } } }`
	resolveThread       = `mutation($threadId: ID!) { resolveReviewThread(input: { threadId: $threadId }) { thread { isResolved } } }`
	unresolveThread     = `mutation($threadId: ID!) { unresolveReviewThread(input: { threadId: $threadId }) { thread { isResolved } } }`
	replyToThread       = `mutation($threadId: ID!, $body: String!) { addPullRequestReviewThreadReply(input: { pullRequestReviewThreadId: $threadId, body: $body }) { comment { id } } }`
	updatePullRequest   = `mutation($pullRequestId: ID!, $title: String, $body: String) { updatePullRequest(input: { pullRequestId: $pullRequestId, title: $title, body: $body }) { pullRequest { id } } }`
	updateIssueComment  = `mutation($commentId: ID!, $body: String!) { updateIssueComment(input: { id: $commentId, body: $body }) { issueComment { id } } }`
	updateReviewComment = `mutation($commentId: ID!, $body: String!) { updatePullRequestReviewComment(input: { pullRequestReviewCommentId: $commentId, body: $body }) { pullRequestReviewComment { id } } }`
	addReview           = `mutation($pullRequestId: ID!, $event: PullRequestReviewEvent!, $body: String, $threads: [DraftPullRequestReviewThread!]) { addPullRequestReview(input: { pullRequestId: $pullRequestId, event: $event, body: $body, threads: $threads }) { pullRequestReview { id } } }`
)

// queries names each one as queries.ts exports it, for the comparison test.
var queries = map[string]string{
	"DETAIL_QUERY":              detailQuery,
	"BASE_COMPARISON_QUERY":     baseComparisonQuery,
	"ACTIVITY_QUERY":            activityQuery,
	"REVIEWER_CANDIDATES_QUERY": reviewerCandidatesQuery,
	"PULL_REQUEST_ID_QUERY":     pullRequestIDQuery,
	"SUBJECT_SCOPE_QUERY":       subjectScopeQuery,
	"ADD_REACTION":              addReaction,
	"REMOVE_REACTION":           removeReaction,
	"RESOLVE_THREAD":            resolveThread,
	"UNRESOLVE_THREAD":          unresolveThread,
	"REPLY_TO_THREAD":           replyToThread,
	"UPDATE_PULL_REQUEST":       updatePullRequest,
	"UPDATE_ISSUE_COMMENT":      updateIssueComment,
	"UPDATE_REVIEW_COMMENT":     updateReviewComment,
	"ADD_REVIEW":                addReview,
}
