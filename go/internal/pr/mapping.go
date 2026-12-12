package pr

import (
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// src/main/pr/mapping.ts: from GitHub's answers to what the page shows.

// trimmed is the text without the whitespace around it, or nil when nothing is left.
func trimmed(value *string) *string {
	if value == nil {
		return nil
	}
	if text := jsfmt.Trim(*value); text != "" {
		return &text
	}
	return nil
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func upper(value *string) string {
	return strings.ToUpper(jsfmt.Trim(text(value)))
}

func toActor(raw *rawActor) *Actor {
	if raw == nil {
		return nil
	}
	login := trimmed(raw.Login)
	if login == nil {
		return nil
	}
	return &Actor{Login: *login, Name: trimmed(raw.Name), AvatarURL: trimmed(raw.AvatarURL)}
}

var avatarLoginRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)

// loginAvatarURL is GitHub's avatar for a login, for when the API gave none.
func loginAvatarURL(login string) *string {
	if !avatarLoginRe.MatchString(login) {
		return nil
	}
	url := "https://github.com/" + login + ".png?size=80"
	return &url
}

var reactionNames = [][2]string{
	{"THUMBS_UP", "thumbs-up"},
	{"THUMBS_DOWN", "thumbs-down"},
	{"LAUGH", "laugh"},
	{"HOORAY", "hooray"},
	{"CONFUSED", "confused"},
	{"HEART", "heart"},
	{"ROCKET", "rocket"},
	{"EYES", "eyes"},
}

// gitHubReactionContent is GitHub's name for one of the page's reactions.
func gitHubReactionContent(content string) string {
	for _, pair := range reactionNames {
		if pair[1] == content {
			return pair[0]
		}
	}
	return "THUMBS_UP"
}

func reactionFromGitHub(content string) (string, bool) {
	for _, pair := range reactionNames {
		if pair[0] == content {
			return pair[1], true
		}
	}
	return "", false
}

// toReactions drops the groups nobody is in and the kinds the page does not know, and leaves the
// viewer out of who reacted (the page says "you" from viewerHasReacted).
func toReactions(groups []rawReactionGroup, viewer *string) []Reaction {
	me := strings.ToLower(text(viewer))
	reactions := []Reaction{}
	for _, group := range groups {
		content, known := reactionFromGitHub(upper(group.Content))
		if !known {
			continue
		}
		logins := []string{}
		var total *float64
		if group.Reactors != nil {
			total = group.Reactors.TotalCount
			for _, node := range group.Reactors.Nodes {
				if node == nil {
					continue
				}
				if login := trimmed(node.Login); login != nil {
					logins = append(logins, *login)
				}
			}
		}
		count := len(logins)
		if total != nil && int(*total) > count {
			count = int(*total)
		}
		if count <= 0 {
			continue
		}
		actors := logins
		if me != "" {
			actors = []string{}
			for _, login := range logins {
				if strings.ToLower(login) != me {
					actors = append(actors, login)
				}
			}
		}
		reactions = append(reactions, Reaction{
			Content:          content,
			Count:            count,
			Actors:           actors,
			ViewerHasReacted: group.ViewerHasReacted != nil && *group.ViewerHasReacted,
		})
	}
	return reactions
}

func toState(state, mergedAt *string) string {
	value := upper(state)
	if trimmed(mergedAt) != nil || value == "MERGED" {
		return "merged"
	}
	if value == "CLOSED" {
		return "closed"
	}
	return "open"
}

func toMergeability(value *string) string {
	switch upper(value) {
	case "MERGEABLE":
		return "mergeable"
	case "CONFLICTING":
		return "conflicting"
	}
	return "unknown"
}

var conclusionStatus = map[string]string{
	"SUCCESS":         "success",
	"FAILURE":         "failure",
	"ERROR":           "failure",
	"TIMED_OUT":       "failure",
	"STARTUP_FAILURE": "failure",
	"ACTION_REQUIRED": "failure",
	"CANCELLED":       "cancelled",
	"SKIPPED":         "skipped",
	"PENDING":         "pending",
	"EXPECTED":        "pending",
}

func toCheckStatus(raw *rawCheck) string {
	if status := upper(raw.Status); status != "" && status != "COMPLETED" {
		return "pending"
	}
	conclusion := raw.Conclusion
	if conclusion == nil {
		conclusion = raw.State
	}
	if status, known := conclusionStatus[upper(conclusion)]; known {
		return status
	}
	return "neutral"
}

// realTimestamp is a time GitHub really gave: gh prints Go's zero time for one it did not.
func realTimestamp(value *string) *string {
	at := trimmed(value)
	if at == nil || *at == "0001-01-01T00:00:00Z" {
		return nil
	}
	return at
}

func firstOf(values ...*string) *string {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

// toChecks keeps the newest run of each check, and names checks that share a name by their
// workflow.
func toChecks(raw []*rawCheck) []Check {
	type key struct {
		hasWorkflow    bool
		workflow, name string
	}
	type entry struct {
		check    Check
		workflow *string
		at       *string
	}
	var order []key
	newest := map[key]*entry{}
	for _, node := range raw {
		if node == nil {
			continue
		}
		name := firstOf(trimmed(node.Name), trimmed(node.Context))
		if name == nil {
			continue
		}
		var workflow *string
		if node.CheckSuite != nil && node.CheckSuite.WorkflowRun != nil && node.CheckSuite.WorkflowRun.Workflow != nil {
			workflow = trimmed(node.CheckSuite.WorkflowRun.Workflow.Name)
		}
		at := firstOf(realTimestamp(node.CompletedAt), realTimestamp(node.StartedAt), realTimestamp(node.CreatedAt))
		k := key{workflow != nil, text(workflow), *name}
		kept, seen := newest[k]
		replace := !seen
		if seen {
			if at == nil {
				replace = kept.at == nil
			} else {
				replace = kept.at == nil || *at >= *kept.at
			}
		}
		if !replace {
			continue
		}
		if !seen {
			order = append(order, k)
		}
		newest[k] = &entry{
			check: Check{
				Name:        *name,
				Status:      toCheckStatus(node),
				Description: firstOf(trimmed(node.Title), trimmed(node.Description)),
				URL:         firstOf(trimmed(node.DetailsURL), trimmed(node.TargetURL)),
			},
			workflow: workflow,
			at:       at,
		}
	}
	counts := map[string]int{}
	for _, k := range order {
		counts[newest[k].check.Name]++
	}
	checks := []Check{}
	for _, k := range order {
		survivor := newest[k]
		check := survivor.check
		if survivor.workflow != nil && counts[check.Name] > 1 {
			check.Name = *survivor.workflow + " / " + check.Name
		}
		checks = append(checks, check)
	}
	return checks
}

// toReviewers lists who was asked for a review, then who gave one, each once.
func toReviewers(requests *nodesOf[rawReviewRequest], latest *nodesOf[rawLatestReview]) []Actor {
	var raw []*rawActor
	if requests != nil {
		for _, node := range requests.Nodes {
			if node != nil {
				raw = append(raw, node.RequestedReviewer)
			}
		}
	}
	if latest != nil {
		for _, node := range latest.Nodes {
			if node != nil {
				raw = append(raw, node.Author)
			}
		}
	}
	reviewers := []Actor{}
	seen := map[string]bool{}
	for _, one := range raw {
		if person := toActor(one); person != nil && !seen[person.Login] {
			seen[person.Login] = true
			reviewers = append(reviewers, *person)
		}
	}
	return reviewers
}

// viewerAccess is what GitHub says the signed-in user is to a pull request.
type viewerAccess struct {
	canWrite        bool
	canUpdate       bool
	didAuthor       bool
	canUpdateBranch bool
}

func toViewerPermissions(access viewerAccess) ViewerPermissions {
	actions := []string{}
	if access.canWrite {
		actions = append(actions, "merge", "enable-auto-merge", "disable-auto-merge")
	}
	if access.canUpdate {
		actions = append(actions, "ready", "draft", "close", "reopen")
	}
	if access.canUpdateBranch {
		actions = append(actions, "update-branch")
	}
	permissions := ViewerPermissions{
		Actions:          actions,
		Comment:          true,
		Resolve:          access.canWrite || access.didAuthor,
		Verdicts:         []string{"comment", "approve", "request-changes"},
		RequestReviewers: access.canWrite,
	}
	if access.didAuthor {
		permissions.Verdicts = []string{"comment"}
	}
	if access.canUpdateBranch {
		permissions.UpdateMethods = []string{"merge", "rebase"}
	}
	return permissions
}

// comparisonHeadRef is the head to compare the base with, owner:branch, for an open pull request
// whose head repository still exists. Empty otherwise.
func comparisonHeadRef(response *detailResponse) string {
	pr := &response.Data.Repository.PullRequest
	if pr.HeadRepositoryOwner == nil {
		return ""
	}
	owner := trimmed(pr.HeadRepositoryOwner.Login)
	if owner == nil || toState(pr.State, pr.MergedAt) != "open" {
		return ""
	}
	return *owner + ":" + pr.HeadRefName
}

func count(value *float64) int {
	if value == nil {
		return 0
	}
	return int(*value)
}

// toPullRequestDetail reads a pull request's detail off one GraphQL answer. behindBy is how far
// the head is behind its base, or nil when that could not be told.
func toPullRequestDetail(response *detailResponse, workspaceRoot string, behindBy *int) Detail {
	repo := &response.Data.Repository
	pr := &repo.PullRequest
	role := upper(repo.ViewerPermission)
	labels := []Label{}
	if pr.Labels != nil {
		for _, label := range pr.Labels.Nodes {
			if label == nil {
				continue
			}
			if name := trimmed(label.Name); name != nil {
				labels = append(labels, Label{Name: *name, Color: trimmed(label.Color)})
			}
		}
	}
	var checks []*rawCheck
	if pr.Commits != nil {
		for _, node := range pr.Commits.Nodes {
			if node != nil && node.Commit.StatusCheckRollup != nil {
				checks = append(checks, node.Commit.StatusCheckRollup.Contexts.Nodes...)
			}
		}
	}
	comparison := "unknown"
	if behindBy != nil {
		comparison = "up-to-date"
		if *behindBy > 0 {
			comparison = "behind"
		}
	}
	detail := Detail{
		Provider: "github",
		ViewerPermissions: toViewerPermissions(viewerAccess{
			canWrite:        role == "ADMIN" || role == "MAINTAIN" || role == "WRITE",
			canUpdate:       pr.ViewerCanUpdate == nil || *pr.ViewerCanUpdate,
			didAuthor:       pr.ViewerDidAuthor != nil && *pr.ViewerDidAuthor,
			canUpdateBranch: pr.ViewerCanUpdateBr != nil && *pr.ViewerCanUpdateBr,
		}),
		WorkspaceRoot: workspaceRoot,
		Repository:    repo.NameWithOwner,
		Number:        int(pr.Number),
		Title:         pr.Title,
		Body:          text(pr.Body),
		URL:           pr.URL,
		Author:        toActor(pr.Author),
		State:         toState(pr.State, pr.MergedAt),
		IsDraft:       pr.IsDraft != nil && *pr.IsDraft,
		Mergeability:  toMergeability(pr.Mergeable),
		Additions:     count(pr.Additions),
		Deletions:     count(pr.Deletions),
		ChangedFiles:  count(pr.ChangedFiles),
		HeadBranch:    pr.HeadRefName,
		BaseBranch:    pr.BaseRefName,
		CreatedAt:     pr.CreatedAt,
		UpdatedAt:     pr.UpdatedAt,
		MergedAt:      trimmed(pr.MergedAt),
		ClosedAt:      trimmed(pr.ClosedAt),
		Reviewers:     toReviewers(pr.ReviewRequests, pr.LatestReviews),
		Labels:        labels,
		Checks:        toChecks(checks),
		MergeCapabilities: MergeCapabilities{
			Merge:  repo.MergeCommitAllowed,
			Squash: repo.SquashMergeAllowed,
			Rebase: repo.RebaseMergeAllowed,
		},
		BaseComparison:   comparison,
		AutoMergeEnabled: pr.AutoMergeRequest != nil,
		BehindBy:         behindBy,
	}
	if response.Data.Viewer != nil {
		detail.Viewer = trimmed(response.Data.Viewer.Login)
	}
	return detail
}

var (
	verdictStates = map[string]bool{"APPROVED": true, "CHANGES_REQUESTED": true, "DISMISSED": true}
	htmlCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
)

// toPullRequestActivity joins comments, review summaries and line comments into one
// conversation. pages are the pages of review threads that were read, and threadsCut says there
// were more.
func toPullRequestActivity(conversation *conversation, pages []*activityResponse, threadsCut bool) (Activity, error) {
	if len(pages) == 0 {
		return Activity{}, errors.New("No activity was read.")
	}
	first := pages[0]
	var viewer *string
	if first.Data.Viewer != nil {
		viewer = trimmed(first.Data.Viewer.Login)
	}
	pr := &first.Data.Repository.PullRequest

	// The avatars GitHub did give, by login, for the people `gh pr view` lists without one.
	avatars := map[string]string{}
	remember := func(raw *rawActor) {
		if raw == nil {
			return
		}
		login, avatar := trimmed(raw.Login), trimmed(raw.AvatarURL)
		if login != nil && avatar != nil {
			avatars[*login] = *avatar
		}
	}
	remember(pr.Author)
	if pr.Comments != nil {
		for _, node := range pr.Comments.Nodes {
			if node != nil {
				remember(node.Author)
			}
		}
	}
	if pr.ReviewRequests != nil {
		for _, node := range pr.ReviewRequests.Nodes {
			if node != nil {
				remember(node.RequestedReviewer)
			}
		}
	}
	if pr.LatestReviews != nil {
		for _, node := range pr.LatestReviews.Nodes {
			if node != nil {
				remember(node.Author)
			}
		}
	}
	for _, page := range pages {
		for _, thread := range page.Data.Repository.PullRequest.ReviewThreads.Nodes {
			for _, comment := range thread.Comments.Nodes {
				remember(comment.Author)
			}
		}
	}
	withAvatar := func(raw *rawActor) *Actor {
		person := toActor(raw)
		if person == nil || person.AvatarURL != nil {
			return person
		}
		if avatar, known := avatars[person.Login]; known {
			person.AvatarURL = &avatar
		} else {
			person.AvatarURL = loginAvatarURL(person.Login)
		}
		return person
	}

	reactionsByID := map[string][]Reaction{}
	reviewURLs := map[string]string{}
	var reactables []*rawReactable
	if pr.Comments != nil {
		reactables = append(reactables, pr.Comments.Nodes...)
	}
	if pr.Reviews != nil {
		reactables = append(reactables, pr.Reviews.Nodes...)
	}
	for _, node := range reactables {
		if node == nil {
			continue
		}
		id := trimmed(node.ID)
		if id == nil {
			continue
		}
		reactionsByID[*id] = toReactions(node.ReactionGroups, viewer)
		if url := trimmed(node.URL); url != nil {
			reviewURLs[*id] = *url
		}
	}
	dismissals := map[string]string{}
	if pr.ReviewDismissals != nil {
		for _, node := range pr.ReviewDismissals.Nodes {
			if node == nil || node.Review == nil {
				continue
			}
			id, message := trimmed(node.Review.ID), trimmed(node.DismissalMessage)
			if id != nil && message != nil {
				dismissals[*id] = *message
			}
		}
	}
	reactionsOf := func(id string) []Reaction {
		if reactions, known := reactionsByID[id]; known {
			return reactions
		}
		return []Reaction{}
	}

	reviewThreads := []ReviewThread{}
	threadCommentCount := 0
	truncated := threadsCut
	for _, page := range pages {
		for _, thread := range page.Data.Repository.PullRequest.ReviewThreads.Nodes {
			id, path := trimmed(thread.ID), trimmed(thread.Path)
			if id == nil || path == nil || len(thread.Comments.Nodes) == 0 {
				continue
			}
			if thread.Comments.TotalCount != nil {
				threadCommentCount += int(*thread.Comments.TotalCount)
			} else {
				threadCommentCount += len(thread.Comments.Nodes)
			}
			if info := thread.Comments.PageInfo; info != nil && info.HasNextPage != nil && *info.HasNextPage {
				truncated = true
			}
			var line *int
			if thread.Line != nil && *thread.Line > 0 {
				value := int(*thread.Line)
				line = &value
			}
			side := "right"
			if strings.ToUpper(text(thread.DiffSide)) == "LEFT" {
				side = "left"
			}
			comments := []ThreadComment{}
			for _, comment := range thread.Comments.Nodes {
				comments = append(comments, ThreadComment{
					ID:        comment.ID,
					Author:    withAvatar(comment.Author),
					Body:      text(comment.Body),
					CreatedAt: comment.CreatedAt,
					URL:       trimmed(comment.URL),
					Reactions: toReactions(comment.ReactionGroups, viewer),
				})
			}
			reviewThreads = append(reviewThreads, ReviewThread{
				ID:         *id,
				Path:       *path,
				Line:       line,
				Side:       side,
				IsResolved: thread.IsResolved != nil && *thread.IsResolved,
				IsOutdated: thread.IsOutdated != nil && *thread.IsOutdated,
				Comments:   comments,
			})
		}
	}

	all := []Comment{}
	issueComments := 0
	for _, comment := range conversation.Comments {
		issueComments++
		all = append(all, Comment{
			ThreadComment: ThreadComment{
				ID:        comment.ID,
				Author:    withAvatar(comment.Author),
				Body:      text(comment.Body),
				CreatedAt: comment.CreatedAt,
				URL:       trimmed(comment.URL),
				Reactions: reactionsOf(comment.ID),
			},
			Kind: "issue-comment",
		})
	}
	reviews := 0
	for _, review := range conversation.Reviews {
		submittedAt, reviewState := trimmed(review.SubmittedAt), trimmed(review.State)
		body := text(review.Body)
		state := strings.ToUpper(text(reviewState))
		// A review with nothing to say and no verdict is only the wrapper of its line comments.
		if submittedAt == nil || (jsfmt.Trim(body) == "" && !verdictStates[state]) {
			continue
		}
		if state == "DISMISSED" && jsfmt.Trim(htmlCommentRe.ReplaceAllString(body, "")) == "" {
			if message, known := dismissals[review.ID]; known {
				body = message
			}
		}
		var url *string
		if known, ok := reviewURLs[review.ID]; ok {
			url = &known
		}
		reviews++
		all = append(all, Comment{
			ThreadComment: ThreadComment{
				ID:        review.ID,
				Author:    withAvatar(review.Author),
				Body:      body,
				CreatedAt: *submittedAt,
				URL:       url,
				Reactions: reactionsOf(review.ID),
			},
			Kind:        "review",
			ReviewState: reviewState,
		})
	}
	for _, thread := range reviewThreads {
		for _, comment := range thread.Comments {
			path := thread.Path
			all = append(all, Comment{ThreadComment: comment, Kind: "review-comment", Path: &path})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].CreatedAt < all[j].CreatedAt })

	commits := []Commit{}
	if pr.Commits != nil {
		for _, node := range pr.Commits.Nodes {
			if node == nil {
				continue
			}
			commit := &node.Commit
			committedDate := trimmed(commit.CommittedDate)
			if committedDate == nil {
				continue
			}
			authors := []Actor{}
			if commit.Authors != nil {
				for _, author := range commit.Authors.Nodes {
					if author == nil {
						continue
					}
					var login *string
					if author.User != nil {
						login = trimmed(author.User.Login)
					}
					if login = firstOf(login, trimmed(author.Name)); login != nil {
						authors = append(authors, Actor{Login: *login, Name: trimmed(author.Name), AvatarURL: trimmed(author.AvatarURL)})
					}
				}
			}
			entry := Commit{
				OID:             commit.OID,
				MessageHeadline: text(commit.MessageHeadline),
				CommittedDate:   *committedDate,
				Authors:         authors,
			}
			if commit.Additions != nil {
				additions := int(*commit.Additions)
				entry.Additions = &additions
			}
			if commit.Deletions != nil {
				deletions := int(*commit.Deletions)
				entry.Deletions = &deletions
			}
			commits = append(commits, entry)
		}
	}

	return Activity{
		Author:            withAvatar(pr.Author),
		Reviewers:         toReviewers(pr.ReviewRequests, pr.LatestReviews),
		Comments:          all,
		CommentCount:      issueComments + reviews + threadCommentCount,
		CommentsTruncated: truncated,
		ReviewThreads:     reviewThreads,
		Commits:           commits,
		Reactions:         toReactions(pr.ReactionGroups, viewer),
	}, nil
}

// filesToPatch assembles the files API's hunks into a git patch. A file GitHub gave no hunks
// for, though it has changes, is listed in the omitted stats and makes the patch truncated.
func filesToPatch(files []changedFile) (patch string, truncated bool, omitted []OmittedFileStat) {
	var sections strings.Builder
	omitted = []OmittedFileStat{}
	for _, file := range files {
		hunks := text(file.Patch)
		status := strings.ToLower(jsfmt.Trim(text(file.Status)))
		if hunks == "" && count(file.Additions)+count(file.Deletions) > 0 {
			omitted = append(omitted, OmittedFileStat{
				Path:      file.Filename,
				Additions: count(file.Additions),
				Deletions: count(file.Deletions),
			})
		}
		oldPath := file.Filename
		if status == "renamed" {
			if previous := trimmed(file.PreviousFilename); previous != nil {
				oldPath = *previous
			}
		}
		header := []string{"diff --git a/" + oldPath + " b/" + file.Filename}
		switch status {
		case "added":
			header = append(header, "new file mode 100644")
		case "removed":
			header = append(header, "deleted file mode 100644")
		case "renamed":
			header = append(header, "rename from "+oldPath, "rename to "+file.Filename)
		}
		if status == "added" {
			header = append(header, "--- /dev/null")
		} else {
			header = append(header, "--- a/"+oldPath)
		}
		if status == "removed" {
			header = append(header, "+++ /dev/null")
		} else {
			header = append(header, "+++ b/"+file.Filename)
		}
		sections.WriteString(strings.Join(header, "\n"))
		sections.WriteString("\n")
		if hunks != "" {
			sections.WriteString(hunks)
			if !strings.HasSuffix(hunks, "\n") {
				sections.WriteString("\n")
			}
		}
	}
	return sections.String(), len(omitted) > 0, omitted
}

var reviewEvents = map[string]string{
	"comment":         "COMMENT",
	"approve":         "APPROVE",
	"request-changes": "REQUEST_CHANGES",
}

// draftThread is a line comment as GitHub's addPullRequestReview takes it.
type draftThread struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side"`
	Body string `json:"body"`
}

// toDraftThread pins a drafted line comment to the side its line is counted in.
func toDraftThread(draft ReviewCommentDraft) draftThread {
	position := draft.Position
	line, side := position.NewLine, "RIGHT"
	if position.Kind == "deleted" || (position.Kind != "added" && position.Side == "left") {
		line, side = position.OldLine, "LEFT"
	}
	return draftThread{Path: draft.Path, Line: line, Side: side, Body: draft.Body}
}

// toReviewerCandidates lists who is already asked first, then who else can be, never the author.
func toReviewerCandidates(response *reviewerCandidatesResponse) ReviewerCandidateList {
	repo := &response.Data.Repository
	var author *string
	candidates := []ReviewerCandidate{}
	index := map[string]int{}
	set := func(key string, candidate ReviewerCandidate) {
		if at, known := index[key]; known {
			candidates[at] = candidate
			return
		}
		index[key] = len(candidates)
		candidates = append(candidates, candidate)
	}
	if pr := repo.PullRequest; pr != nil {
		if pr.Author != nil {
			author = trimmed(pr.Author.Login)
		}
		if pr.ReviewRequests != nil {
			for _, node := range pr.ReviewRequests.Nodes {
				if node == nil || node.RequestedReviewer == nil {
					continue
				}
				raw := node.RequestedReviewer
				slug := trimmed(raw.Slug)
				id := firstOf(slug, trimmed(raw.Login))
				if id == nil {
					continue
				}
				kind := "user"
				if slug != nil {
					kind = "team"
				}
				set(kind+" "+*id, ReviewerCandidate{
					ID:          *id,
					Kind:        kind,
					Login:       *id,
					Name:        trimmed(raw.Name),
					AvatarURL:   trimmed(raw.AvatarURL),
					IsRequested: true,
				})
			}
		}
	}
	for _, node := range repo.AssignableUsers.Nodes {
		if node == nil {
			continue
		}
		login := trimmed(node.Login)
		if login == nil || (author != nil && *login == *author) {
			continue
		}
		if _, known := index["user "+*login]; known {
			continue
		}
		set("user "+*login, ReviewerCandidate{
			ID:        *login,
			Kind:      "user",
			Login:     *login,
			Name:      trimmed(node.Name),
			AvatarURL: trimmed(node.AvatarURL),
		})
	}
	info := repo.AssignableUsers.PageInfo
	return ReviewerCandidateList{
		Candidates: candidates,
		Truncated:  info != nil && info.HasNextPage != nil && *info.HasNextPage,
	}
}

// reviewerRequestBody is the body of a request for, or against, reviewers.
func reviewerRequestBody(reviewers []ReviewerRef) string {
	users, teams := []string{}, []string{}
	for _, reviewer := range reviewers {
		switch reviewer.Kind {
		case "user":
			users = append(users, reviewer.ID)
		case "team":
			teams = append(teams, reviewer.ID)
		}
	}
	return string(marshal(variables{{"reviewers", users}, {"team_reviewers", teams}}))
}

// subjectBelongs reports whether a comment or review hangs off the pull request it was named
// with, so a page cannot edit or react to another pull request's.
func subjectBelongs(response *subjectScope) bool {
	if response.Data.Repository == nil || response.Data.Repository.PullRequest == nil {
		return false
	}
	node := response.Data.Node
	if node == nil {
		return false
	}
	actual := node.ID
	if node.PullRequest != nil {
		actual = node.PullRequest.ID
	}
	return response.Data.Repository.PullRequest.ID == actual
}
