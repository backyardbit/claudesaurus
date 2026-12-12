package worktree

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/rex/rextest"
)

// These are the worktree cases of src/main/subagents.test.ts, each named after the TypeScript
// test. They work on git repositories in a temporary folder, with the state folder there too.

var ctx = context.Background()

func gitIn(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", cwd}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, cwd, file string) {
	t.Helper()
	commitText(t, cwd, file, "")
}

func commitText(t *testing.T, cwd, file, text string) {
	t.Helper()
	write(t, filepath.Join(cwd, file), text)
	gitIn(t, cwd, "add", file)
	gitIn(t, cwd, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false",
		"commit", "-q", "-m", file)
}

// scratch is a temporary folder that also holds the state folder.
func scratch(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	return base
}

func repositoryIn(t *testing.T, parent string) string {
	t.Helper()
	repo := filepath.Join(parent, "app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	commitText(t, repo, ".gitignore", "node_modules/\n")
	return repo
}

func newRepository(t *testing.T) string {
	t.Helper()
	return repositoryIn(t, scratch(t))
}

func open(context.Context, string) bool   { return true }
func closed(context.Context, string) bool { return false }

func take(t *testing.T, repo, title string, paneExists PaneCheck) Taken {
	t.Helper()
	taken, err := Take(ctx, repo, title, paneExists)
	if err != nil {
		t.Fatal(err)
	}
	return taken
}

func claim(t *testing.T, repo, name string, paneExists PaneCheck) string {
	t.Helper()
	claimed, err := Claim(ctx, repo, name, "", paneExists)
	if err != nil {
		t.Fatal(err)
	}
	return claimed
}

// finished is a worktree whose subagent ran in pane.
func finished(t *testing.T, repo, title, pane string) Worktree {
	t.Helper()
	taken := take(t, repo, title, open)
	write(t, PaneFile(taken.Worktree.Path), pane)
	return taken.Worktree
}

func current(t *testing.T, worktree string) string {
	t.Helper()
	return gitIn(t, worktree, "branch", "--show-current")
}

func head(t *testing.T, cwd string) string {
	t.Helper()
	return gitIn(t, cwd, "rev-parse", "HEAD")
}

func TestAWorktreeSubagentReusesAFreeWorktreeOnANewBranchWithItsIgnoredFiles(t *testing.T) {
	repo := newRepository(t)
	first := finished(t, repo, "Fix the tests", "block:1")
	if err := os.Mkdir(filepath.Join(first.Path, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(first.Path, "node_modules", "kept"), "")
	commit(t, first.Path, "work")

	second := take(t, repo, "Write the docs", closed)
	if second.Worktree.Path != first.Path || second.Cwd != first.Path {
		t.Errorf("second = %+v, want the worktree %s", second, first.Path)
	}
	if got := current(t, first.Path); got != second.Worktree.Branch {
		t.Errorf("branch = %q, want %q", got, second.Worktree.Branch)
	}
	if head(t, first.Path) != head(t, repo) {
		t.Error("the reused worktree is not at the repository's HEAD")
	}
	if !exists(filepath.Join(first.Path, "node_modules", "kept")) {
		t.Error("the ignored files are gone")
	}
	if exists(filepath.Join(first.Path, "work")) {
		t.Error("the first subagent's work is still checked out")
	}
	if got := gitIn(t, repo, "log", "-1", "--format=%s", first.Branch); got != "work" {
		t.Errorf("the first branch's last commit = %q", got)
	}

	write(t, PaneFile(first.Path), "block:2")
	take(t, repo, "Third", closed)
	if got := gitIn(t, repo, "branch", "--list", second.Worktree.Branch); got != "" {
		t.Errorf("the merged branch is still there: %q", got)
	}
	if got := gitIn(t, repo, "branch", "--list", first.Branch); got == "" {
		t.Error("the branch with work on it is gone")
	}
}

func TestAWorktreeIsNotReusedWhileItsPaneIsOpenItHoldsUncommittedWorkOrNothingSaysWhoHadIt(t *testing.T) {
	repo := newRepository(t)
	live := finished(t, repo, "Live", "block:1")
	starting := take(t, repo, "Starting", open)
	if starting.Worktree.Path == live.Path {
		t.Error("a worktree whose pane is open was reused")
	}

	write(t, filepath.Join(live.Path, "draft"), "unsaved")
	third := take(t, repo, "Third", closed)
	if third.Worktree.Path == live.Path || third.Worktree.Path == starting.Worktree.Path {
		t.Errorf("third = %s", third.Worktree.Path)
	}
	if draft, _ := os.ReadFile(filepath.Join(live.Path, "draft")); string(draft) != "unsaved" {
		t.Errorf("draft = %q", draft)
	}
	if got := current(t, live.Path); got != live.Branch {
		t.Errorf("branch = %q, want %q", got, live.Branch)
	}

	if err := os.Remove(PaneFile(third.Worktree.Path)); err != nil {
		t.Fatal(err)
	}
	fourth := take(t, repo, "Fourth", closed)
	if !exists(third.Worktree.Path) {
		t.Error("a worktree nothing vouches for was removed")
	}
	if fourth.Worktree.Path == third.Worktree.Path {
		t.Error("a worktree nothing vouches for was reused")
	}
}

func TestTwoSubagentsSpawnedAtOnceGetDifferentWorktrees(t *testing.T) {
	repo := newRepository(t)
	free := finished(t, repo, "Done", "block:1")
	var both [2]Taken
	var errs [2]error
	var wait sync.WaitGroup
	for i, title := range []string{"One", "Two"} {
		wait.Add(1)
		go func() {
			defer wait.Done()
			both[i], errs[i] = Take(ctx, repo, title, closed)
		}()
	}
	wait.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatal(errs)
	}
	a, b := both[0].Worktree, both[1].Worktree
	if a.Path == b.Path {
		t.Errorf("both got %s", a.Path)
	}
	if a.Path != free.Path && b.Path != free.Path {
		t.Error("neither got the free worktree")
	}
	if current(t, a.Path) != a.Branch || current(t, b.Path) != b.Branch {
		t.Error("a worktree is not on its subagent's branch")
	}
}

func TestASpawnCopesWithAFolderDeletedByHandADetachedHeadAndAnotherRepositoryOfTheSameName(t *testing.T) {
	base := scratch(t)
	repo := repositoryIn(t, filepath.Join(base, "one"))
	other := repositoryIn(t, filepath.Join(base, "two"))
	theirs := finished(t, other, "Theirs", "block:1")
	gone := finished(t, repo, "Gone", "block:2")
	if err := os.RemoveAll(gone.Path); err != nil {
		t.Fatal(err)
	}
	commit(t, repo, "more")
	gitIn(t, repo, "checkout", "-q", "--detach")

	taken := take(t, repo, "Next", closed)
	if taken.Worktree.Path == theirs.Path || taken.Worktree.Path == gone.Path {
		t.Errorf("taken = %s", taken.Worktree.Path)
	}
	if head(t, taken.Worktree.Path) != head(t, repo) {
		t.Error("the worktree is not at the repository's HEAD")
	}
	if strings.Contains(gitIn(t, repo, "worktree", "list"), gone.Path) {
		t.Error("git still lists the deleted worktree")
	}
	if got := current(t, theirs.Path); got != theirs.Branch {
		t.Errorf("the other repository's worktree is on %q", got)
	}
}

func TestASpawnKeepsTwoFreeWorktreesToSpareAndRemovesTheRest(t *testing.T) {
	repo := newRepository(t)
	first := finished(t, repo, "Task", "block:1")
	second := finished(t, repo, "Task", "block:2")
	third := finished(t, repo, "Task", "block:3")
	unsaved := finished(t, repo, "Task", "block:4")
	write(t, filepath.Join(unsaved.Path, "draft"), "unsaved")
	left := func(worktrees ...Worktree) int {
		count := 0
		for _, worktree := range worktrees {
			if exists(worktree.Path) {
				count++
			}
		}
		return count
	}

	taken := take(t, repo, "Next", closed)
	if !slices.Contains([]string{first.Path, second.Path, third.Path}, taken.Worktree.Path) {
		t.Errorf("taken = %s", taken.Worktree.Path)
	}
	if got := left(first, second, third, unsaved); got != 4 {
		t.Errorf("%d worktrees left, want 4", got)
	}

	fifth := finished(t, repo, "Task", "block:5")
	write(t, PaneFile(taken.Worktree.Path), "block:6")
	last := take(t, repo, "Last", closed)
	if got := left(first, second, third, fifth); got != 3 {
		t.Errorf("%d worktrees left, want 3", got)
	}
	if !exists(unsaved.Path) {
		t.Error("the worktree with unsaved work was removed")
	}
	if !exists(last.Worktree.Path) {
		t.Error("the last worktree is missing")
	}
	if got := len(strings.Split(gitIn(t, repo, "worktree", "list"), "\n")); got != 5 {
		t.Errorf("git lists %d worktrees, want 5", got)
	}
}

func TestAReopenedSubagentGetsItsWorktreeBackOnItsBranchUnlessAnotherHasIt(t *testing.T) {
	repo := newRepository(t)
	first := finished(t, repo, "Fix the tests", "block:1")
	commit(t, first.Path, "work")
	subagent := Owner{Title: "Fix the tests", Pane: "block:1", Worktree: first}
	second := take(t, repo, "Write the docs", closed)
	if second.Worktree.Path != first.Path {
		t.Fatalf("second = %s, want %s", second.Worktree.Path, first.Path)
	}

	write(t, PaneFile(first.Path), "block:2")
	err := Reclaim(ctx, repo, subagent, open)
	if err == nil || !strings.Contains(err.Error(), "Its commits are on branch "+first.Branch) {
		t.Errorf("err = %v", err)
	}
	if got := current(t, first.Path); got != second.Worktree.Branch {
		t.Errorf("branch = %q, want %q", got, second.Worktree.Branch)
	}

	if err := Reclaim(ctx, repo, subagent, closed); err != nil {
		t.Fatal(err)
	}
	if got := current(t, first.Path); got != first.Branch {
		t.Errorf("branch = %q, want %q", got, first.Branch)
	}
	if !exists(filepath.Join(first.Path, "work")) {
		t.Error("the subagent's work is not checked out")
	}

	gitIn(t, first.Path, "checkout", "-q", "-b", "own-branch")
	write(t, PaneFile(first.Path), "block:1")
	if err := Reclaim(ctx, repo, subagent, open); err != nil {
		t.Fatal(err)
	}
	if got := current(t, first.Path); got != "own-branch" {
		t.Errorf("branch = %q, want own-branch", got)
	}

	if err := os.RemoveAll(first.Path); err != nil {
		t.Fatal(err)
	}
	if err := Reclaim(ctx, repo, subagent, closed); err != nil {
		t.Fatal(err)
	}
	if got := current(t, first.Path); got != first.Branch {
		t.Errorf("branch = %q, want %q", got, first.Branch)
	}
	if !exists(filepath.Join(first.Path, "work")) {
		t.Error("the subagent's work is not checked out")
	}
}

// The first half of this TypeScript test, on what Rex says, is in internal/rex.
func TestAPaneCountsAsGoneOnlyWhenRexSaysItsBlockIsNotFound(t *testing.T) {
	unreachable := &rextest.Fake{Reply: func([]string) ([]byte, error) {
		return nil, &rex.ExitError{Code: 4, Stderr: "Error: no Rex server is running at /tmp/rex.sock.\n"}
	}}
	rexDown := func(ctx context.Context, pane string) bool { return rex.BlockExists(ctx, unreachable, pane) }

	repo := newRepository(t)
	first := finished(t, repo, "Fix the tests", "block:1")
	all := []Worktree{
		first,
		finished(t, repo, "Spare", "block:2"),
		finished(t, repo, "Spare", "block:3"),
		finished(t, repo, "Spare", "block:4"),
	}
	taken := take(t, repo, "Next", rexDown)
	for _, worktree := range all {
		if worktree.Path == taken.Worktree.Path {
			t.Errorf("a worktree whose pane may be alive was reused: %s", worktree.Path)
		}
		if !exists(worktree.Path) {
			t.Errorf("a worktree whose pane may be alive was removed: %s", worktree.Path)
		}
	}
	if got := current(t, first.Path); got != first.Branch {
		t.Errorf("branch = %q, want %q", got, first.Branch)
	}

	second := take(t, repo, "Write the docs", closed)
	write(t, PaneFile(second.Worktree.Path), "block:5")
	subagent := Owner{Title: "Fix the tests", Pane: "block:9", Worktree: second.Worktree}
	gitIn(t, second.Worktree.Path, "checkout", "-q", "-b", "someone-else")
	err := Reclaim(ctx, repo, subagent, rexDown)
	if err == nil || !strings.Contains(err.Error(), "cannot be reopened now") {
		t.Errorf("err = %v", err)
	}
	if got := current(t, second.Worktree.Path); got != "someone-else" {
		t.Errorf("branch = %q, want someone-else", got)
	}
}

func TestAPullRequestCheckoutIsDetachedInThePoolHeldByEveryChatInItAndFreedWhenTheyClose(t *testing.T) {
	repo := newRepository(t)
	checkout := claim(t, repo, "pr-7-abcd", closed)
	pool, err := filepath.EvalSymlinks(filepath.Join(os.Getenv("XDG_STATE_HOME"), "claudesaurus", "worktrees"))
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(checkout) != pool {
		t.Errorf("the checkout %s is not in the pool %s", checkout, pool)
	}
	if got := current(t, checkout); got != "" {
		t.Errorf("the checkout is on branch %q", got)
	}
	if head(t, checkout) != head(t, repo) {
		t.Error("the checkout is not at the repository's HEAD")
	}
	if err := Occupy(checkout, "block:1"); err != nil {
		t.Fatal(err)
	}
	if err := Occupy(checkout, "block:2"); err != nil {
		t.Fatal(err)
	}

	second := take(t, repo, "Task", func(_ context.Context, pane string) bool { return pane == "block:2" })
	if second.Worktree.Path == checkout {
		t.Error("a checkout one chat still works in was reused")
	}

	write(t, PaneFile(second.Worktree.Path), "block:3")
	third := take(t, repo, "Task", func(_ context.Context, pane string) bool { return pane == "block:3" })
	if third.Worktree.Path != checkout {
		t.Errorf("third = %s, want the freed checkout %s", third.Worktree.Path, checkout)
	}
	if got := current(t, checkout); got != third.Worktree.Branch {
		t.Errorf("branch = %q, want %q", got, third.Worktree.Branch)
	}
}

func TestADetachedWorktreeIsNotReusedWhileItsCommitIsOnNoBranchAndAReleasedClaimIs(t *testing.T) {
	repo := newRepository(t)
	checkout := claim(t, repo, "pr-8-abcd", closed)
	if err := Occupy(checkout, "block:1"); err != nil {
		t.Fatal(err)
	}
	commit(t, checkout, "fix")
	lost := head(t, checkout)
	other := claim(t, repo, "pr-9-abcd", closed)
	if other == checkout {
		t.Error("a checkout whose commit is on no branch was reused")
	}
	if head(t, checkout) != lost {
		t.Error("the commit on no branch is no longer checked out")
	}

	if err := Release(other); err != nil {
		t.Fatal(err)
	}
	if got := claim(t, repo, "pr-10-abcd", closed); got != other {
		t.Errorf("claimed %s, want the released %s", got, other)
	}
}

func TestATreehouseSlotInsideThePoolFolderIsNeverReusedOrRemoved(t *testing.T) {
	repo := newRepository(t)
	pool := filepath.Join(os.Getenv("XDG_STATE_HOME"), "claudesaurus", "worktrees")
	slot := filepath.Join(pool, ".treehouse", "app-1a2b3c", "1", "app")
	if err := os.MkdirAll(filepath.Dir(slot), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "worktree", "add", "-q", "-b", "slot-work", slot)
	write(t, PaneFile(slot), "block:1")
	for spawn := range 5 {
		taken := take(t, repo, "Task", closed)
		if taken.Worktree.Path == slot {
			t.Error("the treehouse slot was reused")
		}
		write(t, PaneFile(taken.Worktree.Path), "block:"+strconv.Itoa(spawn+2))
	}
	if got := current(t, slot); got != "slot-work" {
		t.Errorf("the slot is on %q", got)
	}
}

// The cases below have no TypeScript test; they pin down what the port must keep.

func TestTheNameOfAWorktreeComesFromTheTitle(t *testing.T) {
	cases := map[string]string{
		"Fix the tests":                         "fix-the-tests",
		"  --Hello, World!--  ":                 "hello-world",
		"":                                      "task",
		"???":                                   "task",
		"Move every subagent of a session into": "move-every-subagent-of-a-session",
		"Ünïcode títle":                         "n-code-t-tle",
	}
	for title, want := range cases {
		if got := Slug(title); got != want {
			t.Errorf("Slug(%q) = %q, want %q", title, got, want)
		}
	}
	repo := newRepository(t)
	inside := filepath.Join(repo, "packages", "web")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	taken := take(t, inside, "Fix the tests", closed)
	name := filepath.Base(taken.Worktree.Path)
	if !strings.HasPrefix(name, "app-fix-the-tests-") || len(name) != len("app-fix-the-tests-")+4 {
		t.Errorf("worktree = %s", name)
	}
	if taken.Worktree.Branch != "claudesaurus/"+strings.TrimPrefix(name, "app-") {
		t.Errorf("branch = %s", taken.Worktree.Branch)
	}
	if taken.Cwd != filepath.Join(taken.Worktree.Path, "packages", "web") {
		t.Errorf("cwd = %s", taken.Cwd)
	}
	_, err := Take(ctx, t.TempDir(), "Fix the tests", closed)
	if err == nil || err.Error() != "isolation: worktree needs the chat's folder to be in a git repository." {
		t.Errorf("outside a repository: err = %v", err)
	}
}

func problem(text string) *string { return &text }

// prIpc.ts, checkOutPullRequest: "Free a pull request worktree at once when its checkout fails".
func TestAFailedPullRequestCheckoutFreesItsWorktreeAtOnce(t *testing.T) {
	repo := newRepository(t)
	var tried []string
	_, err := CheckOut(ctx, repo, "pr-7-abcd", true, closed, func(_ context.Context, dir string) *string {
		tried = append(tried, dir)
		return problem("GraphQL: Could not resolve to a PullRequest with the number of 7.")
	})
	if err == nil || err.Error() != "GraphQL: Could not resolve to a PullRequest with the number of 7." {
		t.Errorf("err = %v", err)
	}
	if len(tried) != 1 || filepath.Base(tried[0]) != "app-pr-7-abcd" {
		t.Fatalf("tried %q", tried)
	}
	if got := claim(t, repo, "pr-8-abcd", closed); got != tried[0] {
		t.Errorf("the next claim got %s, want the freed %s", got, tried[0])
	}
}

func TestAPullRequestCheckoutSucceedsInThePoolOrInTheFolderItself(t *testing.T) {
	repo := newRepository(t)
	done, err := CheckOut(ctx, repo, "pr-7-abcd", true, closed, func(_ context.Context, dir string) *string {
		gitIn(t, dir, "checkout", "-q", "-b", "their-fix")
		return nil
	})
	if err != nil || filepath.Base(done.Where) != "app-pr-7-abcd" || done.Branch != "their-fix" {
		t.Errorf("checkout = %+v, %v", done, err)
	}
	if info, err := os.Stat(PaneFile(done.Where)); err != nil || info.ModTime().Unix() == 0 {
		t.Errorf("the claim on the checkout was released: %v", err)
	}

	local, err := CheckOut(ctx, repo, "pr-9-abcd", false, closed, func(context.Context, string) *string {
		return problem("error: Your local changes would be overwritten by checkout.")
	})
	branch := current(t, repo)
	if err != nil || local.Where != repo || local.Branch != branch {
		t.Errorf("a failed checkout in a folder on a branch = %+v, %v", local, err)
	}

	gitIn(t, repo, "checkout", "-q", "--detach")
	_, err = CheckOut(ctx, repo, "pr-9-abcd", false, closed, func(context.Context, string) *string {
		return problem("no such pull request")
	})
	if err == nil || err.Error() != "no such pull request" {
		t.Errorf("a failed checkout in a detached folder: err = %v", err)
	}
}

func TestAPullRequestAlreadyCheckedOutInThePoolIsOpenedThere(t *testing.T) {
	repo := newRepository(t)
	holder := finished(t, repo, "Their fix", "block:1")
	var tried []string
	done, err := CheckOut(ctx, repo, "pr-7-abcd", true, open, func(_ context.Context, dir string) *string {
		tried = append(tried, dir)
		if dir != holder.Path {
			return problem("fatal: '" + holder.Branch + "' is already used by worktree at '" + holder.Path + "'")
		}
		return nil
	})
	if err != nil || done.Where != holder.Path || done.Branch != holder.Branch {
		t.Errorf("checkout = %+v, %v", done, err)
	}
	if len(tried) != 2 || filepath.Base(tried[0]) != "app-pr-7-abcd" {
		t.Fatalf("tried %q", tried)
	}
	if info, err := os.Stat(PaneFile(tried[0])); err != nil || info.ModTime().Unix() != 0 {
		t.Errorf("the claim that was not needed is still held: %v", err)
	}

	outside := filepath.Join(filepath.Dir(repo), "elsewhere")
	_, err = CheckOut(ctx, repo, "pr-8-abcd", true, open, func(_ context.Context, dir string) *string {
		return problem("fatal: 'x' is already checked out at '" + outside + "'")
	})
	if err == nil || !strings.Contains(err.Error(), "already checked out at") {
		t.Errorf("a holder outside the pool: err = %v", err)
	}
}
