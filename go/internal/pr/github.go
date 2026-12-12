package pr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// src/main/pr/github.ts: the calls the page makes, each as the gh commands it runs.

const (
	diffMaxBytes  = 8 * 1024 * 1024
	fileMaxBytes  = 1024 * 1024
	filesPageSize = 100
	threadPages   = 10
)

var (
	commitRe = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)
	cursorRe = regexp.MustCompile(`^[1-9][0-9]{0,6}$`)
)

func checkCommit(commit string) (string, error) {
	if !commitRe.MatchString(commit) {
		return "", fmt.Errorf("%q is not a commit sha.", commit)
	}
	return commit, nil
}

func cursorPage(cursor string) (int, error) {
	if !cursorRe.MatchString(cursor) {
		return 0, errors.New("That diff cursor is not one GitHub gave.")
	}
	return strconv.Atoi(cursor)
}

// encodeURIComponent is JavaScript's: everything but letters, digits and -_.!~*'() is escaped.
func encodeURIComponent(text string) string {
	const hex = "0123456789ABCDEF"
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', strings.IndexByte("-_.!~*'()", c) >= 0:
			out.WriteByte(c)
		default:
			out.WriteByte('%')
			out.WriteByte(hex[c>>4])
			out.WriteByte(hex[c&0xf])
		}
	}
	return out.String()
}

// contentsPath is a file's path as the contents API takes it. A path that could climb out of
// the repository is refused.
func contentsPath(path string) (string, error) {
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("%q is not a file path in the repository.", path)
		}
		segments[i] = encodeURIComponent(segment)
	}
	return strings.Join(segments, "/"), nil
}

// actionArgs is the `gh pr` subcommand and flags for one of the header's actions.
func actionArgs(action string, mergeMethod, updateMethod *string) []string {
	method := "--merge"
	if mergeMethod != nil {
		method = "--" + *mergeMethod
	}
	switch action {
	case "merge":
		return []string{"merge", method}
	case "enable-auto-merge":
		return []string{"merge", "--auto", method}
	case "disable-auto-merge":
		return []string{"merge", "--disable-auto"}
	case "update-branch":
		if updateMethod != nil && *updateMethod == "rebase" {
			return []string{"update-branch", "--rebase"}
		}
		return []string{"update-branch"}
	case "draft":
		return []string{"ready", "--undo"}
	}
	return []string{action}
}

// GitHub answers the page's calls for the repository in Cwd.
type GitHub struct {
	// Cwd is the folder gh runs in, and the workspace root the page is told.
	Cwd string
	// Gh runs gh. Nil means RunGh.
	Gh RunGhFunc
}

// NewGitHub is the client for the checkout in cwd.
func NewGitHub(cwd string) *GitHub {
	return &GitHub{Cwd: cwd, Gh: RunGh}
}

func (g *GitHub) gh() RunGhFunc {
	if g.Gh == nil {
		return RunGh
	}
	return g.Gh
}

// target is a pull request the page named, checked.
type target struct {
	owner, name string
	number      int
	repository  string
}

// RefInput is the part of every call's input that names the pull request.
type RefInput struct {
	Repository string  `json:"repository"`
	Number     float64 `json:"number"`
}

func (r RefInput) target() (target, error) {
	owner, name, err := SplitRepository(r.Repository)
	if err != nil {
		return target{}, err
	}
	number, err := CheckNumber(r.Number)
	if err != nil {
		return target{}, err
	}
	return target{owner: owner, name: name, number: number, repository: r.Repository}, nil
}

func (t target) repoPath(sub string) string {
	return "repos/" + t.owner + "/" + t.name + "/" + sub
}

func (t target) prCmd(sub string, rest ...string) []string {
	return append([]string{"pr", sub, strconv.Itoa(t.number), "--repo", t.repository}, rest...)
}

func (t target) vars(more ...variable) variables {
	return append(variables{{"owner", t.owner}, {"name", t.name}, {"number", t.number}}, more...)
}

func (g *GitHub) gql(ctx context.Context, query string, vars variables, into any, what string) error {
	return graphql(ctx, g.gh(), g.Cwd, query, vars, into, what)
}

func (g *GitHub) write(ctx context.Context, query string, vars variables) error {
	return graphqlWrite(ctx, g.gh(), g.Cwd, query, vars)
}

func (g *GitHub) json(ctx context.Context, args []string, into any, what string) error {
	return ghJSON(ctx, g.gh(), g.Cwd, args, into, what, nil)
}

func (g *GitHub) pullRequestID(ctx context.Context, ref target) (string, error) {
	var response pullRequestID
	if err := g.gql(ctx, pullRequestIDQuery, ref.vars(), &response, "the pull request's id"); err != nil {
		return "", err
	}
	return response.Data.Repository.PullRequest.ID, nil
}

func (g *GitHub) requireSubject(ctx context.Context, ref target, subjectID string) error {
	var scope subjectScope
	if err := g.gql(ctx, subjectScopeQuery, ref.vars(variable{"subjectId", subjectID}), &scope, "where the comment belongs"); err != nil {
		return err
	}
	if !subjectBelongs(&scope) {
		return errors.New("That comment does not belong to this pull request.")
	}
	return nil
}

// filesPage reads one page of the changed files, of the pull request or of one commit, as a
// patch.
func (g *GitHub) filesPage(ctx context.Context, ref target, page int, commit string) (DiffResult, error) {
	paging := fmt.Sprintf("per_page=%d&page=%d", filesPageSize, page)
	args := []string{"api", ref.repoPath(fmt.Sprintf("pulls/%d/files?%s", ref.number, paging))}
	if commit != "" {
		args = []string{"api", ref.repoPath("commits/" + commit + "?" + paging), "--jq", ".files // []"}
	}
	output, err := g.gh()(ctx, args, RunOptions{Cwd: g.Cwd, MaxBytes: diffMaxBytes})
	if err != nil {
		return DiffResult{}, err
	}
	if output.Truncated {
		return DiffResult{}, fmt.Errorf("Page %d of the changed files is too large to read.", page)
	}
	var files []changedFile
	if err := decodeJSON(output.Stdout, &files, "the changed files"); err != nil {
		return DiffResult{}, err
	}
	patch, truncated, omitted := filesToPatch(files)
	result := DiffResult{Patch: patch, Truncated: truncated}
	if len(files) >= filesPageSize {
		next := strconv.Itoa(page + 1)
		result.NextCursor = &next
	}
	if len(omitted) > 0 {
		result.OmittedFileStats = omitted
	}
	return result, nil
}

// revisions is the two commits a diff is between: for a commit, its first parent (nil for a root
// commit) and itself; for the pull request, the merge base and the head.
func (g *GitHub) revisions(ctx context.Context, ref target, commit string) (old *string, head string, err error) {
	var read revisions
	if commit != "" {
		err = g.json(ctx, []string{"api", ref.repoPath("commits/" + commit), "--jq", "{base: .parents[0].sha, head: .sha}"}, &read, "the commit's revisions")
		if err != nil {
			return nil, "", err
		}
		head, err = checkCommit(read.Head)
		return read.Base, head, err
	}
	err = g.json(ctx, []string{"api", ref.repoPath(fmt.Sprintf("pulls/%d", ref.number)), "--jq", "{base: .base.sha, head: .head.sha}"}, &read, "the pull request's revisions")
	if err != nil {
		return nil, "", err
	}
	if head, err = checkCommit(read.Head); err != nil {
		return nil, "", err
	}
	base, err := checkCommit(text(read.Base))
	if err != nil {
		return nil, "", err
	}
	var merge mergeBase
	err = g.json(ctx, []string{"api", ref.repoPath("compare/" + base + "..." + head + "?per_page=1"), "--jq", "{base: .merge_base_commit.sha}"}, &merge, "the merge base")
	if err != nil {
		return nil, "", err
	}
	if base, err = checkCommit(merge.Base); err != nil {
		return nil, "", err
	}
	return &base, head, nil
}

func (g *GitHub) readFile(ctx context.Context, ref target, revision, path string) (string, error) {
	encoded, err := contentsPath(path)
	if err != nil {
		return "", err
	}
	output, err := g.gh()(ctx,
		[]string{"api", "-H", "Accept: application/vnd.github.raw+json", ref.repoPath("contents/" + encoded + "?ref=" + revision)},
		RunOptions{Cwd: g.Cwd, MaxBytes: fileMaxBytes},
	)
	if err != nil {
		return "", err
	}
	if output.Truncated {
		return "", fmt.Errorf("%s is over 1 MB, too large to expand.", path)
	}
	if bytes.IndexByte(output.Stdout, 0) >= 0 || !utf8.Valid(output.Stdout) {
		return "", fmt.Errorf("%s is a binary file, which cannot be expanded.", path)
	}
	// TextDecoder drops a byte order mark, so the page never saw one.
	return string(bytes.TrimPrefix(output.Stdout, []byte("\xef\xbb\xbf"))), nil
}

// Detail is the pull request's header and summary.
func (g *GitHub) Detail(ctx context.Context, input RefInput) (Detail, error) {
	ref, err := input.target()
	if err != nil {
		return Detail{}, err
	}
	var response detailResponse
	if err := g.gql(ctx, detailQuery, ref.vars(), &response, "the pull request"); err != nil {
		return Detail{}, err
	}
	// How far behind its base the head is. Not knowing is not a failure.
	var behindBy *int
	if headRef := comparisonHeadRef(&response); headRef != "" {
		var comparison baseComparison
		err := g.gql(ctx, baseComparisonQuery, ref.vars(variable{"headRef", headRef}), &comparison, "the base comparison")
		if repo := comparison.Data.Repository; err == nil && repo != nil && repo.PullRequest != nil &&
			repo.PullRequest.BaseRef != nil && repo.PullRequest.BaseRef.Compare != nil {
			if behind := repo.PullRequest.BaseRef.Compare.BehindBy; behind >= 0 {
				value := int(behind)
				behindBy = &value
			}
		}
	}
	return toPullRequestDetail(&response, g.Cwd, behindBy), nil
}

// Activity is the conversation, review threads and commits. Review threads are read a hundred
// at a time, up to ten pages.
func (g *GitHub) Activity(ctx context.Context, input RefInput) (Activity, error) {
	ref, err := input.target()
	if err != nil {
		return Activity{}, err
	}
	var talk conversation
	talkErr := make(chan error, 1)
	go func() {
		talkErr <- g.json(ctx, ref.prCmd("view", "--json", "comments,reviews"), &talk, "the conversation")
	}()

	var pages []*activityResponse
	var cursor *string
	var threadsErr error
	for {
		page := &activityResponse{}
		if threadsErr = g.gql(ctx, activityQuery, ref.vars(variable{"cursor", cursor}), page, "the review threads"); threadsErr != nil {
			break
		}
		pages = append(pages, page)
		cursor = nil
		if info := page.Data.Repository.PullRequest.ReviewThreads.PageInfo; info != nil && info.HasNextPage != nil && *info.HasNextPage {
			cursor = info.EndCursor
		}
		if cursor == nil || len(pages) >= threadPages {
			break
		}
	}
	if err := <-talkErr; err != nil {
		return Activity{}, err
	}
	if threadsErr != nil {
		return Activity{}, threadsErr
	}
	return toPullRequestActivity(&talk, pages, cursor != nil)
}

// DiffInput asks for the pull request's diff, one commit's, or a later page of either.
type DiffInput struct {
	RefInput
	Cursor *string `json:"cursor"`
	Commit *string `json:"commit"`
}

// Diff is the patch. The whole pull request's comes from `gh pr diff`; when that is too large or
// fails, and for a commit or a later page, it is assembled from the files API a page at a time.
func (g *GitHub) Diff(ctx context.Context, input DiffInput) (DiffResult, error) {
	ref, err := input.target()
	if err != nil {
		return DiffResult{}, err
	}
	commit := ""
	if input.Commit != nil {
		if commit, err = checkCommit(*input.Commit); err != nil {
			return DiffResult{}, err
		}
	}
	if input.Cursor != nil {
		page, err := cursorPage(*input.Cursor)
		if err != nil {
			return DiffResult{}, err
		}
		return g.filesPage(ctx, ref, page, commit)
	}
	if input.Commit != nil {
		return g.filesPage(ctx, ref, 1, commit)
	}
	output, err := g.gh()(ctx, ref.prCmd("diff", "--color", "never"), RunOptions{Cwd: g.Cwd, MaxBytes: diffMaxBytes})
	if err == nil && !output.Truncated {
		return DiffResult{Patch: string(output.Stdout), Truncated: false, NextCursor: nil}, nil
	}
	result, pageErr := g.filesPage(ctx, ref, 1, "")
	if pageErr != nil && err != nil {
		return DiffResult{}, err
	}
	return result, pageErr
}

// DiffFileContentsInput names a changed file to read both sides of.
type DiffFileContentsInput struct {
	RefInput
	Commit     *string `json:"commit"`
	ChangeType string  `json:"changeType"`
	OldPath    string  `json:"oldPath"`
	NewPath    string  `json:"newPath"`
}

// DiffFileContents is a changed file before and after, for expanding the context around a hunk.
func (g *GitHub) DiffFileContents(ctx context.Context, input DiffFileContentsInput) (FileContents, error) {
	ref, err := input.target()
	if err != nil {
		return FileContents{}, err
	}
	commit := ""
	if input.Commit != nil {
		if commit, err = checkCommit(*input.Commit); err != nil {
			return FileContents{}, err
		}
	}
	old, head, err := g.revisions(ctx, ref, commit)
	if err != nil {
		return FileContents{}, err
	}
	if old == nil && input.ChangeType != "new" {
		return FileContents{}, errors.New("This commit has no parent to compare the file against.")
	}
	readOld := input.ChangeType != "new" && old != nil
	oldRevision := ""
	if readOld {
		if oldRevision, err = checkCommit(*old); err != nil {
			return FileContents{}, err
		}
	}
	type read struct {
		contents string
		err      error
	}
	oldRead := make(chan read, 1)
	go func() {
		if !readOld {
			oldRead <- read{}
			return
		}
		contents, err := g.readFile(ctx, ref, oldRevision, input.OldPath)
		oldRead <- read{contents, err}
	}()
	var contents FileContents
	var newErr error
	if input.ChangeType != "deleted" {
		contents.NewContents, newErr = g.readFile(ctx, ref, head, input.NewPath)
	}
	before := <-oldRead
	if before.err != nil {
		return FileContents{}, before.err
	}
	if newErr != nil {
		return FileContents{}, newErr
	}
	contents.OldContents = before.contents
	return contents, nil
}

// RunActionInput is one of the header's actions.
type RunActionInput struct {
	RefInput
	Action       string  `json:"action"`
	MergeMethod  *string `json:"mergeMethod"`
	UpdateMethod *string `json:"updateMethod"`
}

// RunAction merges, closes, reopens, marks ready or draft, updates the branch, or turns
// auto-merge on or off.
func (g *GitHub) RunAction(ctx context.Context, input RunActionInput) error {
	args := actionArgs(input.Action, input.MergeMethod, input.UpdateMethod)
	ref, err := input.target()
	if err != nil {
		return err
	}
	_, err = g.gh()(ctx, ref.prCmd(args[0], args[1:]...), RunOptions{Cwd: g.Cwd})
	return err
}

// CommentInput is a comment for the conversation.
type CommentInput struct {
	RefInput
	Body string `json:"body"`
}

// Comment adds a comment to the conversation.
func (g *GitHub) Comment(ctx context.Context, input CommentInput) error {
	ref, err := input.target()
	if err != nil {
		return err
	}
	_, err = g.gh()(ctx, ref.prCmd("comment", "--body-file", "-"), RunOptions{Cwd: g.Cwd, Stdin: &input.Body})
	return err
}

// UpdateInput is a new title, a new description, or both.
type UpdateInput struct {
	RefInput
	Title *string `json:"title"`
	Body  *string `json:"body"`
}

// Update changes the pull request's title or description.
func (g *GitHub) Update(ctx context.Context, input UpdateInput) error {
	ref, err := input.target()
	if err != nil {
		return err
	}
	id, err := g.pullRequestID(ctx, ref)
	if err != nil {
		return err
	}
	vars := variables{{"pullRequestId", id}}
	if input.Title != nil {
		vars = append(vars, variable{"title", *input.Title})
	}
	if input.Body != nil {
		vars = append(vars, variable{"body", *input.Body})
	}
	return g.write(ctx, updatePullRequest, vars)
}

// UpdateCommentInput is an edit to one of the viewer's own comments.
type UpdateCommentInput struct {
	RefInput
	CommentID string `json:"commentId"`
	Kind      string `json:"kind"`
	Body      string `json:"body"`
}

// UpdateComment edits a comment, once it is known to belong to this pull request.
func (g *GitHub) UpdateComment(ctx context.Context, input UpdateCommentInput) error {
	ref, err := input.target()
	if err != nil {
		return err
	}
	if err := g.requireSubject(ctx, ref, input.CommentID); err != nil {
		return err
	}
	query := updateReviewComment
	if input.Kind == "issue-comment" {
		query = updateIssueComment
	}
	return g.write(ctx, query, variables{{"commentId", input.CommentID}, {"body", input.Body}})
}

// SubmitReviewInput is a pending review: a verdict, a summary and the drafted line comments.
type SubmitReviewInput struct {
	RefInput
	Verdict  string               `json:"verdict"`
	Body     string               `json:"body"`
	Comments []ReviewCommentDraft `json:"comments"`
}

// SubmitReview submits a review as a comment, an approval or a change request.
func (g *GitHub) SubmitReview(ctx context.Context, input SubmitReviewInput) error {
	ref, err := input.target()
	if err != nil {
		return err
	}
	id, err := g.pullRequestID(ctx, ref)
	if err != nil {
		return err
	}
	threads := make([]draftThread, len(input.Comments))
	for i, comment := range input.Comments {
		threads[i] = toDraftThread(comment)
	}
	vars := variables{{"pullRequestId", id}}
	// An unknown verdict has no event, and GitHub refuses the review, as it did before.
	if event, known := reviewEvents[input.Verdict]; known {
		vars = append(vars, variable{"event", event})
	}
	vars = append(vars, variable{"threads", threads})
	if jsfmt.Trim(input.Body) != "" {
		vars = append(vars, variable{"body", input.Body})
	}
	return g.write(ctx, addReview, vars)
}

// ReplyToThreadInput is a reply in a review thread.
type ReplyToThreadInput struct {
	RefInput
	ThreadID string `json:"threadId"`
	Body     string `json:"body"`
}

// ReplyToThread adds a reply to a review thread.
func (g *GitHub) ReplyToThread(ctx context.Context, input ReplyToThreadInput) error {
	if _, err := input.target(); err != nil {
		return err
	}
	return g.write(ctx, replyToThread, variables{{"threadId", input.ThreadID}, {"body", input.Body}})
}

// SetThreadResolutionInput resolves a review thread or opens it again.
type SetThreadResolutionInput struct {
	RefInput
	ThreadID string `json:"threadId"`
	Resolved bool   `json:"resolved"`
}

// SetThreadResolution resolves or unresolves a review thread.
func (g *GitHub) SetThreadResolution(ctx context.Context, input SetThreadResolutionInput) error {
	if _, err := input.target(); err != nil {
		return err
	}
	query := unresolveThread
	if input.Resolved {
		query = resolveThread
	}
	return g.write(ctx, query, variables{{"threadId", input.ThreadID}})
}

// SetReactionInput adds or takes back a reaction, on a comment or, without a subject, on the
// pull request itself.
type SetReactionInput struct {
	RefInput
	SubjectID *string `json:"subjectId"`
	Content   string  `json:"content"`
	Reacted   bool    `json:"reacted"`
}

// SetReaction adds or removes the viewer's reaction.
func (g *GitHub) SetReaction(ctx context.Context, input SetReactionInput) error {
	ref, err := input.target()
	if err != nil {
		return err
	}
	var subjectID string
	if input.SubjectID == nil {
		if subjectID, err = g.pullRequestID(ctx, ref); err != nil {
			return err
		}
	} else {
		subjectID = *input.SubjectID
		if err := g.requireSubject(ctx, ref, subjectID); err != nil {
			return err
		}
	}
	query := removeReaction
	if input.Reacted {
		query = addReaction
	}
	return g.write(ctx, query, variables{{"subjectId", subjectID}, {"content", gitHubReactionContent(input.Content)}})
}

// ReviewerCandidates lists who can be asked for a review.
func (g *GitHub) ReviewerCandidates(ctx context.Context, input RefInput) (ReviewerCandidateList, error) {
	ref, err := input.target()
	if err != nil {
		return ReviewerCandidateList{}, err
	}
	var response reviewerCandidatesResponse
	if err := g.gql(ctx, reviewerCandidatesQuery, ref.vars(), &response, "the reviewers"); err != nil {
		return ReviewerCandidateList{}, err
	}
	return toReviewerCandidates(&response), nil
}

// RequestReviewersInput asks reviewers for a review, or stops asking them.
type RequestReviewersInput struct {
	RefInput
	Reviewers []ReviewerRef `json:"reviewers"`
	Requested bool          `json:"requested"`
}

// RequestReviewers requests reviews, or removes requests.
func (g *GitHub) RequestReviewers(ctx context.Context, input RequestReviewersInput) error {
	ref, err := input.target()
	if err != nil {
		return err
	}
	method := "DELETE"
	if input.Requested {
		method = "POST"
	}
	body := reviewerRequestBody(input.Reviewers)
	_, err = g.gh()(ctx,
		[]string{"api", "--method", method, ref.repoPath(fmt.Sprintf("pulls/%d/requested_reviewers", ref.number)), "--input", "-"},
		RunOptions{Cwd: g.Cwd, Stdin: &body},
	)
	return err
}

// Call runs one of Methods with the page's input and returns what the page gets back: a value
// for a read, nil for a write.
func (g *GitHub) Call(ctx context.Context, method string, input json.RawMessage) (any, error) {
	switch method {
	case "detail":
		return call(input, func(in RefInput) (any, error) { return g.Detail(ctx, in) })
	case "activity":
		return call(input, func(in RefInput) (any, error) { return g.Activity(ctx, in) })
	case "diff":
		return call(input, func(in DiffInput) (any, error) { return g.Diff(ctx, in) })
	case "diffFileContents":
		return call(input, func(in DiffFileContentsInput) (any, error) { return g.DiffFileContents(ctx, in) })
	case "runAction":
		return call(input, func(in RunActionInput) (any, error) { return nil, g.RunAction(ctx, in) })
	case "comment":
		return call(input, func(in CommentInput) (any, error) { return nil, g.Comment(ctx, in) })
	case "update":
		return call(input, func(in UpdateInput) (any, error) { return nil, g.Update(ctx, in) })
	case "updateComment":
		return call(input, func(in UpdateCommentInput) (any, error) { return nil, g.UpdateComment(ctx, in) })
	case "submitReview":
		return call(input, func(in SubmitReviewInput) (any, error) { return nil, g.SubmitReview(ctx, in) })
	case "replyToThread":
		return call(input, func(in ReplyToThreadInput) (any, error) { return nil, g.ReplyToThread(ctx, in) })
	case "setThreadResolution":
		return call(input, func(in SetThreadResolutionInput) (any, error) { return nil, g.SetThreadResolution(ctx, in) })
	case "setReaction":
		return call(input, func(in SetReactionInput) (any, error) { return nil, g.SetReaction(ctx, in) })
	case "reviewerCandidates":
		return call(input, func(in RefInput) (any, error) { return g.ReviewerCandidates(ctx, in) })
	case "requestReviewers":
		return call(input, func(in RequestReviewersInput) (any, error) { return nil, g.RequestReviewers(ctx, in) })
	}
	return nil, fmt.Errorf("Invalid option: expected one of %s", methodList())
}

func methodList() string {
	quoted := make([]string, len(Methods))
	for i, method := range Methods {
		quoted[i] = `"` + method + `"`
	}
	return strings.Join(quoted, "|")
}

// call reads the page's input as In and runs the method. An error's value is dropped, so a
// failed call never hands the page half an answer.
func call[In any](input json.RawMessage, run func(In) (any, error)) (any, error) {
	var in In
	if err := json.Unmarshal(input, &in); err != nil {
		return nil, fmt.Errorf("The viewer sent a request Claudesaurus cannot read: %s", err)
	}
	result, err := run(in)
	if err != nil {
		return nil, err
	}
	return result, nil
}
