package state

import (
	"fmt"
	"slices"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/pr"
)

var actionCopy = map[string][3]string{
	"merge":              {"Pull request merged", "Could not merge this pull request", "The host refused the merge. Check that you have write access, that the checks it requires have passed, and that the branch is not conflicting."},
	"ready":              {"Marked ready for review", "Could not mark this ready for review", "The host refused it. Check that you have write access to this repository."},
	"draft":              {"Converted to draft", "Could not convert this to a draft", "The host refused it. Check that you have write access to this repository."},
	"close":              {"Pull request closed", "Could not close this pull request", "The host refused it. Check that you have write access, or that you opened it."},
	"reopen":             {"Pull request reopened", "Could not reopen this pull request", "The host refused it. Check that you have write access, and that the branch still exists."},
	"update-branch":      {"Branch updated with the base branch", "Could not update this branch", "The host refused it. Check that you have write access to the branch — one from a fork also needs its author to allow edits from maintainers — and that it does not conflict with the base."},
	"enable-auto-merge":  {"Auto-merge turned on — merges as soon as this is ready, sooner if it already is", "Could not turn on auto-merge", "The host refused it. Check that this repository allows auto-merge, that you have write access, and that there is something left for it to wait on."},
	"disable-auto-merge": {"Auto-merge turned off", "Could not turn off auto-merge", "The host refused it. Check that you have write access, and that the merge has not already happened."},
}

type ReviewAction struct {
	Verdict, Label string
	Disabled       bool
}

type PRComment struct {
	pr.Comment
	Editable bool
	Finding  string
}

func (s *PRPage) summary(v *PRView) {
	threads := map[string]string{}
	for _, th := range s.Activity.ReviewThreads {
		for _, c := range th.Comments {
			threads[c.ID] = th.ID
		}
	}
	v.HiddenComments = max(0, len(s.Activity.Comments)-s.ShownComments)
	for _, c := range s.Activity.Comments[v.HiddenComments:] {
		row := PRComment{Comment: c, Editable: CanEditComment(v.Detail, c)}
		if (c.Kind == "review" || c.Kind == "review-comment") && !strings.EqualFold(value(c.ReviewState), "approved") {
			row.Finding = "finding:comment:" + c.ID
			if id := threads[c.ID]; id != "" {
				row.Finding = "finding:thread:" + id
			}
		}
		v.Comments = append(v.Comments, row)
	}
	if !s.OldestComments {
		slices.Reverse(v.Comments)
	}
	for _, k := range []string{"comment", "approve", "request-changes"} {
		if slices.Contains(s.Detail.ViewerPermissions.Verdicts, k) {
			label := map[string]string{"comment": "Comment", "approve": "Approve", "request-changes": "Request changes"}[k]
			v.Verdicts = append(v.Verdicts, ReviewAction{k, label, s.Pending["submitReview"] || k != "approve" && strings.TrimSpace(s.ReviewSummary) == "" && len(s.Comments) == 0})
		}
	}
}

func (s *PRPage) mutate(method string, args Input, done func(error)) {
	if s.Pending[method] {
		return
	}
	s.Pending[method] = true
	ref := s.Reference
	s.invoke(func(_ any, err error) {
		if s.Reference != ref {
			return
		}
		delete(s.Pending, method)
		s.Problem = reason(err)
		s.Toast = ""
		if done != nil {
			done(err)
		}
		if err == nil {
			s.Refresh()
		}
	}, "call", method, s.input(args))
}

func (s *PRPage) Action(action, updateMethod string) {
	if s.PendingAction != "" || !slices.Contains(s.Detail.ViewerPermissions.Actions, action) {
		return
	}
	switch action {
	case "merge", "close", "enable-auto-merge":
		s.Confirm = action
		return
	}
	s.perform(action, updateMethod)
}

func (s *PRPage) ConfirmAction(yes bool) {
	a := s.Confirm
	s.Confirm = ""
	if yes && a != "" && s.PendingAction == "" {
		s.perform(a, "")
	}
}

func (s *PRPage) perform(action, update string) {
	s.PendingAction = action
	args := Input{"action": action}
	if action == "merge" || action == "enable-auto-merge" {
		args["mergeMethod"] = s.View().MergeMethod
	}
	if update != "" {
		args["updateMethod"] = update
	}
	s.mutate("runAction", args, func(err error) {
		s.PendingAction = ""
		labels := actionCopy[action]
		if err != nil {
			s.Toast = labels[1]
			hint := labels[2]
			if update == "rebase" {
				hint = "The host refused it. A rebase stops at the first commit that does not apply cleanly; updating with a merge commit may still work."
			}
			s.Problem = ReadableFailure(reason(err), hint)
			return
		}
		s.Toast = labels[0]
		if action == "update-branch" {
			if s.Mounted["code"] {
				s.loadDiff("")
			}
			if s.ReviewerLoad.Loaded {
				s.Reviewers()
			}
		}
	})
}

func (s *PRPage) UpdateTitle(title string) {
	if title = strings.TrimSpace(title); title != "" && title != s.Detail.Title {
		s.mutate("update", Input{"title": title}, nil)
	}
}

func (s *PRPage) UpdateBody(body string) { s.mutate("update", Input{"body": body}, nil) }
func (s *PRPage) PostComment(body string) {
	if body = strings.TrimSpace(body); body != "" {
		s.mutate("comment", Input{"body": body}, nil)
	}
}

func (s *PRPage) EditComment(id, kind, body string) {
	s.mutate("updateComment", Input{"commentId": id, "kind": kind, "body": body}, nil)
}

func (s *PRPage) Reply(thread, body string) {
	if body = strings.TrimSpace(body); body != "" {
		s.mutate("replyToThread", Input{"threadId": thread, "body": body}, nil)
	}
}

func (s *PRPage) Resolve(thread string, on bool) {
	s.mutate("setThreadResolution", Input{"threadId": thread, "resolved": on}, nil)
}

func (s *PRPage) ToggleReviewer(c pr.ReviewerCandidate) {
	s.mutate("requestReviewers", Input{"reviewers": []pr.ReviewerRef{{ID: c.ID, Kind: c.Kind}}, "requested": !c.IsRequested}, func(err error) {
		if err == nil {
			s.Reviewers()
		}
	})
}

func (s *PRPage) AddComment(file DiffFile, sel LineRange, body string) bool {
	if !s.Detail.ViewerPermissions.Comment || s.Commit != "" {
		return false
	}
	d := file.Draft(sel, body)
	if d == nil || d.Body == "" {
		return false
	}
	s.sequence++
	s.Comments = append(s.Comments, PendingReview{s.sequence, *d})
	return true
}

func (s *PRPage) RemoveComment(id int) {
	s.Comments = slices.DeleteFunc(s.Comments, func(c PendingReview) bool { return c.ID == id })
}

func (s *PRPage) SubmitReview(verdict string) {
	if !slices.Contains(s.Detail.ViewerPermissions.Verdicts, verdict) || verdict != "approve" && strings.TrimSpace(s.ReviewSummary) == "" && len(s.Comments) == 0 {
		return
	}
	summary, seq := s.ReviewSummary, s.sequence
	drafts := []pr.ReviewCommentDraft{}
	for _, c := range s.Comments {
		drafts = append(drafts, c.ReviewCommentDraft)
	}
	s.mutate("submitReview", Input{"verdict": verdict, "body": summary, "comments": drafts}, func(err error) {
		if err != nil {
			s.Toast = "The review could not be submitted"
			return
		}
		s.Toast = map[string]string{"comment": "Review submitted", "approve": "Pull request approved", "request-changes": "Changes requested"}[verdict]
		s.Comments = slices.DeleteFunc(s.Comments, func(c PendingReview) bool { return c.ID <= seq })
		if s.ReviewSummary == summary {
			s.ReviewSummary = ""
		}
		s.ReviewOpen = false
	})
}

type ReactionView struct {
	pr.Reaction
	Emoji, Tooltip string
}

var emojis = [][2]string{{"thumbs-up", "👍"}, {"thumbs-down", "👎"}, {"laugh", "😄"}, {"hooray", "🎉"}, {"confused", "😕"}, {"heart", "❤️"}, {"rocket", "🚀"}, {"eyes", "👀"}}

func ReactionRows(a []pr.Reaction, pending map[string]bool) []ReactionView {
	var out []ReactionView
	for _, e := range emojis {
		r := pr.Reaction{Content: e[0]}
		for _, x := range a {
			if x.Content == e[0] {
				r = x
				break
			}
		}
		if on, ok := pending[r.Content]; ok && on != r.ViewerHasReacted {
			if on {
				r.Count++
			} else {
				r.Count--
			}
			r.ViewerHasReacted = on
		}
		if r.Count <= 0 {
			continue
		}
		names := slices.Clone(r.Actors)
		if r.ViewerHasReacted && len(names) < r.Count {
			names = append([]string{"You"}, names...)
		}
		names = names[:min(len(names), 3, r.Count)]
		if n := r.Count - len(names); n > 0 {
			word := "other" + plural(n)
			if len(names) == 0 {
				word = "people"
				if n == 1 {
					word = "person"
				}
			}
			names = append(names, fmt.Sprintf("%d %s", n, word))
		}
		joined := strings.Join(names, " and ")
		if n := len(names); n > 2 {
			joined = strings.Join(names[:n-1], ", ") + ", and " + names[n-1]
		}
		out = append(out, ReactionView{r, e[1], joined + " reacted with " + strings.ReplaceAll(r.Content, "-", " ") + " emoji"})
	}
	return out
}

func (s *PRPage) React(subject, content string, on bool) {
	args := Input{"content": content, "reacted": on}
	if subject != "" {
		args["subjectId"] = subject
	}
	if s.Reactions[subject] == nil {
		s.Reactions[subject] = map[string]bool{}
	}
	pending := s.Reactions[subject]
	pending[content] = on
	ref := s.Reference
	s.invoke(func(_ any, err error) {
		if ref != s.Reference {
			return
		}
		if err != nil {
			delete(pending, content)
			s.Toast = "The reaction could not be saved"
			return
		}
		s.Refresh()
	}, "call", "setReaction", s.input(args))
}

func (s *PRPage) Scroll(top, foldHeight, condensedHeight int) int {
	if foldHeight <= 0 {
		return top
	}
	if s.Condensed[s.Tab] {
		if top < 4 {
			s.Condensed[s.Tab] = false
		}
	} else if top > foldHeight+32 {
		s.Condensed[s.Tab] = true
		return top - foldHeight + condensedHeight
	}
	return top
}

func reactionsByID(a pr.Activity) map[string][]pr.Reaction {
	m := map[string][]pr.Reaction{"": a.Reactions}
	for _, c := range a.Comments {
		m[c.ID] = c.Reactions
	}
	for _, th := range a.ReviewThreads {
		for _, c := range th.Comments {
			m[c.ID] = c.Reactions
		}
	}
	return m
}

type LineSelection struct {
	FileKey string
	Range   LineRange
	Draft   *pr.ReviewCommentDraft
}

func (s *PRPage) ToggleFile(key string) { s.Toggle[key] = !s.Toggle[key] }
func (s *PRPage) ToggleFiles() {
	s.ExpandAll = s.View().AllFolded
	clear(s.Toggle)
}

func (s *PRPage) BeginComment(file DiffFile, sel LineRange) bool {
	if !s.Detail.ViewerPermissions.Comment || s.Commit != "" {
		return false
	}
	d := file.Draft(sel, "")
	if d == nil {
		return false
	}
	s.Selection = &LineSelection{file.Key, sel, d}
	return true
}

func (s *PRPage) FinishComment(body string, ask bool) bool {
	if s.Selection == nil || s.Selection.Draft == nil || strings.TrimSpace(body) == "" {
		return false
	}
	for _, file := range s.View().Files {
		if file.Key != s.Selection.FileKey {
			continue
		}
		if ask {
			s.AskLines(file, s.Selection.Range, body)
		} else if !s.AddComment(file, s.Selection.Range, body) {
			return false
		}
		s.Selection = nil
		return true
	}
	return false
}
