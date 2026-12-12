package pr

// The six cases of src/main/pr/target.test.ts, each named after its TypeScript test.

import (
	"context"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// TS: "a bare number names a pull request of the current repository"
func TestABareNumberNamesAPullRequestOfTheCurrentRepository(t *testing.T) {
	for _, arg := range []string{"15", " #15 "} {
		if got := ParseTarget(arg); got == nil || *got != (Target{Repository: "", Number: 15}) {
			t.Errorf("ParseTarget(%q) = %+v", arg, got)
		}
	}
}

// TS: "owner/repo#number names the repository too"
func TestOwnerRepoNumberNamesTheRepositoryToo(t *testing.T) {
	got := ParseTarget("backyardbit/claudesaurus#19")
	if got == nil || *got != (Target{Repository: "backyardbit/claudesaurus", Number: 19}) {
		t.Errorf("ParseTarget = %+v", got)
	}
}

// TS: "a pull request URL is read with whatever follows the number"
func TestAPullRequestURLIsReadWithWhateverFollowsTheNumber(t *testing.T) {
	for _, url := range []string{
		"https://github.com/owner/repo.js/pull/15",
		"https://github.com/owner/repo.js/pull/15/files",
		"https://github.com/owner/repo.js/pull/15#discussion_r123",
		"https://github.com/owner/repo.js/pull/15/commits/abc123?w=1",
		"github.com/owner/repo.js/pull/15",
	} {
		if got := ParseTarget(url); got == nil || *got != (Target{Repository: "owner/repo.js", Number: 15}) {
			t.Errorf("ParseTarget(%q) = %+v", url, got)
		}
	}
}

// TS: "anything else names no pull request"
func TestAnythingElseNamesNoPullRequest(t *testing.T) {
	for _, arg := range []string{
		"",
		"#",
		"0",
		"-3",
		"1.5",
		"owner/repo",
		"owner/repo/15",
		"owner/repo#x",
		"https://gitlab.com/owner/repo/pull/15",
		"https://github.com/owner/repo/issues/15",
		"https://github.com/owner/repo/pull/15abc",
		"99999999999999999999",
	} {
		if got := ParseTarget(arg); got != nil {
			t.Errorf("ParseTarget(%q) = %+v, want nil", arg, got)
		}
	}
}

// TS: "a repository from the page is checked before it reaches a request path"
func TestARepositoryFromThePageIsCheckedBeforeItReachesARequestPath(t *testing.T) {
	owner, name, err := SplitRepository("backyardbit/claudesaurus")
	if err != nil || owner != "backyardbit" || name != "claudesaurus" {
		t.Errorf("SplitRepository = %q, %q, %v", owner, name, err)
	}
	for _, bad := range []string{"claudesaurus", "a/b/c", "../etc", "owner/repo?x=1", "-owner/repo", "a b/c"} {
		if _, _, err := SplitRepository(bad); err == nil || !strings.Contains(err.Error(), "not a GitHub repository") {
			t.Errorf("SplitRepository(%q) gave %v", bad, err)
		}
	}
	if number, err := CheckNumber(3); err != nil || number != 3 {
		t.Errorf("CheckNumber(3) = %d, %v", number, err)
	}
	for _, bad := range []float64{0, 1.5} {
		if _, err := CheckNumber(bad); err == nil {
			t.Errorf("CheckNumber(%v) passed", bad)
		}
	}
}

// TS: "gh failures read as what to do about them"
func TestGhFailuresReadAsWhatToDoAboutThem(t *testing.T) {
	code := func(n int) *int { return &n }
	for _, c := range []struct {
		stderr string
		code   int
		want   string
	}{
		{"To get started with GitHub CLI, please run:  gh auth login\n", 4, "not signed in"},
		{"gh: Bad credentials (HTTP 401)", 1, "not signed in"},
		{"gh: API rate limit exceeded for user", 1, "rate limit"},
	} {
		if got := GhFailureMessage(c.stderr, code(c.code)); !regexp.MustCompile(c.want).MatchString(got) {
			t.Errorf("GhFailureMessage(%q) = %q, want it to say %q", c.stderr, got, c.want)
		}
	}
	if got := GhFailureMessage("gh: Could not resolve to a PullRequest with the number of 9.\n", code(1)); got != "GitHub: Could not resolve to a PullRequest with the number of 9." {
		t.Errorf("got %q", got)
	}
	if got := GhFailureMessage("", code(2)); got != "The GitHub CLI failed (exit code 2)." {
		t.Errorf("got %q", got)
	}
}

// Not in the TypeScript tests: the rest of target.ts.

func TestTheWordingOfWhatIsNotAPullRequestOrRepository(t *testing.T) {
	if _, _, err := SplitRepository("a b/c"); err == nil || err.Error() != `"a b/c" is not a GitHub repository name (owner/name).` {
		t.Errorf("got %v", err)
	}
	for number, want := range map[float64]string{
		0:    "0 is not a pull request number.",
		1.5:  "1.5 is not a pull request number.",
		-2:   "-2 is not a pull request number.",
		1e21: "1e+21 is not a pull request number.",
	} {
		if _, err := CheckNumber(number); err == nil || err.Error() != want {
			t.Errorf("CheckNumber(%v) gave %v, want %q", number, err, want)
		}
	}
	// Go's case folding would also take these for "https" and "github"; JavaScript's does not.
	for _, arg := range []string{"http\u017f://github.com/owner/repo/pull/15", "github.com/owner/repo/pull/15\nmore"} {
		if got := ParseTarget(arg); got != nil {
			t.Errorf("ParseTarget(%q) = %+v, want nil", arg, got)
		}
	}
	if got := ParseTarget("HTTPS://WWW.GitHub.COM/Owner/Repo/PULL/15?x"); got == nil || got.Repository != "Owner/Repo" {
		t.Errorf("an upper-case URL gave %+v", got)
	}
}

func TestResolveTargetAsksGhOnlyForABareNumber(t *testing.T) {
	var calls [][]string
	gh := func(_ context.Context, args []string, options RunOptions) (Output, error) {
		calls = append(calls, append([]string{options.Cwd}, args...))
		return Output{Stdout: []byte(`{"nameWithOwner":"owner/repo","extra":1}`)}, nil
	}
	ctx := context.Background()
	if ref, err := ResolveTarget(ctx, gh, "owner/other#4", "/work"); err != nil || ref != (Ref{Repository: "owner/other", Number: 4}) || len(calls) != 0 {
		t.Errorf("named: %+v, %v, %d gh calls", ref, err, len(calls))
	}
	if ref, err := ResolveTarget(ctx, gh, " #15 ", "/work"); err != nil || ref != (Ref{Repository: "owner/repo", Number: 15}) {
		t.Errorf("bare: %+v, %v", ref, err)
	}
	if want := [][]string{{"/work", "repo", "view", "--json", "nameWithOwner"}}; !reflect.DeepEqual(calls, want) {
		t.Errorf("gh calls = %q, want %q", calls, want)
	}

	if _, err := ResolveTarget(ctx, gh, " nope ", "/work"); err == nil || err.Error() != `"nope" is not a pull request. Name a pull request as 15, #15, owner/repo#15, or a github.com pull request URL.` {
		t.Errorf("got %v", err)
	}
	broken := func(context.Context, []string, RunOptions) (Output, error) {
		return Output{Stdout: []byte(`{"nameWithOwner":null}`)}, nil
	}
	want := "Could not tell which GitHub repository /work is (GitHub sent the repository in a form Claudesaurus cannot read (nameWithOwner: Invalid input: expected string, received null).). Name it as owner/repo#15, or paste the pull request's URL."
	if _, err := ResolveTarget(ctx, broken, "15", "/work"); err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}
