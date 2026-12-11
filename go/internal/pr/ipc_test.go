package pr

// src/main/prIpc.ts and src/main/prViewer.ts have no TypeScript tests. These run them with
// fakes for git, gh, the page, the panes and the worktree pool.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// fakeExec answers git and gh by their command line. A missing answer is a failure.
type fakeExec struct {
	t       *testing.T
	answers map[string]string
	fails   map[string]string
	calls   []string
}

func (f *fakeExec) run(_ context.Context, dir, name string, args ...string) (string, error) {
	line := dir + "$ " + strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, line)
	if stderr, failed := f.fails[line]; failed {
		return "", &ExecError{Command: strings.Join(append([]string{name}, args...), " "), Stderr: stderr}
	}
	if answer, known := f.answers[line]; known {
		return answer, nil
	}
	return "", &ExecError{Command: line, Stderr: "no answer for " + line}
}

type fakeWorktrees struct {
	claimed  []string
	released []string
	occupied []string
}

func (f *fakeWorktrees) Claim(_ context.Context, repoRoot, name string) (string, error) {
	f.claimed = append(f.claimed, repoRoot+" "+name)
	return "/pool/wt-new", nil
}
func (f *fakeWorktrees) Release(worktree string) { f.released = append(f.released, worktree) }
func (f *fakeWorktrees) Occupy(worktree, pane string) {
	f.occupied = append(f.occupied, worktree+" "+pane)
}
func (f *fakeWorktrees) Pool() string { return "/pool" }

type fakePanes struct {
	opened   []string
	focused  []string
	pane     string
	failOpen error
}

func (f *fakePanes) OpenChatPane(_ context.Context, cwd string, draft *string, theme any) (string, error) {
	text := "<none>"
	if draft != nil {
		text = *draft
	}
	f.opened = append(f.opened, cwd+" | "+text+" | "+string(marshal(theme)))
	return f.pane, f.failOpen
}

func (f *fakePanes) FocusPane(_ context.Context, block string) error {
	f.focused = append(f.focused, block)
	return nil
}

var reference = Ref{Repository: "Owner/Repo", Number: 15}

func checkoutAnswers() map[string]string {
	return map[string]string{
		"/work/sub$ git rev-parse --show-toplevel":                                     "/work\n",
		"/work$ gh repo view --json nameWithOwner --jq .nameWithOwner":                 "owner/repo\n",
		"/work$ gh pr checkout 15 -R Owner/Repo":                                       "",
		"/work$ git branch --show-current":                                             "fix\n",
		"/work$ git rev-parse HEAD":                                                    "abc123\n",
		"/work$ gh pr view 15 -R Owner/Repo --json headRefOid --jq .headRefOid":        "abc123\n",
		"/pool/wt-new$ gh pr checkout 15 -R Owner/Repo":                                "",
		"/pool/wt-new$ git branch --show-current":                                      "fix\n",
		"/pool/wt-new$ git rev-parse HEAD":                                             "abc123\n",
		"/pool/wt-new$ gh pr view 15 -R Owner/Repo --json headRefOid --jq .headRefOid": "def456\n",
	}
}

func TestAPullRequestIsCheckedOutHereWithTheCommandsTheTypeScriptRuns(t *testing.T) {
	exec := &fakeExec{t: t, answers: checkoutAnswers()}
	checkout, err := CheckOutPullRequest(context.Background(), exec.run, nil, "/work/sub", reference, "local")
	if err != nil {
		t.Fatal(err)
	}
	if checkout.Cwd != "/work" || checkout.Branch == nil || *checkout.Branch != "fix" || !checkout.IsOnPullRequestHead {
		t.Errorf("checkout = %+v", checkout)
	}
	want := []string{
		"/work/sub$ git rev-parse --show-toplevel",
		"/work$ gh repo view --json nameWithOwner --jq .nameWithOwner",
		"/work$ gh pr checkout 15 -R Owner/Repo",
		"/work$ git branch --show-current",
		"/work$ git rev-parse HEAD",
		"/work$ gh pr view 15 -R Owner/Repo --json headRefOid --jq .headRefOid",
	}
	if !reflect.DeepEqual(exec.calls, want) {
		t.Errorf("ran\n%s\nwant\n%s", strings.Join(exec.calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestAPullRequestIsCheckedOutInAPoolWorktree(t *testing.T) {
	exec := &fakeExec{t: t, answers: checkoutAnswers()}
	pool := &fakeWorktrees{}
	checkout, err := CheckOutPullRequest(context.Background(), exec.run, pool, "/work/sub", reference, "worktree")
	if err != nil {
		t.Fatal(err)
	}
	if checkout.Cwd != "/pool/wt-new" || *checkout.Branch != "fix" || checkout.IsOnPullRequestHead {
		t.Errorf("checkout = %+v", checkout)
	}
	if len(pool.claimed) != 1 || !regexp.MustCompile(`^/work pr-15-[0-9a-z]{4}$`).MatchString(pool.claimed[0]) || len(pool.released) != 0 {
		t.Errorf("claimed %q, released %q", pool.claimed, pool.released)
	}

	// The branch is already out in another worktree of the pool: that one is used instead.
	exec = &fakeExec{t: t, answers: checkoutAnswers(), fails: map[string]string{
		"/pool/wt-new$ gh pr checkout 15 -R Owner/Repo": "fatal: 'fix' is already used by worktree at '/pool/wt-old'\n",
	}}
	exec.answers["/pool/wt-old$ gh pr checkout 15 -R Owner/Repo"] = ""
	exec.answers["/pool/wt-old$ git branch --show-current"] = "fix\n"
	exec.answers["/pool/wt-old$ git rev-parse HEAD"] = "abc123\n"
	exec.answers["/pool/wt-old$ gh pr view 15 -R Owner/Repo --json headRefOid --jq .headRefOid"] = "abc123\n"
	pool = &fakeWorktrees{}
	checkout, err = CheckOutPullRequest(context.Background(), exec.run, pool, "/work/sub", reference, "worktree")
	if err != nil || checkout.Cwd != "/pool/wt-old" || !checkout.IsOnPullRequestHead {
		t.Errorf("checkout = %+v, %v", checkout, err)
	}
	if !reflect.DeepEqual(pool.released, []string{"/pool/wt-new"}) {
		t.Errorf("released %q", pool.released)
	}

	// Held by a checkout outside the pool, with no branch to show for it: the claim is given
	// back and gh's own words are the error.
	exec = &fakeExec{t: t, answers: checkoutAnswers(), fails: map[string]string{
		"/pool/wt-new$ gh pr checkout 15 -R Owner/Repo": "fatal: 'fix' is already checked out at '/elsewhere/repo'\n",
		"/pool/wt-new$ git branch --show-current":       "",
	}}
	pool = &fakeWorktrees{}
	_, err = CheckOutPullRequest(context.Background(), exec.run, pool, "/work/sub", reference, "worktree")
	if err == nil || err.Error() != "fatal: 'fix' is already checked out at '/elsewhere/repo'" || !reflect.DeepEqual(pool.released, []string{"/pool/wt-new"}) {
		t.Errorf("err = %v, released %q", err, pool.released)
	}
}

func TestACheckoutIsRefusedOutsideTheRepositorysCheckout(t *testing.T) {
	exec := &fakeExec{t: t, answers: map[string]string{}}
	_, err := CheckOutPullRequest(context.Background(), exec.run, nil, "/tmp", reference, "local")
	if err == nil || err.Error() != "This folder is not a git checkout, so there is nowhere to check out." {
		t.Errorf("got %v", err)
	}
	exec = &fakeExec{t: t, answers: map[string]string{
		"/tmp$ git rev-parse --show-toplevel":                         "/tmp\n",
		"/tmp$ gh repo view --json nameWithOwner --jq .nameWithOwner": "someone/else\n",
	}}
	_, err = CheckOutPullRequest(context.Background(), exec.run, nil, "/tmp", reference, "local")
	if err == nil || err.Error() != "This folder is not a checkout of Owner/Repo." {
		t.Errorf("got %v", err)
	}
	// A failed checkout that still leaves a branch is reported as where the chat now is.
	exec = &fakeExec{t: t, answers: checkoutAnswers(), fails: map[string]string{"/work$ gh pr checkout 15 -R Owner/Repo": "error: local changes would be overwritten\n"}}
	checkout, err := CheckOutPullRequest(context.Background(), exec.run, nil, "/work/sub", reference, "local")
	if err != nil || checkout.Cwd != "/work" || *checkout.Branch != "fix" {
		t.Errorf("checkout = %+v, %v", checkout, err)
	}
}

func raw(values ...string) []json.RawMessage {
	out := make([]json.RawMessage, len(values))
	for i, value := range values {
		out[i] = json.RawMessage(value)
	}
	return out
}

func TestThePageAsksForItsTargetCallsGitHubAndIsRefusedTheRest(t *testing.T) {
	ghCalls := 0
	ipc := NewIPC(IPCOptions{
		Cwd: "/work",
		Target: func() Context {
			return Context{Reference: Ref{Repository: "owner/repo", Number: 7}, OpenedFromChat: true}
		},
		Gh: func(_ context.Context, args []string, options RunOptions) (Output, error) {
			ghCalls++
			if options.Cwd != "/work" || !reflect.DeepEqual(args, []string{"pr", "close", "7", "--repo", "owner/repo"}) {
				t.Errorf("gh %q in %q", args, options.Cwd)
			}
			return Output{}, nil
		},
	})
	ctx := context.Background()

	target, err := ipc.Invoke(ctx, true, "target")
	if err != nil {
		t.Fatal(err)
	}
	expectJSON(t, target, `{"reference":{"repository":"owner/repo","number":7},"openedFromChat":true}`)

	result, err := ipc.Invoke(ctx, true, "call", raw(`"runAction"`, `{"repository":"owner/repo","number":7,"action":"close"}`)...)
	if err != nil || result != nil || ghCalls != 1 {
		t.Errorf("call gave %v, %v after %d gh calls", result, err, ghCalls)
	}
	// The client is made once and kept.
	if first := ipc.client(); first != ipc.client() {
		t.Error("the GitHub client was made twice")
	}

	for name, c := range map[string]struct {
		fromPage  bool
		operation string
		args      []json.RawMessage
		want      string
	}{
		"a frame":        {false, "target", nil, "Only the viewer page may ask."},
		"no such":        {true, "delete", nil, "No such request: delete"},
		"no method":      {true, "call", raw(`"drop"`, `{}`), `Invalid option: expected one of "detail"|"activity"|"diff"|"diffFileContents"|"runAction"|"comment"|"update"|"updateComment"|"submitReview"|"replyToThread"|"setThreadResolution"|"setReaction"|"reviewerCandidates"|"requestReviewers"`},
		"bad repository": {true, "call", raw(`"detail"`, `{"repository":"../etc","number":7}`), `"../etc" is not a GitHub repository name (owner/name).`},
	} {
		if _, err := ipc.Invoke(ctx, c.fromPage, c.operation, c.args...); err == nil || err.Error() != c.want {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
	if _, err := NewIPC(IPCOptions{}).Invoke(ctx, true, "target"); err == nil || err.Error() != "No pull request target is bound to this window." {
		t.Errorf("got %v", err)
	}
}

func TestCopyAndQuitComeOnlyFromThePage(t *testing.T) {
	var copied []string
	quits := 0
	ipc := NewIPC(IPCOptions{OnCopy: func(text string) { copied = append(copied, text) }, OnQuit: func() { quits++ }})
	ipc.Send(true, "copy", raw(`"some text"`)...)
	ipc.Send(false, "copy", raw(`"from a frame"`)...)
	ipc.Send(true, "copy", raw(`5`)...)
	ipc.Send(true, "copy", raw(`null`)...)
	ipc.Send(true, "copy")
	ipc.Send(true, "quit")
	ipc.Send(false, "quit")
	ipc.Send(true, "other")
	if !reflect.DeepEqual(copied, []string{"some text"}) || quits != 1 {
		t.Errorf("copied %q, quit %d times", copied, quits)
	}
}

func TestATaskGoesToTheChatThatOpenedTheViewerOrToANewOne(t *testing.T) {
	ctx := context.Background()
	handoff := `{"reference":{"repository":"Owner/Repo","number":15},"prompt":"Explain this PR","checkout":null}`
	var drafts []string
	delivered := true
	panes := &fakePanes{pane: "block-9"}
	options := IPCOptions{
		Cwd:   "/work/sub",
		Theme: func() any { return map[string]string{"background": "#000"} },
		SendDraft: func(_ context.Context, text string) bool {
			drafts = append(drafts, text)
			return delivered
		},
		Panes: panes,
	}

	result, err := NewIPC(options).Invoke(ctx, true, "handoff", raw(handoff)...)
	if err != nil {
		t.Fatal(err)
	}
	expectJSON(t, result, `{"chat":"opened-from","cwd":"/work/sub","branch":null,"isOnPullRequestHead":true}`)
	if !reflect.DeepEqual(drafts, []string{"Explain this PR"}) || len(panes.opened) != 0 {
		t.Errorf("drafts %q, panes %q", drafts, panes.opened)
	}

	// The chat is gone: a new one opens beside the viewer, with the task in its composer.
	delivered = false
	result, err = NewIPC(options).Invoke(ctx, true, "handoff", raw(handoff)...)
	if err != nil {
		t.Fatal(err)
	}
	expectJSON(t, result, `{"chat":"new","cwd":"/work/sub","branch":null,"isOnPullRequestHead":true}`)
	if want := []string{`/work/sub | Explain this PR | {"background":"#000"}`}; !reflect.DeepEqual(panes.opened, want) {
		t.Errorf("panes %q, want %q", panes.opened, want)
	}

	// Without a task there is nothing to send: a chat is opened.
	panes.opened, drafts = nil, nil
	options.Theme = nil
	result, err = NewIPC(options).Invoke(ctx, true, "handoff", raw(`{"reference":{"repository":"Owner/Repo","number":15},"prompt":null,"checkout":null}`)...)
	if err != nil || len(drafts) != 0 || !reflect.DeepEqual(panes.opened, []string{"/work/sub | <none> | null"}) {
		t.Errorf("drafts %q, panes %q, %v", drafts, panes.opened, err)
	}
	expectJSON(t, result, `{"chat":"new","cwd":"/work/sub","branch":null,"isOnPullRequestHead":true}`)

	options.Panes = nil
	if _, err := NewIPC(options).Invoke(ctx, true, "handoff", raw(handoff)...); err == nil || err.Error() != "Opening a pane needs Rex." {
		t.Errorf("without Rex: %v", err)
	}
}

func TestACheckedOutPullRequestOpensAChatThere(t *testing.T) {
	ctx := context.Background()
	exec := &fakeExec{t: t, answers: checkoutAnswers()}
	pool := &fakeWorktrees{}
	panes := &fakePanes{pane: "block-9"}
	options := IPCOptions{
		Cwd:       "/work/sub",
		SendDraft: func(context.Context, string) bool { t.Error("a checkout sent its task to the old chat"); return true },
		Panes:     panes,
		Worktrees: pool,
		Exec:      exec.run,
	}
	result, err := NewIPC(options).Invoke(ctx, true, "handoff", raw(`{"reference":{"repository":"Owner/Repo","number":15},"prompt":"Fix it","checkout":"worktree"}`)...)
	if err != nil {
		t.Fatal(err)
	}
	expectJSON(t, result, `{"chat":"new","cwd":"/pool/wt-new","branch":"fix","isOnPullRequestHead":false}`)
	if !reflect.DeepEqual(panes.opened, []string{"/pool/wt-new | Fix it | null"}) || !reflect.DeepEqual(pool.occupied, []string{"/pool/wt-new block-9"}) {
		t.Errorf("panes %q, occupied %q", panes.opened, pool.occupied)
	}

	pool.occupied, panes.opened = nil, nil
	result, err = NewIPC(options).Invoke(ctx, true, "handoff", raw(`{"reference":{"repository":"Owner/Repo","number":15},"prompt":null,"checkout":"local"}`)...)
	if err != nil {
		t.Fatal(err)
	}
	expectJSON(t, result, `{"chat":"new","cwd":"/work","branch":"fix","isOnPullRequestHead":true}`)
	if len(pool.occupied) != 0 || !reflect.DeepEqual(panes.opened, []string{"/work | <none> | null"}) {
		t.Errorf("panes %q, occupied %q", panes.opened, pool.occupied)
	}

	for name, bad := range map[string]string{
		"no prompt":     `{"reference":{"repository":"Owner/Repo","number":15},"checkout":null}`,
		"no checkout":   `{"reference":{"repository":"Owner/Repo","number":15},"prompt":null}`,
		"bad checkout":  `{"reference":{"repository":"Owner/Repo","number":15},"prompt":null,"checkout":"remote"}`,
		"bad number":    `{"reference":{"repository":"Owner/Repo","number":1.5},"prompt":null,"checkout":null}`,
		"zero":          `{"reference":{"repository":"Owner/Repo","number":0},"prompt":null,"checkout":null}`,
		"no reference":  `{"prompt":null,"checkout":null}`,
		"not an object": `null`,
	} {
		if _, err := NewIPC(options).Invoke(ctx, true, "handoff", raw(bad)...); err == nil || !strings.Contains(err.Error(), "cannot read") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

type fakePage struct {
	title     string
	clipboard []string
	stopped   int
	serve     func(ipc *IPC) error
}

func (f *fakePage) SetTitle(title string)    { f.title = title }
func (f *fakePage) SetClipboard(text string) { f.clipboard = append(f.clipboard, text) }
func (f *fakePage) Theme() any               { return "the theme" }
func (f *fakePage) Stop()                    { f.stopped++ }
func (f *fakePage) Serve(_ context.Context, ipc *IPC) error {
	if f.serve != nil {
		return f.serve(ipc)
	}
	return nil
}

type fakeResume struct{ events []string }

func (f *fakeResume) ReportPullRequest(target string) { f.events = append(f.events, "report "+target) }
func (f *fakeResume) Clear()                          { f.events = append(f.events, "clear") }

func TestTheViewerOpensThePullRequestOfTheBranchWhenNoneIsNamed(t *testing.T) {
	exec := &fakeExec{t: t, answers: map[string]string{"/work$ gh pr view --json url --jq .url": "https://github.com/owner/repo/pull/21\n"}}
	page := &fakePage{}
	resume := &fakeResume{}
	panes := &fakePanes{}
	var opened PageOptions
	var stderr bytes.Buffer
	var sent []string
	viewer := &Viewer{
		Cwd:      "/work",
		Stderr:   &stderr,
		DebugDir: "/tmp/debug",
		Exec:     exec.run,
		Gh: func(context.Context, []string, RunOptions) (Output, error) {
			t.Error("gh was asked for the repository although the URL names it")
			return Output{}, nil
		},
		Resume: resume,
		Panes:  panes,
		SendToChat: func(_ context.Context, socket, text string) error {
			sent = append(sent, socket+" "+text)
			return nil
		},
		OpenPage: func(options PageOptions) (Page, error) {
			opened = options
			return page, nil
		},
	}
	block := "chat-block"
	page.serve = func(ipc *IPC) error {
		ctx := context.Background()
		target, err := ipc.Invoke(ctx, true, "target")
		if err != nil {
			t.Error(err)
		}
		expectJSON(t, target, `{"reference":{"repository":"owner/repo","number":21},"openedFromChat":true}`)
		result, err := ipc.Invoke(ctx, true, "handoff", raw(`{"reference":{"repository":"owner/repo","number":21},"prompt":"Ask","checkout":null}`)...)
		if err != nil {
			t.Error(err)
		}
		expectJSON(t, result, `{"chat":"opened-from","cwd":"/work","branch":null,"isOnPullRequestHead":true}`)
		ipc.Send(true, "copy", raw(`"copied"`)...)
		ipc.Send(true, "quit")
		return nil
	}

	if status := viewer.Run(context.Background(), "", &ChatLink{Socket: "/tmp/chat.sock", Block: &block}); status != 0 {
		t.Fatalf("status %d, stderr %q", status, stderr.String())
	}
	if opened.Name != "owner/repo#21" || opened.HTML != "pr/index.html" || opened.DebugDir != "/tmp/debug" || page.title != "owner/repo#21" {
		t.Errorf("opened %+v, title %q", opened, page.title)
	}
	if !reflect.DeepEqual(sent, []string{"/tmp/chat.sock Ask"}) || !reflect.DeepEqual(panes.focused, []string{"chat-block"}) {
		t.Errorf("sent %q, focused %q", sent, panes.focused)
	}
	if !reflect.DeepEqual(page.clipboard, []string{"copied"}) || page.stopped != 1 {
		t.Errorf("clipboard %q, stopped %d", page.clipboard, page.stopped)
	}
	// Quitting on purpose withdraws the resume report; Ctrl+Q does the same.
	if !reflect.DeepEqual(resume.events, []string{"report owner/repo#21", "clear"}) {
		t.Errorf("resume: %q", resume.events)
	}
	opened.OnQuit()
	if page.stopped != 2 || len(resume.events) != 3 {
		t.Errorf("Ctrl+Q: stopped %d, resume %q", page.stopped, resume.events)
	}
}

func TestTheViewerSaysWhyItCannotStart(t *testing.T) {
	run := func(viewer *Viewer, arg string) string {
		var stderr bytes.Buffer
		viewer.Stderr = &stderr
		if viewer.OpenPage == nil {
			viewer.OpenPage = func(PageOptions) (Page, error) { return &fakePage{}, nil }
		}
		if status := viewer.Run(context.Background(), arg, nil); status != 1 {
			t.Errorf("%q: status %d", arg, status)
		}
		return stderr.String()
	}
	none := &fakeExec{t: t, answers: map[string]string{}}
	if got := run(&Viewer{Cwd: "/work", Exec: none.run}, ""); got != "claudesaurus pr: This branch has no pull request. Name one: claudesaurus pr 15, claudesaurus pr owner/repo#15, or its URL.\n" {
		t.Errorf("got %q", got)
	}
	if got := run(&Viewer{Cwd: "/work", Exec: none.run}, "nope"); got != "claudesaurus pr: \"nope\" is not a pull request. Name a pull request as 15, #15, owner/repo#15, or a github.com pull request URL.\n" {
		t.Errorf("got %q", got)
	}
	noRepo := func(context.Context, []string, RunOptions) (Output, error) {
		return Output{}, errors.New("GitHub: no git remotes found")
	}
	if got := run(&Viewer{Cwd: "/work", Exec: none.run, Gh: noRepo}, "15"); got != "claudesaurus pr: Could not tell which GitHub repository /work is (GitHub: no git remotes found). Name it as owner/repo#15, or paste the pull request's URL.\n" {
		t.Errorf("got %q", got)
	}
	failing := &Viewer{Cwd: "/work", OpenPage: func(PageOptions) (Page, error) { return nil, errors.New("no terminal to draw in") }}
	if got := run(failing, "owner/repo#3"); got != "claudesaurus pr: no terminal to draw in\n" {
		t.Errorf("got %q", got)
	}
	var stderr bytes.Buffer
	if status := (&Viewer{Cwd: "/work", Stderr: &stderr}).Run(context.Background(), "owner/repo#3", nil); status != 1 || stderr.String() != "claudesaurus pr: the pull request viewer's page is not part of this build yet.\n" {
		t.Errorf("without a page: %d, %q", status, stderr.String())
	}

	// A viewer no chat opened says so, and its tasks open a new chat.
	page := &fakePage{}
	panes := &fakePanes{}
	page.serve = func(ipc *IPC) error {
		target, _ := ipc.Invoke(context.Background(), true, "target")
		expectJSON(t, target, `{"reference":{"repository":"owner/repo","number":3},"openedFromChat":false}`)
		result, err := ipc.Invoke(context.Background(), true, "handoff", raw(`{"reference":{"repository":"owner/repo","number":3},"prompt":"Ask","checkout":null}`)...)
		if err != nil {
			t.Error(err)
		}
		expectJSON(t, result, `{"chat":"new","cwd":"/work","branch":null,"isOnPullRequestHead":true}`)
		return nil
	}
	alone := &Viewer{Cwd: "/work", Stderr: &stderr, Panes: panes, OpenPage: func(PageOptions) (Page, error) { return page, nil }}
	if status := alone.Run(context.Background(), "owner/repo#3", nil); status != 0 || !reflect.DeepEqual(panes.opened, []string{`/work | Ask | "the theme"`}) {
		t.Errorf("status %d, panes %q", status, panes.opened)
	}
}
