package state

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/pr"
)

type PREvent struct {
	Kind, ID, At, Title, Body, URL, Path, ReviewState string
	Markdown                                          bool
	Actor                                             *pr.Actor
	Authors                                           []pr.Actor
	Additions, Deletions                              *int
	Reactions                                         []pr.Reaction
}

type PRRow struct {
	Kind   string
	Events []PREvent
}

func GroupTimeline(events []PREvent) []PRRow {
	var a []PRRow
	for _, e := range events {
		kind := "event"
		if e.Kind == "comment" || e.Kind == "review" {
			kind = "comments"
		}
		if n := len(a); n > 0 && kind == "comments" && a[n-1].Kind == kind {
			a[n-1].Events = append(a[n-1].Events, e)
		} else {
			a = append(a, PRRow{kind, []PREvent{e}})
		}
	}
	return a
}

var commentHTML = rx(`(?s)<!--.*?-->`)

func visibleBody(s string) string {
	if strings.TrimSpace(commentHTML.ReplaceAllString(s, "")) == "" {
		return ""
	}
	return strings.TrimSpace(s)
}

func PRTimeline(d pr.Detail, a pr.Activity, oldest bool) []PRRow {
	events := []PREvent{{ID: "created", At: d.CreatedAt, Kind: "opened", Title: "opened this pull request", Actor: first(a.Author, d.Author)}}
	for _, c := range a.Commits {
		e := PREvent{ID: c.OID, At: c.CommittedDate, Kind: "commit", Title: "Commit " + jsfmt.Slice(c.OID, 7), Body: c.MessageHeadline, Authors: c.Authors, Additions: c.Additions, Deletions: c.Deletions}
		if len(c.Authors) > 0 {
			e.Actor = &c.Authors[0]
		}
		events = append(events, e)
	}
	for _, c := range a.Comments {
		e := PREvent{ID: c.ID, At: c.CreatedAt, Kind: "comment", Title: "commented", Actor: c.Author, Markdown: true, Body: visibleBody(c.Body), URL: value(c.URL), Path: value(c.Path), ReviewState: value(c.ReviewState), Reactions: c.Reactions}
		if c.Kind == "review" {
			e.Title = "reviewed"
			e.Kind = "review"
		}
		events = append(events, e)
	}
	if at := value(d.MergedAt); at != "" {
		events = append(events, PREvent{ID: "merged", Kind: "merged", At: at, Title: "Pull request merged"})
	} else if at := value(d.ClosedAt); at != "" {
		events = append(events, PREvent{ID: "closed", Kind: "closed", At: at, Title: "Pull request closed"})
	}
	slices.SortStableFunc(events, func(a, b PREvent) int { return cmp.Compare(millis(b.At), millis(a.At)) })
	if oldest {
		slices.Reverse(events)
	}
	return GroupTimeline(events)
}

func CheckSummary(checks []pr.Check) (string, string) {
	n := len(checks)
	if n == 0 {
		return "", "No checks reported"
	}
	failed, pending, passed := 0, 0, 0
	for _, c := range checks {
		switch c.Status {
		case "failure", "cancelled":
			failed++
		case "pending":
			pending++
		case "success":
			passed++
		}
	}
	if failed > 0 {
		return "failing", fmt.Sprintf("%d of %d failing", failed, n)
	}
	if pending > 0 {
		return "pending", fmt.Sprintf("%d of %d running", pending, n)
	}
	if passed == n {
		return "passing", "All checks passed"
	}
	state := ""
	if passed > 0 {
		state = "passing"
	}
	return state, fmt.Sprintf("%d of %d passing", passed, n)
}

func sameLogin(viewer *string, actor *pr.Actor) bool {
	return viewer != nil && actor != nil && strings.EqualFold(strings.TrimSpace(*viewer), strings.TrimSpace(actor.Login))
}

func CanEditComment(d pr.Detail, c pr.Comment) bool {
	return (c.Kind == "issue-comment" || c.Kind == "review-comment") && sameLogin(d.Viewer, c.Author)
}

var noise = rx(`(?i)^(?:(?:github|gitlab|bitbucket|azure devops)?\s*(?:cli|api)?\s*(?:command\s*)?failed|exited? with (?:code|status) \d+|unknown error)\.?$`)

func ReadableFailure(s, hint string) string {
	s = strings.TrimSpace(rx(`(?i)^Pull request operation \w+ failed:\s*`).ReplaceAllString(s, ""))
	if s == "" || noise.MatchString(s) {
		return hint
	}
	if jsfmt.Len(s) > 320 {
		return jsfmt.Slice(s, 319) + "…"
	}
	return s
}

type PRView struct {
	Reactions                                                                            map[string][]ReactionView
	Selection                                                                            *LineSelection
	Mode, Commit, ReviewSummary, Toast, Problem, PendingAction, PendingHandoff           string
	ReviewOpen, Wrap, Condensed, OrphansOpen, Loading, Refreshing, MoreCommits, MoreDiff bool
	Target, DetailLoad, ActivityLoad, DiffLoad, ReviewerLoad                             RequestState

	HiddenComments int
	Comments       []PRComment
	Verdicts       []ReviewAction
	pr.Detail
	Activity                                                                                                pr.Activity
	Tab, StateLabel, Primary, MergeMethod, Freshness, ChecksState, ChecksSummary, ConfirmTitle, ConfirmText string
	ShowMergeMethods, ShowDraftToggle, ShowAutoMerge, CanEdit, CanCommentOnLines, Withheld, AllFolded       bool
	MergeMethods, UpdateMethods, Raw                                                                        []string
	Rows                                                                                                    []PRRow
	Files                                                                                                   []DiffFile
	Omitted                                                                                                 []pr.OmittedFileStat
	Orphans                                                                                                 []pr.ReviewThread
	Commits                                                                                                 []pr.Commit
	Candidates                                                                                              []pr.ReviewerCandidate
}

type PendingReview struct {
	ID int
	pr.ReviewCommentDraft
}

type PRPage struct {
	Selection *LineSelection
	parsed    map[string][]DiffFile

	OldestComments bool
	ShownComments  int
	Condensed      map[string]bool
	Reactions      map[string]map[string]bool
	PageBridge
	pr.Context
	Target, DetailLoad, ActivityLoad, DiffLoad, ReviewerLoad       RequestState
	Detail                                                         pr.Detail
	Activity                                                       pr.Activity
	Candidates                                                     pr.ReviewerCandidateList
	Tab, MergeMethod, Confirm, Commit, ReviewSummary, Search, Mode string
	PendingAction, PendingHandoff, Toast, Problem                  string
	Mounted, Toggle, Pending                                       map[string]bool
	Oldest, ExpandAll, Wrap, ReviewOpen, OrphansOpen               bool
	Slices                                                         []pr.DiffResult
	Comments                                                       []PendingReview
	VisibleCommits, sequence                                       int
	OnState                                                        func(pr.Ref, string)
}

func NewPR(b PageBridge, ctx *pr.Context) *PRPage {
	s := &PRPage{PageBridge: b}
	if ctx == nil {
		s.Target.load(b, func(v any) { s.Select(result[pr.Context](v)) }, "target")
	} else {
		s.Select(*ctx)
	}
	return s
}

func (s *PRPage) Select(ctx pr.Context) {
	if s.Reference == ctx.Reference && s.Mounted != nil {
		return
	}
	// Increment generations so responses for a previous target cannot win.
	gen := max(s.DetailLoad.serial, s.ActivityLoad.serial, s.DiffLoad.serial, s.ReviewerLoad.serial) + 1
	r := RequestState{serial: gen}
	*s = PRPage{
		PageBridge:     s.PageBridge,
		Context:        ctx,
		Target:         RequestState{Loaded: true},
		OnState:        s.OnState,
		DetailLoad:     r,
		ActivityLoad:   r,
		DiffLoad:       r,
		ReviewerLoad:   r,
		Tab:            "summary",
		Mode:           "stacked",
		MergeMethod:    "merge",
		ShownComments:  30,
		Condensed:      map[string]bool{},
		Reactions:      map[string]map[string]bool{},
		VisibleCommits: 10,
		Toggle:         map[string]bool{},
		Mounted:        map[string]bool{"summary": true},
		Pending:        map[string]bool{},
	}
	s.Refresh()
}

func (s *PRPage) input(in Input) Input {
	if in == nil {
		in = Input{}
	}
	in["repository"] = s.Reference.Repository
	in["number"] = s.Reference.Number
	return in
}

func (s *PRPage) Refresh() {
	s.DetailLoad.load(s.PageBridge, func(v any) {
		s.Detail = result[pr.Detail](v)
		if s.OnState != nil {
			s.OnState(s.Reference, s.stateLabel())
		}
	}, "call", "detail", s.input(nil))
	s.ActivityLoad.load(s.PageBridge, func(v any) {
		next := result[pr.Activity](v)
		old, updated := reactionsByID(s.Activity), reactionsByID(next)
		for id := range s.Reactions {
			if !slices.EqualFunc(old[id], updated[id], func(a, b pr.Reaction) bool {
				return a.Content == b.Content && a.Count == b.Count && a.ViewerHasReacted == b.ViewerHasReacted
			}) {
				delete(s.Reactions, id)
			}
		}
		s.Activity = next
		if s.Commit != "" && !slices.ContainsFunc(s.Activity.Commits, func(c pr.Commit) bool { return c.OID == s.Commit }) {
			s.SelectCommit("")
		}
	}, "call", "activity", s.input(nil))
}

func (s *PRPage) stateLabel() string {
	d := s.Detail
	if d.State == "open" && d.IsDraft {
		return "draft"
	}
	return d.State
}

func (s *PRPage) ShowTab(tab string) {
	if tab == "code" && !s.Mounted[tab] {
		s.loadDiff("")
	}
	s.Tab = tab
	s.Mounted[tab] = true
}

func (s *PRPage) SelectCommit(id string) {
	if s.Commit != id {
		s.Commit = id
		s.Selection = nil
		s.parsed = nil
		s.Slices = nil
		clear(s.Toggle)
		s.ExpandAll = false
		s.VisibleCommits = 10
		s.OrphansOpen = false
		s.Mounted["code"] = false
	}
	s.ShowTab("code")
}

func (s *PRPage) loadDiff(cursor string) {
	in := s.input(nil)
	if cursor != "" {
		in["cursor"] = cursor
	}
	if s.Commit != "" {
		in["commit"] = s.Commit
	}
	s.DiffLoad.load(s.PageBridge, func(v any) {
		if cursor == "" {
			s.parsed = nil
			s.Slices = nil
		}
		s.Slices = append(s.Slices, result[pr.DiffResult](v))
	}, "call", "diff", in)
}

func (s *PRPage) MoreDiff() {
	if n := len(s.Slices); n > 0 && !s.DiffLoad.Loading {
		if cur := s.Slices[n-1].NextCursor; cur != nil {
			s.loadDiff(*cur)
		}
	}
}

func (s *PRPage) FileContents(f DiffFile, done func(pr.FileContents, error)) {
	in := s.input(Input{"changeType": f.Kind, "oldPath": f.OldPath, "newPath": f.Name})
	if s.Commit != "" {
		in["commit"] = s.Commit
	}
	s.invoke(func(v any, err error) { done(result[pr.FileContents](v), err) }, "call", "diffFileContents", in)
}

func (s *PRPage) Reviewers() {
	s.ReviewerLoad.load(s.PageBridge, func(v any) { s.Candidates = result[pr.ReviewerCandidateList](v) }, "call", "reviewerCandidates", s.input(nil))
}

func (s *PRPage) View() PRView {
	d := s.Detail
	a := s.Activity
	d.Author = first(a.Author, d.Author)
	if a.Reviewers != nil {
		d.Reviewers = a.Reviewers
	}
	v := PRView{Detail: d, Activity: a, Tab: s.Tab, StateLabel: s.stateLabel(), MergeMethod: "merge", Rows: PRTimeline(d, a, s.Oldest)}
	v.Selection = s.Selection
	v.Mode, v.Commit, v.Wrap, v.Condensed = s.Mode, s.Commit, s.Wrap, s.Condensed[s.Tab]
	v.ReviewSummary, v.ReviewOpen, v.OrphansOpen = s.ReviewSummary, s.ReviewOpen, s.OrphansOpen
	v.Toast, v.Problem, v.PendingAction, v.PendingHandoff = s.Toast, s.Problem, s.PendingAction, s.PendingHandoff
	v.Target, v.DetailLoad, v.ActivityLoad, v.DiffLoad, v.ReviewerLoad = s.Target, s.DetailLoad, s.ActivityLoad, s.DiffLoad, s.ReviewerLoad
	v.Loading = s.Target.Loading || s.DetailLoad.Loading && !s.DetailLoad.Loaded
	v.Refreshing = !v.Loading && (s.DetailLoad.Loading || s.ActivityLoad.Loading)
	v.MoreCommits = len(a.Commits) > s.VisibleCommits
	if n := len(s.Slices); n > 0 {
		v.MoreDiff = s.Slices[n-1].NextCursor != nil
	}
	v.Reactions = map[string][]ReactionView{}
	for id, rs := range reactionsByID(a) {
		v.Reactions[id] = ReactionRows(rs, s.Reactions[id])
	}
	can := func(action string) bool { return slices.Contains(d.ViewerPermissions.Actions, action) }
	s.summary(&v)
	v.CanEdit = sameLogin(d.Viewer, d.Author) || can("merge")
	v.CanCommentOnLines = d.ViewerPermissions.Comment && s.Commit == ""
	v.ChecksState, v.ChecksSummary = CheckSummary(d.Checks)
	for i, b := range []bool{d.MergeCapabilities.Merge, d.MergeCapabilities.Squash, d.MergeCapabilities.Rebase} {
		if b {
			v.MergeMethods = append(v.MergeMethods, []string{"merge", "squash", "rebase"}[i])
		}
	}
	if slices.Contains(v.MergeMethods, s.MergeMethod) {
		v.MergeMethod = s.MergeMethod
	} else if len(v.MergeMethods) > 0 {
		v.MergeMethod = v.MergeMethods[0]
	}
	if d.State == "open" {
		conflict := d.Mergeability == "conflicting"
		switch {
		case d.IsDraft && can("ready"):
			v.Primary = "ready"
		case !can("merge"):
		case conflict:
			v.Primary = "resolve"
		case len(v.MergeMethods) > 0:
			v.Primary = "merge"
		}
		v.ShowDraftToggle = !d.IsDraft && can("draft")
		v.ShowMergeMethods = can("merge") && !d.IsDraft && !conflict && len(v.MergeMethods) > 1
		v.ShowAutoMerge = d.AutoMergeEnabled && can("disable-auto-merge") || !d.AutoMergeEnabled && !d.IsDraft && !conflict && can("enable-auto-merge") && len(v.MergeMethods) > 0
		if d.BaseComparison == "behind" && d.Mergeability == "mergeable" {
			v.UpdateMethods = d.ViewerPermissions.UpdateMethods
			v.Freshness = "This branch is out-of-date with " + d.BaseBranch
			if d.BehindBy != nil {
				v.Freshness += fmt.Sprintf(" by %d commit%s", *d.BehindBy, plural(*d.BehindBy))
			}
			v.Freshness += "."
		}
	}
	switch s.Confirm {
	case "merge":
		v.ConfirmTitle = "Merge pull request?"
		v.ConfirmText = fmt.Sprintf("This merges #%d using %s.", d.Number, v.MergeMethod)
	case "close":
		v.ConfirmTitle = "Close pull request?"
		v.ConfirmText = fmt.Sprintf("This closes #%d without merging it.", d.Number)
	case "enable-auto-merge":
		v.ConfirmTitle = "Enable auto-merge?"
		v.ConfirmText = fmt.Sprintf("This merges #%d using %s as soon as the host considers it ready, which may be immediately.", d.Number, v.MergeMethod)
	}
	q := strings.ToLower(s.Search)
	for _, c := range s.Candidates.Candidates {
		if strings.Contains(strings.ToLower(c.Login), q) || strings.Contains(strings.ToLower(value(c.Name)), q) {
			v.Candidates = append(v.Candidates, c)
		}
	}
	v.Commits = slices.Clone(a.Commits)
	slices.SortStableFunc(v.Commits, func(a, b pr.Commit) int { return cmp.Compare(millis(b.CommittedDate), millis(a.CommittedDate)) })
	v.Commits = v.Commits[:min(len(v.Commits), s.VisibleCommits)]
	placed := map[string]bool{}
	unfolded := false
	for i, page := range s.Slices {
		if s.parsed == nil {
			s.parsed = map[string][]DiffFile{}
		}
		files, ok := s.parsed[page.Patch]
		if !ok {
			files = OrderDiffFiles(ParsePatch(page.Patch))
			s.parsed[page.Patch] = files
		}
		if len(files) == 0 && strings.TrimSpace(page.Patch) != "" {
			v.Raw = append(v.Raw, strings.TrimSpace(page.Patch))
		}
		v.Withheld = v.Withheld || page.Truncated || len(v.Raw) > 0
		v.Omitted = append(v.Omitted, page.OmittedFileStats...)
		for _, f := range files {
			f.Key = fmt.Sprintf("%d:%s", i, f.Key)
			f.Folded = s.Toggle[f.Key] == s.ExpandAll
			unfolded = unfolded || !f.Folded
			if s.Commit == "" {
				for _, th := range a.ReviewThreads {
					if th.Path != f.Name || th.Line == nil {
						continue
					}
					if slices.ContainsFunc(f.Rows, func(r DiffRow) bool {
						return th.Side == "left" && r.OldLine == *th.Line || th.Side == "right" && r.NewLine == *th.Line
					}) {
						placed[th.ID] = true
						f.Threads = append(f.Threads, th)
					}
				}
				for _, c := range s.Comments {
					if c.Path == f.Name {
						f.Pending = append(f.Pending, c)
					}
				}
			}
			v.Files = append(v.Files, f)
		}
	}
	v.AllFolded = len(v.Files) > 0 && !unfolded
	for _, th := range a.ReviewThreads {
		if !placed[th.ID] {
			v.Orphans = append(v.Orphans, th)
		}
	}
	return v
}
