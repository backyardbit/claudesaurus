package state

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/pr"
)

func filePatch(f string, lines []string) string {
	return fmt.Sprintf("diff --git a/%[1]s b/%[1]s\nindex 1111111..2222222 100644\n--- a/%[1]s\n+++ b/%[1]s\n@@ -1 +1,%[2]d @@\n+%[3]s\n", f, len(lines), strings.Join(lines, "\n+"))
}

func namesOf(files []DiffFile) []string {
	var a []string
	for _, f := range files {
		a = append(a, f.Name)
	}
	slices.Sort(a)
	return a
}

func TestPRInvariants(t *testing.T) {
	t.Run("PullRequest.orderDiffFiles_perm: the Code tab shows every file once", func(t *testing.T) {
		paths := strings.Fields("src/app.ts src/app.test.ts src/util.ts src/util.spec.ts lib/util.ts lib/deep/thing.tsx README.md pnpm-lock.yaml dist/bundle.js x.ts a/x.ts b/x.ts b/b/x.ts")
		for seed := 1; seed <= 200; seed++ {
			pick := seeded(seed)
			var a, files []string
			for _, f := range paths {
				if pick(2) == 0 {
					a = append(a, f)
				}
			}
			for _, f := range a {
				files = append(files, f)
				if pick(6) == 0 {
					files = append(files, f)
				}
			}
			var patch string
			for _, f := range files {
				var lines []string
				for range 1 + pick(3) {
					lines = append(lines, "import { a } from \"./"+stripExt(paths[pick(len(paths))])+"\";")
				}
				patch += filePatch(f, lines)
			}
			parsed := ParsePatch(patch)
			slices.Sort(files)
			eq(t, slices.Equal(namesOf(parsed), files), true)
			eq(t, slices.Equal(namesOf(OrderDiffFiles(parsed)), files), true)
		}
	})
	t.Run("PullRequest.orderDiffFiles_perm: a file under a top-level b/ folder keeps its path", func(t *testing.T) {
		files := ParsePatch(filePatch("b/x.ts", []string{"a"}) + filePatch("x.ts", []string{"b"}))
		eq(t, namesOf(files), []string{"b/x.ts", "x.ts"})
		eq(t, namesOf(OrderDiffFiles(files)), []string{"b/x.ts", "x.ts"})
	})
	t.Run("PullRequest: a plain unified diff loses its a/ and b/ prefixes once", func(t *testing.T) {
		eq(t, namesOf(OrderDiffFiles(ParsePatch("--- a/b/x.ts\n+++ b/b/x.ts\n@@ -1 +1 @@\n-a\n+b\n"))), []string{"b/x.ts"})
	})
	t.Run("PullRequest.check_key_injective: distinct workflow jobs stay distinct checks", func(t *testing.T) {
		gh := pr.GitHub{Gh: func(context.Context, []string, pr.RunOptions) (pr.Output, error) {
			return pr.Output{Stdout: []byte(`{"data":{"repository":{
"nameWithOwner":"org/repo","mergeCommitAllowed":true,"squashMergeAllowed":true,"rebaseMergeAllowed":true,"viewerPermission":"WRITE",
"pullRequest":{"number":42,"title":"PR","body":null,"url":"https://github.com/org/repo/pull/42","state":"OPEN","isDraft":false,
"mergeable":"MERGEABLE","additions":3,"deletions":1,"changedFiles":2,"headRefName":"fix","baseRefName":"main",
"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z","mergedAt":null,"closedAt":null,
"commits":{"nodes":[{"commit":{"statusCheckRollup":{"contexts":{"nodes":[{"name":"lint node","status":"COMPLETED","conclusion":"FAILURE","completedAt":"2026-01-01T00:00:00Z","checkSuite":{"workflowRun":{"workflow":{"name":"CI"}}}},{"name":"node","status":"COMPLETED","conclusion":"SUCCESS","completedAt":"2026-01-02T00:00:00Z","checkSuite":{"workflowRun":{"workflow":{"name":"CI lint"}}}}]}}}}]}}}}}`)}, nil
		}}
		d, err := gh.Detail(t.Context(), pr.RefInput{Repository: "org/repo", Number: 42})
		if err != nil {
			t.Fatal(err)
		}
		eq(t, len(d.Checks), 2)
	})
	t.Run("PullRequest.group_keeps_events: timeline rows hold every event once, in order", func(t *testing.T) {
		for seed := 1; seed <= 300; seed++ {
			pick := seeded(seed)
			var events, flat []PREvent
			for i := range pick(20) {
				events = append(events, PREvent{ID: fmt.Sprint(i), Kind: []string{"opened", "commit", "comment", "review", "merged", "closed"}[pick(6)]})
			}
			last := ""
			for _, r := range GroupTimeline(events) {
				eq(t, len(r.Events) > 0, true)
				eq(t, r.Kind == "comments" && last == "comments", false)
				last = r.Kind
				flat = append(flat, r.Events...)
			}
			eq(t, flat, events)
		}
	})
}

func TestGoldenPR(t *testing.T) {
	var f struct {
		Target pr.Context
		Calls  map[string]any
	}
	f = result[struct {
		Target pr.Context
		Calls  map[string]any
	}](decode[any](fixture(t, "pr")))
	s := NewPR(PageBridge{Invoke: func(done func(any, error), args ...any) {
		if args[0] == "target" {
			done(f.Target, nil)
			return
		}
		if args[0] != "call" {
			t.Fatal(args)
		}
		v, ok := f.Calls[args[1].(string)]
		if !ok {
			t.Fatal(args)
		}
		done(v, nil)
	}}, nil)
	v := s.View()
	eq(t, v.Title, "Port the parser to Go")
	eq(t, v.Primary, "merge")
	eq(t, v.Freshness, "This branch is out-of-date with main by 2 commits.")
	eq(t, v.ChecksSummary, "1 of 3 running")
	eq(t, v.ShowMergeMethods && v.ShowAutoMerge && v.ShowDraftToggle, true)
	eq(t, len(v.Comments), 3)
	s.Action("merge", "")
	eq(t, s.View().ConfirmTitle, "Merge pull request?")
	s.ConfirmAction(false)
	s.ShowTab("timeline")
	v = s.View()
	n := 0
	for _, r := range v.Rows {
		n += len(r.Events)
	}
	eq(t, n, 6)
	eq(t, v.Rows[len(v.Rows)-1].Events[0].Kind, "opened")
	s.ShowTab("code")
	v = s.View()
	eq(t, len(v.Files), 3)
	eq(t, v.AllFolded, true)
	eq(t, v.Files[0].Name, "parser/lexer.go")
	eq(t, v.Files[0].Added, 18)
	s.Toggle[v.Files[0].Key] = true
	s.Mode = "split"
	eq(t, s.View().AllFolded, false)
	s.Reviewers()
	eq(t, len(s.View().Candidates) > 0, true)
}

func TestReviewSelectionAndReactions(t *testing.T) {
	var replies []func(any, error)
	s := NewPR(PageBridge{Invoke: func(reply func(any, error), args ...any) { replies = append(replies, reply) }}, &pr.Context{})
	s.Select(pr.Context{Reference: pr.Ref{Repository: "org/repo", Number: 1}})
	replies[0](pr.Detail{Title: "stale"}, nil)
	eq(t, s.Detail.Title, "")
	replies[2](pr.Detail{Title: "new"}, nil)
	replies[3](pr.Activity{}, nil)
	eq(t, s.View().Title, "new")
	s.React("", "heart", true)
	eq(t, s.View().Reactions[""][0].Tooltip, "You reacted with heart emoji")
	replies[4](nil, nil)
	replies[6](pr.Activity{}, nil)
	eq(t, s.View().Reactions[""][0].Count, 1)
	s.Refresh()
	replies[8](pr.Activity{Reactions: []pr.Reaction{{Content: "heart", Count: 2, ViewerHasReacted: true}}}, nil)
	eq(t, len(s.Reactions), 0)
	s.Detail.ViewerPermissions.Comment = true
	s.Slices = []pr.DiffResult{{Patch: filePatch("file", []string{"first", "last"})}}
	s.ToggleFiles()
	f := s.View().Files[0]
	eq(t, f.Folded, false)
	eq(t, s.BeginComment(f, LineRange{Start: 1, End: 2, Side: "right"}), true)
	eq(t, s.FinishComment(" Nice ", false), true)
	eq(t, s.View().Files[0].Pending[0].Body, "Nice")
}
