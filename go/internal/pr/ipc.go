package pr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// src/main/prIpc.ts: what the viewer's page may ask of the main process, and checking a pull
// request out for a chat.

// Worktrees is the worktree pool that worktree subagents use: claimWorktree, release, occupy and
// worktreePool of src/main/subagents.ts. internal/app gives the viewer internal/worktree's.
type Worktrees interface {
	// Claim takes a free worktree of the repository at repoRoot, or makes one, for the given
	// name, on no branch yet. It returns the worktree's folder.
	Claim(ctx context.Context, repoRoot, name string) (string, error)
	// Release gives a claimed worktree back.
	Release(worktree string)
	// Occupy records that a pane is working in a worktree, so it is not handed out while the
	// pane lives.
	Occupy(worktree, pane string)
	// Pool is the folder the pool's worktrees live in, with symlinks resolved.
	Pool() string
}

// Panes opens Rex panes: openChatPane and focusPane of src/main/rexPanes.ts. internal/app gives
// the viewer internal/rex's.
type Panes interface {
	// OpenChatPane opens a chat beside this pane, working in cwd, with draft in its composer
	// when there is one. theme is the page's terminal theme, passed through untouched. It
	// returns the new pane's block id, or "" when Rex gave none.
	OpenChatPane(ctx context.Context, cwd string, draft *string, theme any) (string, error)
	// FocusPane moves the focus to a pane.
	FocusPane(ctx context.Context, block string) error
}

// ExecFunc runs a program in a folder and returns what it printed. A program that fails gives
// an *ExecError.
type ExecFunc func(ctx context.Context, dir, name string, args ...string) (stdout string, err error)

// ExecError is a program that ran and failed.
type ExecError struct {
	Command string
	Stderr  string
}

func (e *ExecError) Error() string {
	return "Command failed: " + e.Command + "\n" + e.Stderr
}

// Exec runs a program with this process's environment. It is the ExecFunc outside tests.
func Exec(ctx context.Context, dir, name string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = dir
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", &ExecError{Command: strings.Join(append([]string{name}, args...), " "), Stderr: stderr.String()}
		}
		return "", err
	}
	return stdout.String(), nil
}

// Checkout is where a pull request was checked out.
type Checkout struct {
	Cwd                 string
	Branch              *string
	IsOnPullRequestHead bool
}

var holderRe = regexp.MustCompile(`already (?:used by worktree|checked out) at '([^']+)'`)

const suffixLetters = "0123456789abcdefghijklmnopqrstuvwxyz"

// CheckOutPullRequest checks a pull request's branch out for a chat to work in: in a worktree
// from the pool, or ("local") in the checkout dir is in. When the branch is already checked out
// in another pool worktree, that worktree is used instead.
func CheckOutPullRequest(ctx context.Context, run ExecFunc, worktrees Worktrees, dir string, reference Ref, mode string) (Checkout, error) {
	output := func(dir, name string, args ...string) (string, error) {
		stdout, err := run(ctx, dir, name, args...)
		return jsfmt.Trim(stdout), err
	}
	root, err := output(dir, "git", "rev-parse", "--show-toplevel")
	if err != nil || root == "" {
		return Checkout{}, errors.New("This folder is not a git checkout, so there is nowhere to check out.")
	}
	repo, err := output(root, "gh", "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	if err != nil || strings.ToLower(repo) != strings.ToLower(reference.Repository) {
		return Checkout{}, fmt.Errorf("This folder is not a checkout of %s.", reference.Repository)
	}
	number := strconv.Itoa(reference.Number)
	// checkOut returns what went wrong, or "" when the branch is checked out.
	checkOut := func(cwd string) string {
		_, err := run(ctx, cwd, "gh", "pr", "checkout", number, "-R", reference.Repository)
		if err == nil {
			return ""
		}
		var failed *ExecError
		if errors.As(err, &failed) {
			if stderr := jsfmt.Trim(failed.Stderr); stderr != "" {
				return stderr
			}
		}
		return err.Error()
	}

	where := root
	if mode == "worktree" {
		if worktrees == nil {
			return Checkout{}, errors.New("This build has no worktree pool to check out into.")
		}
		suffix := make([]byte, 4)
		for i := range suffix {
			suffix[i] = suffixLetters[rand.Intn(len(suffixLetters))]
		}
		if where, err = worktrees.Claim(ctx, root, "pr-"+number+"-"+string(suffix)); err != nil {
			return Checkout{}, err
		}
	}
	checkoutErr := checkOut(where)
	if holder := holderRe.FindStringSubmatch(checkoutErr); mode == "worktree" && holder != nil && filepath.Dir(holder[1]) == worktrees.Pool() {
		worktrees.Release(where)
		where = filepath.Join(filepath.Dir(where), filepath.Base(holder[1]))
		checkoutErr = checkOut(where)
	}
	var branch *string
	if current, err := output(where, "git", "branch", "--show-current"); err == nil && current != "" {
		branch = &current
	}
	if checkoutErr != "" && branch == nil {
		if where != root {
			worktrees.Release(where)
		}
		return Checkout{}, errors.New(checkoutErr)
	}
	head, headErr := output(where, "git", "rev-parse", "HEAD")
	prHead, prHeadErr := output(where, "gh", "pr", "view", number, "-R", reference.Repository, "--json", "headRefOid", "--jq", ".headRefOid")
	return Checkout{
		Cwd:                 where,
		Branch:              branch,
		IsOnPullRequestHead: headErr == nil && prHeadErr == nil && head == prHead,
	}, nil
}

// IPCOptions bind the page's requests to a window.
type IPCOptions struct {
	// Cwd is the folder the window works in.
	Cwd string
	// Theme is the page's terminal theme, for the panes it opens. Nil means none.
	Theme func() any
	// Target is the pull request this window shows. Nil in a window that is not a viewer (the
	// chat also answers the page's calls, without a bound pull request).
	Target func() Context
	// SendDraft leaves a task in the composer of the chat that opened the viewer, and reports
	// whether it got there. Nil when no chat did.
	SendDraft func(ctx context.Context, text string) bool
	// OnCopy puts text on the clipboard.
	OnCopy func(text string)
	// OnQuit closes the window.
	OnQuit func()
	// Panes and Worktrees are Rex's panes and the worktree pool.
	Panes     Panes
	Worktrees Worktrees
	// Exec runs git and gh for a checkout. Nil means Exec.
	Exec ExecFunc
	// Gh runs gh for the page's calls. Nil means RunGh.
	Gh RunGhFunc
}

// IPC answers the viewer's page. The renderer's page transport calls Invoke for a request that
// wants an answer (the page's target, call and handoff) and Send for one that does not (copy
// and quit). Both take whether the request came from the page itself rather than a frame in it.
type IPC struct {
	options IPCOptions
	once    sync.Once
	github  *GitHub
}

// NewIPC binds the page's requests to a window.
func NewIPC(options IPCOptions) *IPC {
	return &IPC{options: options}
}

// client is the GitHub client, made when the page first calls and kept for the window's life.
func (i *IPC) client() *GitHub {
	i.once.Do(func() {
		i.github = &GitHub{Cwd: i.options.Cwd, Gh: i.options.Gh}
	})
	return i.github
}

type handoff struct {
	Reference Ref
	Prompt    *string
	Checkout  *string
}

// parseHandoff checks a handoff the way prIpc.ts's schema does: a reference, a prompt or null,
// and where to check out or null, each of which must be there.
func parseHandoff(raw json.RawMessage) (handoff, error) {
	bad := func(what string) (handoff, error) {
		return handoff{}, fmt.Errorf("The viewer sent a handoff Claudesaurus cannot read (%s).", what)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return bad("it is not an object")
	}
	var reference struct {
		Repository *string  `json:"repository"`
		Number     *float64 `json:"number"`
	}
	if json.Unmarshal(fields["reference"], &reference) != nil || reference.Repository == nil || reference.Number == nil {
		return bad("reference")
	}
	number := *reference.Number
	if number != math.Trunc(number) || math.Abs(number) > maxSafeInteger || number <= 0 {
		return bad("reference.number")
	}
	parsed := handoff{Reference: Ref{Repository: *reference.Repository, Number: int(number)}}
	prompt, present := fields["prompt"]
	if !present || json.Unmarshal(prompt, &parsed.Prompt) != nil {
		return bad("prompt")
	}
	checkout, present := fields["checkout"]
	if !present || json.Unmarshal(checkout, &parsed.Checkout) != nil {
		return bad("checkout")
	}
	if parsed.Checkout != nil && *parsed.Checkout != "worktree" && *parsed.Checkout != "local" {
		return bad("checkout")
	}
	return parsed, nil
}

// Invoke answers a request from the page: "target" (which pull request this window shows),
// "call" with a method of Methods and its input, or "handoff" with a task for a chat. The value
// it returns is the page's answer, to be sent as JSON; an error's message is what the page shows.
func (i *IPC) Invoke(ctx context.Context, fromViewerPage bool, operation string, args ...json.RawMessage) (any, error) {
	if !fromViewerPage {
		return nil, errors.New("Only the viewer page may ask.")
	}
	arg := func(n int) json.RawMessage {
		if n < len(args) {
			return args[n]
		}
		return json.RawMessage("null")
	}
	switch operation {
	case "target":
		if i.options.Target == nil {
			return nil, errors.New("No pull request target is bound to this window.")
		}
		return i.options.Target(), nil
	case "call":
		var method string
		if err := json.Unmarshal(arg(0), &method); err != nil {
			return nil, fmt.Errorf("Invalid option: expected one of %s", methodList())
		}
		return i.client().Call(ctx, method, arg(1))
	case "handoff":
		return i.handoff(ctx, arg(0))
	}
	return nil, fmt.Errorf("No such request: %s", operation)
}

func (i *IPC) theme() any {
	if i.options.Theme == nil {
		return nil
	}
	return i.options.Theme()
}

func (i *IPC) handoff(ctx context.Context, raw json.RawMessage) (HandoffResult, error) {
	request, err := parseHandoff(raw)
	if err != nil {
		return HandoffResult{}, err
	}
	openChatPane := func(cwd string) (string, error) {
		if i.options.Panes == nil {
			return "", errors.New("Opening a pane needs Rex.")
		}
		return i.options.Panes.OpenChatPane(ctx, cwd, request.Prompt, i.theme())
	}
	if request.Checkout != nil {
		run := i.options.Exec
		if run == nil {
			run = Exec
		}
		checkout, err := CheckOutPullRequest(ctx, run, i.options.Worktrees, i.options.Cwd, request.Reference, *request.Checkout)
		if err != nil {
			return HandoffResult{}, err
		}
		pane, err := openChatPane(checkout.Cwd)
		if err != nil {
			return HandoffResult{}, err
		}
		if *request.Checkout == "worktree" && pane != "" {
			i.options.Worktrees.Occupy(checkout.Cwd, pane)
		}
		return HandoffResult{Chat: "new", Cwd: checkout.Cwd, Branch: checkout.Branch, IsOnPullRequestHead: checkout.IsOnPullRequestHead}, nil
	}
	if i.options.SendDraft != nil && request.Prompt != nil && i.options.SendDraft(ctx, *request.Prompt) {
		return HandoffResult{Chat: "opened-from", Cwd: i.options.Cwd, IsOnPullRequestHead: true}, nil
	}
	if _, err := openChatPane(i.options.Cwd); err != nil {
		return HandoffResult{}, err
	}
	return HandoffResult{Chat: "new", Cwd: i.options.Cwd, IsOnPullRequestHead: true}, nil
}

// Send takes a request from the page that wants no answer: "copy" with the text to put on the
// clipboard, or "quit". Anything else, or anything from a frame inside the page, is ignored.
func (i *IPC) Send(fromViewerPage bool, operation string, args ...json.RawMessage) {
	if !fromViewerPage {
		return
	}
	switch operation {
	case "copy":
		var text string
		if len(args) > 0 && json.Unmarshal(args[0], &text) == nil && !bytes.Equal(bytes.TrimSpace(args[0]), []byte("null")) && i.options.OnCopy != nil {
			i.options.OnCopy(text)
		}
	case "quit":
		if i.options.OnQuit != nil {
			i.options.OnQuit()
		}
	}
}
