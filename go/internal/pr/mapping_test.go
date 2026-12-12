package pr

// The nine cases of src/main/pr/mapping.test.ts, each named after its TypeScript test. Inputs
// are written as the JSON GitHub sends, and results are compared as the JSON the page gets.

import (
	"reflect"
	"strings"
	"testing"
)

const avatarBase = "https://avatars.example/"

// expectSubset checks that every field of want is in got with the same value, as toMatchObject
// does: objects may have more fields, arrays must match in length.
func expectSubset(t *testing.T, got any, want string) {
	t.Helper()
	var subset func(got, want any, path string)
	subset = func(got, want any, path string) {
		switch wanted := want.(type) {
		case map[string]any:
			object, ok := got.(map[string]any)
			if !ok {
				t.Errorf("%s: got %v, want an object", path, got)
				return
			}
			for name, value := range wanted {
				inner, present := object[name]
				if !present {
					t.Errorf("%s.%s is missing", path, name)
					continue
				}
				subset(inner, value, path+"."+name)
			}
		case []any:
			list, ok := got.([]any)
			if !ok || len(list) != len(wanted) {
				t.Errorf("%s: got %v, want %v", path, got, want)
				return
			}
			for i := range wanted {
				subset(list[i], wanted[i], path+"[]")
			}
		default:
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: got %v, want %v", path, got, want)
			}
		}
	}
	subset(asJSON(t, got), parse(t, want), "")
}

// TS: "reactions drop empty groups and leave the viewer out of who reacted"
func TestReactionsDropEmptyGroupsAndLeaveTheViewerOutOfWhoReacted(t *testing.T) {
	groups := decode[struct {
		Groups []rawReactionGroup `json:"groups"`
	}](t, []byte(`{"groups":[
		{"content":"THUMBS_UP","viewerHasReacted":true,"reactors":{"totalCount":3,"nodes":[{"login":"me"},{"login":"ann"}]}},
		{"content":"HEART","viewerHasReacted":false,"reactors":{"totalCount":0,"nodes":[]}},
		{"content":"SOMETHING_NEW","reactors":{"totalCount":1,"nodes":[{"login":"bob"}]}}
	]}`)).Groups
	viewer := "ME"
	expectJSON(t, toReactions(groups, &viewer), `[{"content":"thumbs-up","count":3,"actors":["ann"],"viewerHasReacted":true}]`)
}

// TS: "checks keep the newest run of each and name same-named checks by workflow"
func TestChecksKeepTheNewestRunOfEachAndNameSameNamedChecksByWorkflow(t *testing.T) {
	checks := decode[struct {
		Checks []*rawCheck `json:"checks"`
	}](t, []byte(`{"checks":[
		{"name":"build","status":"COMPLETED","conclusion":"FAILURE","completedAt":"2026-01-01T00:00:00Z","checkSuite":{"workflowRun":{"workflow":{"name":"CI"}}}},
		{"context":"ci/legacy","state":"PENDING","targetUrl":"https://ci.example/1"},
		{"name":"build","status":"COMPLETED","conclusion":"SUCCESS","completedAt":"2026-01-02T00:00:00Z","checkSuite":{"workflowRun":{"workflow":{"name":"CI"}}}},
		{"name":"build","status":"IN_PROGRESS","title":"Building","checkSuite":{"workflowRun":{"workflow":{"name":"Release"}}}},
		{"name":"lint","status":"COMPLETED","conclusion":"ACTION_REQUIRED"},
		{"name":"docs","status":"COMPLETED","conclusion":"SKIPPED"},
		null
	]}`)).Checks
	expectJSON(t, toChecks(checks), `[
		{"name":"CI / build","status":"success","description":null,"url":null},
		{"name":"ci/legacy","status":"pending","description":null,"url":"https://ci.example/1"},
		{"name":"Release / build","status":"pending","description":"Building","url":null},
		{"name":"lint","status":"failure","description":null,"url":null},
		{"name":"docs","status":"skipped","description":null,"url":null}
	]`)
}

// TS: "an author may comment on their own pull request but not approve it"
func TestAnAuthorMayCommentOnTheirOwnPullRequestButNotApproveIt(t *testing.T) {
	expectJSON(t,
		toViewerPermissions(viewerAccess{canWrite: false, canUpdate: true, didAuthor: true, canUpdateBranch: true}),
		`{"actions":["ready","draft","close","reopen","update-branch"],"comment":true,"resolve":true,"verdicts":["comment"],"requestReviewers":false,"updateMethods":["merge","rebase"]}`,
	)
	expectJSON(t,
		toViewerPermissions(viewerAccess{}),
		`{"actions":[],"comment":true,"resolve":false,"verdicts":["comment","approve","request-changes"],"requestReviewers":false}`,
	)
}

const detailResponseJSON = `{"data":{
	"viewer":{"login":"me"},
	"repository":{
		"nameWithOwner":"owner/repo","mergeCommitAllowed":false,"squashMergeAllowed":true,"rebaseMergeAllowed":true,"viewerPermission":"WRITE",
		"pullRequest":{
			"number":7,"title":"Fix it","body":null,"url":"https://github.com/owner/repo/pull/7","state":"OPEN","isDraft":true,
			"mergeable":"CONFLICTING","additions":3,"deletions":1,"changedFiles":2,"headRefName":"fix","baseRefName":"main",
			"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z","mergedAt":null,"closedAt":null,
			"headRepositoryOwner":{"login":"fork"},
			"author":{"login":"ann","name":"Ann","avatarUrl":"https://avatars.example/ann"},
			"viewerCanUpdate":true,"viewerDidAuthor":false,"viewerCanUpdateBranch":false,
			"autoMergeRequest":{"enabledAt":"2026-01-02T00:00:00Z"},
			"labels":{"nodes":[{"name":"bug","color":"d73a4a"},{"name":" "}]},
			"reviewRequests":{"nodes":[{"requestedReviewer":{"login":"bob"}},{"requestedReviewer":{}}]},
			"latestReviews":{"nodes":[{"author":{"login":"bob"}},{"author":{"login":"cat"}}]},
			"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[{"name":"test","status":"COMPLETED","conclusion":"SUCCESS"}]}}}}]}
		}
	}
}}`

// TS: "a pull request's detail is read off one GraphQL answer"
func TestAPullRequestsDetailIsReadOffOneGraphQLAnswer(t *testing.T) {
	response := decode[detailResponse](t, []byte(detailResponseJSON))
	behind := 4
	detail := toPullRequestDetail(response, "/work", &behind)
	expectSubset(t, detail, `{
		"provider":"github","workspaceRoot":"/work","repository":"owner/repo","number":7,"body":"",
		"author":{"login":"ann","name":"Ann","avatarUrl":"https://avatars.example/ann"},
		"state":"open","isDraft":true,"mergeability":"conflicting",
		"reviewers":[{"login":"bob","name":null,"avatarUrl":null},{"login":"cat","name":null,"avatarUrl":null}],
		"labels":[{"name":"bug","color":"d73a4a"}],
		"checks":[{"name":"test","status":"success","description":null,"url":null}],
		"mergeCapabilities":{"merge":false,"squash":true,"rebase":true},
		"viewer":"me","baseComparison":"behind","behindBy":4,"autoMergeEnabled":true
	}`)
	want := []string{"merge", "enable-auto-merge", "disable-auto-merge", "ready", "draft", "close", "reopen"}
	if !reflect.DeepEqual(detail.ViewerPermissions.Actions, want) {
		t.Errorf("actions = %q, want %q", detail.ViewerPermissions.Actions, want)
	}
	unknown := toPullRequestDetail(response, "/work", nil)
	if unknown.BaseComparison != "unknown" {
		t.Errorf("baseComparison = %q", unknown.BaseComparison)
	}
	if _, present := asJSON(t, unknown).(map[string]any)["behindBy"]; present {
		t.Error("behindBy is in a detail that does not know it")
	}
}

const conversationJSON = `{
	"comments":[
		{"id":"IC_1","author":{"login":"ann"},"body":"Looks close","createdAt":"2026-01-01T02:00:00Z","url":"https://github.com/owner/repo/pull/7#issuecomment-1"}
	],
	"reviews":[
		{"id":"PRR_1","author":{"login":"bob"},"body":"","state":"APPROVED","submittedAt":"2026-01-01T04:00:00Z"},
		{"id":"PRR_2","author":{"login":"bob"},"body":"","state":"COMMENTED","submittedAt":"2026-01-01T03:00:00Z"},
		{"id":"PRR_3","author":{"login":"bot[bot]"},"body":"<!-- marker -->","state":"DISMISSED","submittedAt":"2026-01-01T01:00:00Z"},
		{"id":"PRR_4","author":{"login":"cat"},"body":"Pending","state":"PENDING","submittedAt":null}
	]
}`

// activityPage is the TypeScript test's helper of the same name.
func activityPage(t *testing.T, threadIDs []string, hasNextPage bool) *activityResponse {
	t.Helper()
	threads := make([]string, len(threadIDs))
	for i, id := range threadIDs {
		resolved, line, side := "false", "12", "RIGHT"
		if id == "T2" {
			resolved, line, side = "true", "null", "LEFT"
		}
		threads[i] = `{"id":"` + id + `","isResolved":` + resolved + `,"isOutdated":false,"path":"src/` + id + `.ts","line":` + line + `,"diffSide":"` + side + `",
			"comments":{"totalCount":1,"pageInfo":{"hasNextPage":false},"nodes":[
				{"id":"C_` + id + `","author":{"login":"cat","avatarUrl":"` + avatarBase + `cat"},"body":"On ` + id + `","createdAt":"2026-01-01T03:00:00Z","url":null}
			]}}`
	}
	next, cursor := "false", "null"
	if hasNextPage {
		next, cursor = "true", `"next"`
	}
	return decode[activityResponse](t, []byte(`{"data":{
		"viewer":{"login":"me"},
		"repository":{"pullRequest":{
			"reviewThreads":{"pageInfo":{"hasNextPage":`+next+`,"endCursor":`+cursor+`},"nodes":[`+strings.Join(threads, ",")+`]},
			"author":{"login":"ann","avatarUrl":"`+avatarBase+`ann"},
			"reactionGroups":[{"content":"ROCKET","viewerHasReacted":false,"reactors":{"totalCount":1,"nodes":[{"login":"bob"}]}}],
			"comments":{"nodes":[
				{"id":"IC_1","author":{"login":"ann","avatarUrl":"`+avatarBase+`ann"},"reactionGroups":[{"content":"EYES","viewerHasReacted":true,"reactors":{"totalCount":1}}]}
			]},
			"reviews":{"nodes":[{"id":"PRR_1","url":"https://github.com/owner/repo/pull/7#pullrequestreview-1"}]},
			"reviewRequests":{"nodes":[]},
			"latestReviews":{"nodes":[{"author":{"login":"bob"}}]},
			"reviewDismissals":{"nodes":[{"dismissalMessage":"Stale","review":{"id":"PRR_3"}}]},
			"commits":{"nodes":[{"commit":{
				"oid":"abc1234","messageHeadline":"Fix it","committedDate":"2026-01-01T00:00:00Z","additions":3,"deletions":1,
				"authors":{"nodes":[{"name":"Ann","avatarUrl":"`+avatarBase+`ann","user":{"login":"ann"}},{"name":"Unlinked"}]}
			}}]}
		}}
	}}`))
}

// TS: "activity joins comments, review summaries and line comments into one conversation"
func TestActivityJoinsCommentsReviewSummariesAndLineCommentsIntoOneConversation(t *testing.T) {
	talk := decode[conversation](t, []byte(conversationJSON))
	activity, err := toPullRequestActivity(
		talk,
		[]*activityResponse{activityPage(t, []string{"T1"}, true), activityPage(t, []string{"T2"}, false)},
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	var order [][3]string
	byID := map[string]Comment{}
	for _, comment := range activity.Comments {
		order = append(order, [3]string{comment.ID, comment.Kind, comment.Body})
		byID[comment.ID] = comment
	}
	if want := [][3]string{
		{"PRR_3", "review", "Stale"},
		{"IC_1", "issue-comment", "Looks close"},
		{"C_T1", "review-comment", "On T1"},
		{"C_T2", "review-comment", "On T2"},
		{"PRR_1", "review", ""},
	}; !reflect.DeepEqual(order, want) {
		t.Errorf("comments = %q, want %q", order, want)
	}
	if got := byID["IC_1"].Author.AvatarURL; got == nil || *got != avatarBase+"ann" {
		t.Errorf("IC_1's avatar = %v", got)
	}
	expectJSON(t, byID["IC_1"].Reactions, `[{"content":"eyes","count":1,"actors":[],"viewerHasReacted":true}]`)
	if got := byID["PRR_1"].Author.AvatarURL; got == nil || *got != "https://github.com/bob.png?size=80" {
		t.Errorf("PRR_1's avatar = %v", got)
	}
	if got := byID["PRR_1"].URL; got == nil || *got != "https://github.com/owner/repo/pull/7#pullrequestreview-1" {
		t.Errorf("PRR_1's url = %v", got)
	}
	if got := byID["PRR_3"].Author.AvatarURL; got != nil {
		t.Errorf("PRR_3's avatar = %q, want none", *got)
	}
	if got := byID["C_T1"].Path; got == nil || *got != "src/T1.ts" {
		t.Errorf("C_T1's path = %v", got)
	}
	var threads []any
	for _, thread := range activity.ReviewThreads {
		threads = append(threads, []any{thread.ID, thread.Line, thread.Side, thread.IsResolved})
	}
	expectJSON(t, threads, `[["T1",12,"right",false],["T2",null,"left",true]]`)
	if activity.CommentCount != 5 || activity.CommentsTruncated {
		t.Errorf("commentCount = %d, commentsTruncated = %v", activity.CommentCount, activity.CommentsTruncated)
	}
	if len(activity.Reviewers) != 1 || activity.Reviewers[0].Login != "bob" {
		t.Errorf("reviewers = %+v", activity.Reviewers)
	}
	expectJSON(t, activity.Reactions, `[{"content":"rocket","count":1,"actors":["bob"],"viewerHasReacted":false}]`)
	expectJSON(t, activity.Commits, `[{
		"oid":"abc1234","messageHeadline":"Fix it","committedDate":"2026-01-01T00:00:00Z","additions":3,"deletions":1,
		"authors":[
			{"login":"ann","name":"Ann","avatarUrl":"https://avatars.example/ann"},
			{"login":"Unlinked","name":"Unlinked","avatarUrl":null}
		]
	}]`)
	cut, err := toPullRequestActivity(talk, []*activityResponse{activityPage(t, nil, false)}, true)
	if err != nil || !cut.CommentsTruncated {
		t.Errorf("cut short: commentsTruncated = %v, %v", cut.CommentsTruncated, err)
	}
}

// TS: "the files API's hunks are assembled into a git patch"
func TestTheFilesAPIsHunksAreAssembledIntoAGitPatch(t *testing.T) {
	files := decode[[]changedFile](t, []byte(`[
		{"filename":"new.ts","status":"added","patch":"@@ -0,0 +1 @@\n+a","additions":1,"deletions":0},
		{"filename":"gone.ts","status":"removed","patch":"@@ -1 +0,0 @@\n-a\n","additions":0,"deletions":1},
		{"filename":"to.ts","status":"renamed","previous_filename":"from.ts","additions":0,"deletions":0},
		{"filename":"logo.png","status":"modified","additions":10,"deletions":2}
	]`))
	patch, truncated, omitted := filesToPatch(*files)
	want := strings.Join([]string{
		"diff --git a/new.ts b/new.ts",
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/new.ts",
		"@@ -0,0 +1 @@",
		"+a",
		"diff --git a/gone.ts b/gone.ts",
		"deleted file mode 100644",
		"--- a/gone.ts",
		"+++ /dev/null",
		"@@ -1 +0,0 @@",
		"-a",
		"diff --git a/from.ts b/to.ts",
		"rename from from.ts",
		"rename to to.ts",
		"--- a/from.ts",
		"+++ b/to.ts",
		"diff --git a/logo.png b/logo.png",
		"--- a/logo.png",
		"+++ b/logo.png",
		"",
	}, "\n")
	if patch != want {
		t.Errorf("patch =\n%s\nwant\n%s", patch, want)
	}
	if !truncated {
		t.Error("the patch is not marked truncated")
	}
	expectJSON(t, omitted, `[{"path":"logo.png","additions":10,"deletions":2}]`)
}

// TS: "a drafted line comment is pinned to the side its line is counted in"
func TestADraftedLineCommentIsPinnedToTheSideItsLineIsCountedIn(t *testing.T) {
	body := "Why?"
	expectJSON(t,
		toDraftThread(ReviewCommentDraft{Path: "a.ts", Position: ReviewPosition{Kind: "added", NewLine: 5}, Body: body}),
		`{"path":"a.ts","line":5,"side":"RIGHT","body":"Why?"}`,
	)
	expectJSON(t,
		toDraftThread(ReviewCommentDraft{Path: "a.ts", Position: ReviewPosition{Kind: "deleted", OldLine: 4}, Body: body}),
		`{"path":"a.ts","line":4,"side":"LEFT","body":"Why?"}`,
	)
	context := func(side string) draftThread {
		return toDraftThread(ReviewCommentDraft{
			Path:     "a.ts",
			Position: ReviewPosition{Kind: "context", OldLine: 8, NewLine: 9, Side: side},
			Body:     body,
		})
	}
	expectSubset(t, context("left"), `{"line":8,"side":"LEFT"}`)
	expectSubset(t, context("right"), `{"line":9,"side":"RIGHT"}`)
}

// TS: "reviewer candidates list who is asked first, and never the author"
func TestReviewerCandidatesListWhoIsAskedFirstAndNeverTheAuthor(t *testing.T) {
	response := decode[reviewerCandidatesResponse](t, []byte(`{"data":{"repository":{
		"assignableUsers":{"pageInfo":{"hasNextPage":true},"nodes":[{"login":"ann"},{"login":"bob","name":"Bob"},{"login":"cat"}]},
		"pullRequest":{
			"author":{"login":"ann"},
			"reviewRequests":{"nodes":[
				{"requestedReviewer":{"login":"cat","avatarUrl":"https://avatars.example/cat"}},
				{"requestedReviewer":{"slug":"core","name":"Core team"}}
			]}
		}
	}}}`))
	expectJSON(t, toReviewerCandidates(response), `{
		"truncated":true,
		"candidates":[
			{"id":"cat","kind":"user","login":"cat","name":null,"avatarUrl":"https://avatars.example/cat","isRequested":true},
			{"id":"core","kind":"team","login":"core","name":"Core team","avatarUrl":null,"isRequested":true},
			{"id":"bob","kind":"user","login":"bob","name":"Bob","avatarUrl":null,"isRequested":false}
		]
	}`)
	body := reviewerRequestBody([]ReviewerRef{{ID: "bob", Kind: "user"}, {ID: "core", Kind: "team"}})
	if !reflect.DeepEqual(parse(t, body), parse(t, `{"reviewers":["bob"],"team_reviewers":["core"]}`)) {
		t.Errorf("request body = %s", body)
	}
}

// TS: "a node only counts as this pull request's when it hangs off it"
func TestANodeOnlyCountsAsThisPullRequestsWhenItHangsOffIt(t *testing.T) {
	scope := func(node string) bool {
		return subjectBelongs(decode[subjectScope](t, []byte(`{"data":{"repository":{"pullRequest":{"id":"PR_1"}},"node":`+node+`}}`)))
	}
	for node, want := range map[string]bool{
		`{"id":"IC_1","pullRequest":{"id":"PR_1"}}`: true,
		`{"id":"PR_1"}`: true,
		`{"id":"IC_2","pullRequest":{"id":"PR_2"}}`: false,
		`null`: false,
	} {
		if got := scope(node); got != want {
			t.Errorf("scope(%s) = %v, want %v", node, got, want)
		}
	}
}

// Not in the TypeScript tests: an answer out of shape is refused with zod's path and wording.
func TestAnAnswerOutOfShapeIsRefusedAsZodRefusesIt(t *testing.T) {
	for input, want := range map[string]string{
		`not json`:                   "GitHub sent the pull request that is not JSON.",
		`null`:                       "GitHub sent the pull request in a form Claudesaurus cannot read (: Invalid input: expected object, received null).",
		`{}`:                         "GitHub sent the pull request in a form Claudesaurus cannot read (data: Invalid input: expected object, received undefined).",
		`{"data":{"repository":[]}}`: "GitHub sent the pull request in a form Claudesaurus cannot read (data.repository: Invalid input: expected object, received array).",
		strings.Replace(detailResponseJSON, `"number":7`, `"number":"7"`, 1):                          "GitHub sent the pull request in a form Claudesaurus cannot read (data.repository.pullRequest.number: Invalid input: expected number, received string).",
		strings.Replace(detailResponseJSON, `"mergeCommitAllowed":false,`, ``, 1):                     "GitHub sent the pull request in a form Claudesaurus cannot read (data.repository.mergeCommitAllowed: Invalid input: expected boolean, received undefined).",
		strings.Replace(detailResponseJSON, `{"name":" "}`, `{"name":5}`, 1):                          "GitHub sent the pull request in a form Claudesaurus cannot read (data.repository.pullRequest.labels.nodes.1.name: Invalid input: expected string, received number).",
		strings.Replace(detailResponseJSON, `"labels":{"nodes":[`, `"labels":{"nodes":null,"x":[`, 1): "GitHub sent the pull request in a form Claudesaurus cannot read (data.repository.pullRequest.labels.nodes: Invalid input: expected array, received null).",
		strings.Replace(detailResponseJSON, `"viewer":{"login":"me"}`, `"viewer":true`, 1):            "GitHub sent the pull request in a form Claudesaurus cannot read (data.viewer: Invalid input: expected object, received boolean).",
	} {
		var response detailResponse
		if err := decodeJSON([]byte(input), &response, "the pull request"); err == nil || err.Error() != want {
			t.Errorf("got  %v\nwant %s", err, want)
		}
	}
	// What zod lets through: fields it does not know, and null or nothing where a field is nullish.
	var response detailResponse
	sparse := strings.NewReplacer(`"viewer":{"login":"me"},`, `"extra":1,`, `"labels":{"nodes":[{"name":"bug","color":"d73a4a"},{"name":" "}]},`, `"labels":null,`).Replace(detailResponseJSON)
	if err := decodeJSON([]byte(sparse), &response, "the pull request"); err != nil {
		t.Error(err)
	}
	// A reaction group is an object, never null; a reactor may be.
	var page activityResponse
	bad := `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]},"reactionGroups":[null]}}}}`
	if err := decodeJSON([]byte(bad), &page, "the review threads"); err == nil || !strings.Contains(err.Error(), "(data.repository.pullRequest.reactionGroups.0: Invalid input: expected object, received null)") {
		t.Errorf("got %v", err)
	}
	if err := decodeJSON([]byte(`{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]},"reactionGroups":[{"reactors":{"nodes":[null]}}]}}}}`), &page, "the review threads"); err != nil {
		t.Error(err)
	}
}
