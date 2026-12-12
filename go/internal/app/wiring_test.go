package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
	"github.com/backyardbit/claudesaurus/go/internal/rex/rextest"
	"github.com/backyardbit/claudesaurus/go/internal/worktree"
)

var ctx = context.Background()

func gitIn(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", cwd}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// newRepository is a git repository in a temporary folder that also holds the state folder,
// and so the pool.
func newRepository(t *testing.T) string {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(base, "state"))
	repo := filepath.Join(base, "app")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("node_modules/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", ".gitignore")
	gitIn(t, repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "first")
	return repo
}

// rexWhere is a Rex in which the panes named open exist and every other is gone.
func rexWhere(open ...string) *rex.Client {
	return &rex.Client{Runner: &rextest.Fake{Reply: func(args []string) ([]byte, error) {
		if len(args) > 2 && args[0] == "block" && args[1] == "inspect" {
			for _, pane := range open {
				if pane == args[len(args)-1] {
					return []byte("{}"), nil
				}
			}
			return nil, &rex.ExitError{Code: 3, Stderr: "block not found"}
		}
		return nil, nil
	}}}
}

var checkedOut = pr.Ref{Repository: "backyardbit/claudesaurus", Number: 7}

// github runs git for real and stands in for gh: the repository is the pull request's, the
// pull request's head is whatever is checked out, and checkout decides what `gh pr checkout`
// does in a folder, returning what it wrote to stderr when it fails.
func github(checkout func(dir string) string, tried *[]string) pr.ExecFunc {
	return func(ctx context.Context, dir, name string, args ...string) (string, error) {
		if name != "gh" {
			return pr.Exec(ctx, dir, name, args...)
		}
		switch strings.Join(args[:2], " ") {
		case "repo view":
			return "backyardbit/claudesaurus\n", nil
		case "pr checkout":
			*tried = append(*tried, dir)
			if problem := checkout(dir); problem != "" {
				return "", &pr.ExecError{Command: "gh pr checkout", Stderr: problem}
			}
			return "", nil
		case "pr view":
			return pr.Exec(ctx, dir, "git", "rev-parse", "HEAD")
		}
		return "", errors.New("gh " + strings.Join(args, " ") + " is not expected")
	}
}

// The pool half of checkOutPullRequest of src/main/prIpc.ts, on real repositories: the pull
// request viewer's checkouts go through the worktree pool that the subagents use.

// "Free a pull request worktree at once when its checkout fails".
func TestAFailedPullRequestCheckoutFreesItsWorktreeAtOnce(t *testing.T) {
	repo := newRepository(t)
	worktrees := pool{rexWhere()}
	var tried []string
	run := github(func(string) string {
		return "GraphQL: Could not resolve to a PullRequest with the number of 7.\n"
	}, &tried)
	_, err := pr.CheckOutPullRequest(ctx, run, worktrees, repo, checkedOut, "worktree")
	if err == nil || err.Error() != "GraphQL: Could not resolve to a PullRequest with the number of 7." {
		t.Errorf("err = %v", err)
	}
	if len(tried) != 1 || !strings.HasPrefix(filepath.Base(tried[0]), "app-pr-7-") || filepath.Dir(tried[0]) != worktrees.Pool() {
		t.Fatalf("tried %q", tried)
	}
	if got, err := worktrees.Claim(ctx, repo, "pr-8-abcd"); err != nil || got != tried[0] {
		t.Errorf("the next claim got %s (%v), want the freed %s", got, err, tried[0])
	}
}

func TestAPullRequestCheckoutSucceedsInThePoolOrInTheFolderItself(t *testing.T) {
	repo := newRepository(t)
	worktrees := pool{rexWhere()}
	var tried []string
	done, err := pr.CheckOutPullRequest(ctx, github(func(dir string) string {
		gitIn(t, dir, "checkout", "-q", "-b", "their-fix")
		return ""
	}, &tried), worktrees, repo, checkedOut, "worktree")
	if err != nil || !strings.HasPrefix(filepath.Base(done.Cwd), "app-pr-7-") || done.Branch == nil || *done.Branch != "their-fix" || !done.IsOnPullRequestHead {
		t.Fatalf("checkout = %+v, %v", done, err)
	}
	if info, err := os.Stat(worktree.PaneFile(done.Cwd)); err != nil || info.ModTime().Unix() == 0 {
		t.Errorf("the claim on the checkout was released: %v", err)
	}
	// The chat that is opened there keeps the worktree for as long as its pane lives.
	worktrees.Occupy(done.Cwd, "block:9")
	if panes, _ := os.ReadFile(worktree.PaneFile(done.Cwd)); !strings.Contains(string(panes), "block:9") {
		t.Errorf("the pane file holds %q", panes)
	}

	branch := gitIn(t, repo, "branch", "--show-current")
	local, err := pr.CheckOutPullRequest(ctx, github(func(string) string {
		return "error: Your local changes would be overwritten by checkout.\n"
	}, &tried), worktrees, repo, checkedOut, "local")
	if err != nil || local.Cwd != repo || local.Branch == nil || *local.Branch != branch {
		t.Errorf("a failed checkout in a folder on a branch = %+v, %v", local, err)
	}

	gitIn(t, repo, "checkout", "-q", "--detach")
	_, err = pr.CheckOutPullRequest(ctx, github(func(string) string { return "no such pull request\n" }, &tried), worktrees, repo, checkedOut, "local")
	if err == nil || err.Error() != "no such pull request" {
		t.Errorf("a failed checkout in a detached folder: err = %v", err)
	}
}

func TestAPullRequestAlreadyCheckedOutInThePoolIsOpenedThere(t *testing.T) {
	repo := newRepository(t)
	// A subagent's worktree, whose pane is still open, holds the pull request's branch.
	worktrees := pool{rexWhere("block:1")}
	holder, err := worktree.Take(ctx, repo, "Their fix", worktrees.rex.BlockExists)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(worktree.PaneFile(holder.Worktree.Path), []byte("block:1"), 0o644); err != nil {
		t.Fatal(err)
	}
	var tried []string
	done, err := pr.CheckOutPullRequest(ctx, github(func(dir string) string {
		if dir != holder.Worktree.Path {
			return "fatal: '" + holder.Worktree.Branch + "' is already used by worktree at '" + holder.Worktree.Path + "'\n"
		}
		return ""
	}, &tried), worktrees, repo, checkedOut, "worktree")
	if err != nil || done.Cwd != holder.Worktree.Path || done.Branch == nil || *done.Branch != holder.Worktree.Branch {
		t.Fatalf("checkout = %+v, %v", done, err)
	}
	if len(tried) != 2 || !strings.HasPrefix(filepath.Base(tried[0]), "app-pr-7-") {
		t.Fatalf("tried %q", tried)
	}
	if info, err := os.Stat(worktree.PaneFile(tried[0])); err != nil || info.ModTime().Unix() != 0 {
		t.Errorf("the claim that was not needed is still held: %v", err)
	}

	outside := filepath.Join(filepath.Dir(repo), "elsewhere")
	_, err = pr.CheckOutPullRequest(ctx, github(func(string) string {
		return "fatal: 'x' is already checked out at '" + outside + "'\n"
	}, &tried), worktrees, repo, checkedOut, "worktree")
	if err == nil || !strings.Contains(err.Error(), "already checked out at") {
		t.Errorf("a holder outside the pool: err = %v", err)
	}
}

// The viewer's panes are Rex's, opened with the terminal's theme whichever way it is held.
func TestTheViewersPanesAreOpenedByRexInTheTerminalsTheme(t *testing.T) {
	fake := &rextest.Fake{Reply: func(args []string) ([]byte, error) {
		if args[0] == "split" {
			return []byte(`{"block_ids":["block:7"]}`), nil
		}
		return nil, nil
	}}
	client := &rex.Client{Runner: fake, Block: "block:1", Command: func() ([]string, error) { return []string{"/bin/claudesaurus"}, nil }}
	theme := agent.TerminalTheme{Background: []float64{0, 0, 0}, Foreground: []float64{255, 255, 255}, Ansi: make([][]float64, 16)}
	for _, held := range []any{theme, &theme} {
		pane, err := panes{client}.OpenChatPane(ctx, "/work", nil, held)
		if err != nil || pane != "block:7" {
			t.Fatalf("pane = %q, %v", pane, err)
		}
		calls := fake.Called("split")
		if last := calls[len(calls)-1]; !strings.Contains(last, "--env "+agent.ThemeEnv+"="+theme.JSON()) {
			t.Errorf("the pane was opened without the theme: %s", last)
		}
	}
	if _, err := (panes{client}).OpenChatPane(ctx, "/work", nil, nil); err != nil {
		t.Fatal(err)
	}
	calls := fake.Called("split")
	if last := calls[len(calls)-1]; strings.Contains(last, agent.ThemeEnv) {
		t.Errorf("a pane without a theme was given one: %s", last)
	}
	if err := (panes{client}).FocusPane(ctx, "block:7"); err != nil || len(fake.Called("focus -s block:7 block:7")) != 1 {
		t.Errorf("focus: %v, calls %q", err, fake.Calls())
	}
}

// What the subagent manager asks about agents is what the agent package knows.
func TestTheSubagentsRegistryIsTheAgentPackages(t *testing.T) {
	var names registry
	if id := names.ResolveAgentID("Codex"); id != agent.ResolveAgentID("codex") || !names.IsSupported(id) {
		t.Errorf("codex is %q", id)
	}
	if names.IsSupported("no-such-agent") || names.UnsupportedAgent("no-such-agent") != agent.UnsupportedAgent("no-such-agent") {
		t.Error("an agent the app does not run was taken")
	}
	if got := names.AgentName(agent.ClaudeID); got != "Claude" {
		t.Errorf("Claude is called %q", got)
	}
}

// How a Go build starts Claude: a copy of the adapter it is pointed at or finds beside itself,
// and otherwise the version it was made for, through npx.
func TestClaudesAdapterIsTheOneNamedOrTheOneNpxFetches(t *testing.T) {
	t.Setenv(AdapterEnv, "")
	fetched := findClaudeAdapter("/usr/local/bin/node")
	if fetched.install.AdapterEntry != "" || fetched.install.Version != ClaudeAdapterVersion {
		t.Errorf("found an adapter: %+v", fetched)
	}
	release, err := fetched.connectors(agent.ConnectorOptions{Home: t.TempDir()}).Resolve(agent.ClaudeID)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := agent.PrepareLaunch(release, fetched.install, installer{}, func(string) {}, "")
	if err != nil || prepared.Name != "Claude" || prepared.Launch.Command != "npx" ||
		!reflect.DeepEqual(prepared.Launch.Args, []string{"--yes", "@agentclientprotocol/claude-agent-acp@" + ClaudeAdapterVersion}) {
		t.Errorf("prepared %+v, %v", prepared, err)
	}

	adapter := filepath.Join(t.TempDir(), "claude-agent-acp")
	if err := os.MkdirAll(filepath.Join(adapter, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(adapter, "dist", "index.js")
	os.WriteFile(entry, nil, 0o644)
	os.WriteFile(filepath.Join(adapter, "package.json"), []byte(`{"name":"x","version":"0.200.1"}`), 0o644)
	t.Setenv(AdapterEnv, entry)
	named := findClaudeAdapter("node")
	if named.install.AdapterEntry != entry || named.install.Version != "0.200.1" || named.fetched != "" {
		t.Errorf("named %+v", named)
	}
	release, err = named.connectors(agent.ConnectorOptions{Home: t.TempDir()}).Resolve(agent.ClaudeID)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err = agent.PrepareLaunch(release, named.install, installer{}, func(string) {}, "")
	if err != nil || prepared.Launch.Command != "node" || !reflect.DeepEqual(prepared.Launch.Args, []string{entry}) {
		t.Errorf("prepared %+v, %v", prepared, err)
	}

	t.Setenv(AdapterEnv, filepath.Join(adapter, "missing.js"))
	if missing := findClaudeAdapter("node"); missing.install.AdapterEntry != "" {
		t.Errorf("an adapter that is not there was taken: %+v", missing)
	}
}

// The version npx is asked for is the one the TypeScript app depends on.
func TestTheAdapterVersionIsPackageJsons(t *testing.T) {
	manifest, err := os.ReadFile(filepath.Join("..", "..", "..", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	wanted, _ := protocol.AsString(protocol.Field(protocol.Field(manifest, "dependencies"), ClaudeAdapterPackage))
	if strings.TrimLeft(wanted, "^~") != ClaudeAdapterVersion {
		t.Errorf("package.json asks for %s %s, this build for %s", ClaudeAdapterPackage, wanted, ClaudeAdapterVersion)
	}
}

// The launcher's check of the terminal: the debug page needs none, and a build that cannot
// draw leaves the terminal alone.
func TestTheTerminalIsOnlyAskedForWhenAPageWillBeDrawnInIt(t *testing.T) {
	check := &terminal{}
	t.Setenv(page.TransportEnv, "jsonl")
	if !check.IsTTY() || !check.SupportsGraphics() || check.take() != nil {
		t.Error("the debug page was refused for want of a terminal")
	}
	t.Setenv(page.TransportEnv, "")
	// Under `go test` standard input is no terminal.
	if check.IsTTY() {
		t.Skip("the test runs in a terminal")
	}
	if !check.SupportsGraphics() || check.take() != nil {
		t.Error("the terminal was opened though nothing can be drawn in it")
	}
	if _, err := page.Open(page.Options{Name: "Claudesaurus"}); !errors.Is(err, page.ErrNoRenderer) {
		t.Errorf("opening a page: %v", err)
	}
}
