// Package pr ports the pull request viewer's main-process side: src/main/prViewer.ts,
// src/main/prIpc.ts, src/main/pr/ and the types of src/shared/pr.ts. It reads and writes GitHub
// through the gh CLI and answers the viewer's page.
//
// The page, the panes, the worktree pool and the resume protocol belong to other packages; the
// interfaces in viewer.go and ipc.go are where they plug in.
package pr

// The values the page gets. Their JSON is src/shared/pr.ts's, field for field: a pointer without
// omitempty is a field that is null when there is nothing, and one with omitempty is a field
// that is left out.

// Ref names a pull request.
type Ref struct {
	Repository string `json:"repository"`
	Number     int    `json:"number"`
}

// Actor is a person, bot or team on GitHub.
type Actor struct {
	Login     string  `json:"login"`
	Name      *string `json:"name"`
	AvatarURL *string `json:"avatarUrl"`
}

// Label is a pull request's label.
type Label struct {
	Name  string  `json:"name"`
	Color *string `json:"color"`
}

// Check is one check run or commit status: pending, success, failure, skipped, neutral or
// cancelled.
type Check struct {
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	Description *string `json:"description"`
	URL         *string `json:"url"`
}

// Reaction is one emoji's count on a comment or the pull request.
type Reaction struct {
	Content          string   `json:"content"`
	Count            int      `json:"count"`
	Actors           []string `json:"actors"`
	ViewerHasReacted bool     `json:"viewerHasReacted"`
}

// ThreadComment is a comment in a review thread.
type ThreadComment struct {
	ID        string     `json:"id"`
	Author    *Actor     `json:"author"`
	Body      string     `json:"body"`
	CreatedAt string     `json:"createdAt"`
	URL       *string    `json:"url"`
	Reactions []Reaction `json:"reactions"`
}

// Comment is an entry in the conversation: an issue comment, a review's summary or a line
// comment.
type Comment struct {
	ThreadComment
	Kind        string  `json:"kind"`
	Path        *string `json:"path"`
	ReviewState *string `json:"reviewState"`
}

// ReviewThread is a thread of comments on a line of the diff.
type ReviewThread struct {
	ID         string          `json:"id"`
	Path       string          `json:"path"`
	Line       *int            `json:"line"`
	Side       string          `json:"side"`
	IsResolved bool            `json:"isResolved"`
	IsOutdated bool            `json:"isOutdated"`
	Comments   []ThreadComment `json:"comments"`
}

// ReviewerCandidate is someone who can be asked for a review.
type ReviewerCandidate struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	Login       string  `json:"login"`
	Name        *string `json:"name"`
	AvatarURL   *string `json:"avatarUrl"`
	IsRequested bool    `json:"isRequested"`
}

// ReviewerCandidateList is who can be asked, and whether GitHub had more than it listed.
type ReviewerCandidateList struct {
	Candidates []ReviewerCandidate `json:"candidates"`
	Truncated  bool                `json:"truncated"`
}

// Commit is one commit of the pull request.
type Commit struct {
	OID             string  `json:"oid"`
	MessageHeadline string  `json:"messageHeadline"`
	CommittedDate   string  `json:"committedDate"`
	Additions       *int    `json:"additions,omitempty"`
	Deletions       *int    `json:"deletions,omitempty"`
	Authors         []Actor `json:"authors"`
}

// ViewerPermissions is what the signed-in user may do to the pull request.
type ViewerPermissions struct {
	Actions          []string `json:"actions"`
	Comment          bool     `json:"comment"`
	Resolve          bool     `json:"resolve"`
	Verdicts         []string `json:"verdicts"`
	RequestReviewers bool     `json:"requestReviewers"`
	UpdateMethods    []string `json:"updateMethods,omitempty"`
}

// MergeCapabilities is which merge methods the repository allows.
type MergeCapabilities struct {
	Merge  bool `json:"merge"`
	Squash bool `json:"squash"`
	Rebase bool `json:"rebase"`
}

// Detail is a pull request's header and summary.
type Detail struct {
	Provider          string            `json:"provider"`
	ViewerPermissions ViewerPermissions `json:"viewerPermissions"`
	WorkspaceRoot     string            `json:"workspaceRoot"`
	Repository        string            `json:"repository"`
	Number            int               `json:"number"`
	Title             string            `json:"title"`
	Body              string            `json:"body"`
	URL               string            `json:"url"`
	Author            *Actor            `json:"author"`
	State             string            `json:"state"`
	IsDraft           bool              `json:"isDraft"`
	Mergeability      string            `json:"mergeability"`
	Additions         int               `json:"additions"`
	Deletions         int               `json:"deletions"`
	ChangedFiles      int               `json:"changedFiles"`
	HeadBranch        string            `json:"headBranch"`
	BaseBranch        string            `json:"baseBranch"`
	CreatedAt         string            `json:"createdAt"`
	UpdatedAt         string            `json:"updatedAt"`
	MergedAt          *string           `json:"mergedAt"`
	ClosedAt          *string           `json:"closedAt"`
	Reviewers         []Actor           `json:"reviewers"`
	Labels            []Label           `json:"labels"`
	Checks            []Check           `json:"checks"`
	MergeCapabilities MergeCapabilities `json:"mergeCapabilities"`
	BaseComparison    string            `json:"baseComparison"`
	AutoMergeEnabled  bool              `json:"autoMergeEnabled"`
	Viewer            *string           `json:"viewer,omitempty"`
	BehindBy          *int              `json:"behindBy,omitempty"`
}

// Activity is a pull request's conversation, review threads and commits.
type Activity struct {
	Author            *Actor         `json:"author"`
	Reviewers         []Actor        `json:"reviewers"`
	Comments          []Comment      `json:"comments"`
	CommentCount      int            `json:"commentCount"`
	CommentsTruncated bool           `json:"commentsTruncated"`
	ReviewThreads     []ReviewThread `json:"reviewThreads"`
	Commits           []Commit       `json:"commits"`
	Reactions         []Reaction     `json:"reactions"`
}

// OmittedFileStat is a changed file GitHub gave no hunks for, such as a binary or a very large
// one.
type OmittedFileStat struct {
	Path      string `json:"path"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// DiffResult is a patch, or one page of it.
type DiffResult struct {
	Patch            string            `json:"patch"`
	Truncated        bool              `json:"truncated"`
	NextCursor       *string           `json:"nextCursor"`
	OmittedFileStats []OmittedFileStat `json:"omittedFileStats,omitempty"`
}

// FileContents is both sides of a changed file.
type FileContents struct {
	OldContents string `json:"oldContents"`
	NewContents string `json:"newContents"`
}

// ReviewPosition is where a drafted line comment sits: on an added line, a deleted one, or a
// context line seen from one side.
type ReviewPosition struct {
	Kind    string `json:"kind"`
	OldLine int    `json:"oldLine,omitempty"`
	NewLine int    `json:"newLine,omitempty"`
	Side    string `json:"side,omitempty"`
}

// ReviewCommentDraft is a line comment waiting in a pending review.
type ReviewCommentDraft struct {
	Path     string         `json:"path"`
	OldPath  *string        `json:"oldPath,omitempty"`
	Position ReviewPosition `json:"position"`
	Body     string         `json:"body"`
}

// ReviewerRef names a reviewer to request or to stop asking: a user's login or a team's slug.
type ReviewerRef struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// Methods are the calls the page may make, in src/shared/pr.ts's order.
var Methods = []string{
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
}

// Channel is the name of the page's channel to the main process.
const Channel = "claudesaurus:pr"

// Context is what the page learns about the window it is in.
type Context struct {
	Reference      Ref  `json:"reference"`
	OpenedFromChat bool `json:"openedFromChat"`
}

// HandoffResult is where a task the page handed to a chat went.
type HandoffResult struct {
	// Chat is "opened-from" when the task went to the chat that opened the viewer, and "new"
	// when a chat was opened for it.
	Chat                string  `json:"chat"`
	Cwd                 string  `json:"cwd"`
	Branch              *string `json:"branch"`
	IsOnPullRequestHead bool    `json:"isOnPullRequestHead"`
}
