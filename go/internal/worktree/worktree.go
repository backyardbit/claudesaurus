// Package worktree is the pool of git worktrees that subagents and pull request checkouts work
// in: the port of the pool in src/main/subagents.ts and of the freeing of a failed checkout in
// src/main/prIpc.ts.
//
// The pool is the folder worktrees in Claudesaurus's state folder. Beside each worktree lies a
// file <worktree>.pane that lists the panes working in it. A worktree is free, and the next
// claim reuses it on another branch, once none of those panes exists any more and nothing in
// it is uncommitted.
package worktree

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/chatsocket/jsfmt"
)

const (
	spareWorktrees = 2
	claimFresh     = 600 * time.Second
	lockWait       = 30 * time.Second
	lockPoll       = 50 * time.Millisecond
)

// PaneCheck reports whether a pane still exists.
type PaneCheck func(ctx context.Context, pane string) bool

// Worktree is a worktree of the pool and the branch a subagent works on in it.
type Worktree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// StatePath is a path in Claudesaurus's state folder: $XDG_STATE_HOME/claudesaurus, or
// ~/.local/state/claudesaurus.
func StatePath(parts ...string) string {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(append([]string{base, "claudesaurus"}, parts...)...)
}

func git(ctx context.Context, cwd string, args ...string) (string, error) {
	full := append([]string{"-C", cwd}, args...)
	command := exec.CommandContext(ctx, "git", full...)
	var stderr strings.Builder
	command.Stderr = &stderr
	stdout, err := command.Output()
	if err != nil {
		// The text Node's execFile gives a failed command, which reaches the agent.
		message := "Command failed: git " + strings.Join(full, " ")
		if stderr.Len() > 0 {
			message += "\n" + stderr.String()
		}
		return "", errors.New(message)
	}
	return jsfmt.Trim(string(stdout)), nil
}

// PaneFile is the file that lists the panes working in a worktree.
func PaneFile(worktree string) string {
	return worktree + ".pane"
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// locked runs work while holding the lock of a folder, so that two chats do not claim the
// same worktree. A lock that is not freed in time is taken anyway.
func locked[T any](ctx context.Context, folder string, work func() (T, error)) (T, error) {
	lock := filepath.Join(folder, ".lock")
	giveUp := time.Now().Add(lockWait)
	for os.Mkdir(lock, 0o777) != nil && !time.Now().After(giveUp) {
		select {
		case <-ctx.Done():
			var zero T
			return zero, ctx.Err()
		case <-time.After(lockPoll):
		}
	}
	defer os.RemoveAll(lock)
	return work()
}

// occupants is the panes listed for a worktree; ok is false when nothing lists any.
func occupants(worktree string) (panes []string, ok bool) {
	text, err := os.ReadFile(PaneFile(worktree))
	if err != nil {
		return nil, false
	}
	for _, pane := range strings.Split(string(text), "\n") {
		if pane != "" {
			panes = append(panes, pane)
		}
	}
	return panes, true
}

// Occupy lists a pane as working in a worktree.
func Occupy(worktree, pane string) error {
	file, err := os.OpenFile(PaneFile(worktree), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(pane + "\n"); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// Release gives up a claim on a worktree that no pane was opened in, so that the next claim
// can have it at once.
func Release(worktree string) error {
	return os.Chtimes(PaneFile(worktree), time.Unix(0, 0), time.Unix(0, 0))
}

// isFree reports whether a worktree, on branch (or detached, for ""), can be handed to
// someone else.
func isFree(ctx context.Context, worktree, branch string, paneExists PaneCheck) bool {
	panes, ok := occupants(worktree)
	if !ok {
		return false
	}
	if len(panes) == 0 {
		info, err := os.Stat(PaneFile(worktree))
		if err != nil || time.Since(info.ModTime()) < claimFresh {
			return false
		}
	}
	for _, pane := range panes {
		if paneExists(ctx, pane) {
			return false
		}
	}
	kept := branch
	if kept == "" {
		kept, _ = git(ctx, worktree, "for-each-ref", "--count=1", "--contains", "HEAD")
	}
	if kept == "" {
		return false
	}
	changes, err := git(ctx, worktree, "status", "--porcelain", "-unormal")
	return err == nil && changes == ""
}

// dropMerged deletes a subagent's branch once HEAD holds all of it.
func dropMerged(ctx context.Context, top, branch, head string) {
	if !strings.HasPrefix(branch, "claudesaurus/") {
		return
	}
	if _, err := git(ctx, top, "merge-base", "--is-ancestor", branch, head); err == nil {
		_, _ = git(ctx, top, "branch", "-D", branch)
	}
}

func discard(ctx context.Context, top, worktree, branch, head string) {
	_, _ = git(ctx, top, "worktree", "remove", worktree)
	if exists(worktree) {
		return
	}
	_ = os.Remove(PaneFile(worktree))
	dropMerged(ctx, top, branch, head)
}

func repository(ctx context.Context, cwd string) (string, error) {
	top, err := git(ctx, cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", errors.New("isolation: worktree needs the chat's folder to be in a git repository.")
	}
	return top, nil
}

// Pool is the folder the pool's worktrees are in, made if it is missing, with links resolved
// as git names it.
func Pool() (string, error) {
	folder := StatePath("worktrees")
	if err := os.MkdirAll(folder, 0o777); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(folder)
}

type listed struct{ path, branch string }

// worktrees reads git worktree list --porcelain.
func worktrees(porcelain string) []listed {
	var all []listed
	for _, entry := range strings.Split(porcelain, "\n\n") {
		var found listed
		var hasPath, hasBranch bool
		for _, line := range strings.Split(entry, "\n") {
			if path, ok := strings.CutPrefix(line, "worktree "); ok && !hasPath {
				found.path, hasPath = path, true
			}
			if branch, ok := strings.CutPrefix(line, "branch refs/heads/"); ok && !hasBranch {
				found.branch, hasBranch = branch, true
			}
		}
		if found.path != "" {
			all = append(all, found)
		}
	}
	return all
}

// Claim hands out a worktree of the repository cwd is in, checked out at its HEAD: on a new
// branch, or detached when branch is "". It reuses a free worktree of the pool if there is
// one, makes one named after name otherwise, and removes free ones beyond two to spare. Only
// direct children of the pool folder are the pool's.
func Claim(ctx context.Context, cwd, name, branch string, paneExists PaneCheck) (string, error) {
	top, err := repository(ctx, cwd)
	if err != nil {
		return "", err
	}
	folder := StatePath("worktrees")
	pool, err := Pool()
	if err != nil {
		return "", err
	}
	return locked(ctx, folder, func() (string, error) {
		head, err := git(ctx, top, "rev-parse", "HEAD")
		if err != nil {
			return "", err
		}
		list, err := git(ctx, top, "worktree", "list", "--porcelain")
		if err != nil {
			return "", err
		}
		var free []listed
		for _, entry := range worktrees(list) {
			if entry.path == top || filepath.Dir(entry.path) != pool {
				continue
			}
			if !exists(entry.path) {
				discard(ctx, top, entry.path, entry.branch, head)
			} else if isFree(ctx, entry.path, entry.branch, paneExists) {
				free = append(free, entry)
			}
		}
		onto := []string{"--detach"}
		if branch != "" {
			onto = []string{"--no-track", "-b", branch}
		}
		switched := false
		if len(free) > 0 {
			_, err := git(ctx, free[0].path, append(append([]string{"checkout", "-q"}, onto...), head)...)
			switched = err == nil
		}
		var taken string
		if switched {
			taken = free[0].path
			dropMerged(ctx, top, free[0].branch, head)
		} else {
			taken = filepath.Join(folder, filepath.Base(top)+"-"+name)
			add := []string{"worktree", "add", "--detach"}
			if branch != "" {
				add = []string{"worktree", "add", "-b", branch}
			}
			if _, err := git(ctx, top, append(add, taken, head)...); err != nil {
				return "", err
			}
		}
		if err := os.WriteFile(PaneFile(taken), nil, 0o666); err != nil {
			return "", err
		}
		if len(free) > 1+spareWorktrees {
			for _, extra := range free[1+spareWorktrees:] {
				discard(ctx, top, extra.path, extra.branch, head)
			}
		}
		return taken, nil
	})
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

const base36 = "0123456789abcdefghijklmnopqrstuvwxyz"

// Suffix is four random characters, as Math.random().toString(36).slice(2, 6) gives: what
// keeps the names of worktrees and branches apart.
func Suffix() string {
	suffix := make([]byte, 4)
	for i := range suffix {
		suffix[i] = base36[rand.IntN(len(base36))]
	}
	return string(suffix)
}

// Slug is a title as it appears in the name of a worktree and its branch.
func Slug(title string) string {
	slug := notSlug.ReplaceAllString(strings.ToLower(title), "-")
	slug = strings.TrimSuffix(strings.TrimPrefix(slug, "-"), "-")
	if len(slug) > 32 {
		slug = slug[:32]
	}
	if slug == "" {
		return "task"
	}
	return slug
}

// Taken is the worktree a subagent got, and the folder in it that matches the chat's.
type Taken struct {
	Worktree Worktree
	Cwd      string
}

// Take claims a worktree for a subagent with the given title, on a new branch
// claudesaurus/<title's slug>-<four characters>.
func Take(ctx context.Context, cwd, title string, paneExists PaneCheck) (Taken, error) {
	top, err := repository(ctx, cwd)
	if err != nil {
		return Taken{}, err
	}
	name := Slug(title) + "-" + Suffix()
	branch := "claudesaurus/" + name
	worktree, err := Claim(ctx, top, name, branch, paneExists)
	if err != nil {
		return Taken{}, err
	}
	inside, err := filepath.Rel(top, cwd)
	if err != nil {
		inside = ""
	}
	return Taken{
		Worktree: Worktree{Path: worktree, Branch: branch},
		Cwd:      filepath.Join(worktree, inside),
	}, nil
}

// Owner is the subagent that wants its worktree back: its title, its pane and the worktree
// and branch it worked on.
type Owner struct {
	Title    string
	Pane     string
	Worktree Worktree
}

// Reclaim gives a reopened subagent its worktree back, on its branch. It refuses when
// another subagent is using the worktree, or left uncommitted changes there.
func Reclaim(ctx context.Context, cwd string, owner Owner, paneExists PaneCheck) error {
	top, err := repository(ctx, cwd)
	if err != nil {
		return err
	}
	worktree, branch := owner.Worktree.Path, owner.Worktree.Branch
	if err := os.MkdirAll(filepath.Dir(worktree), 0o777); err != nil {
		return err
	}
	_, err = locked(ctx, filepath.Dir(worktree), func() (struct{}, error) {
		head, err := git(ctx, top, "rev-parse", "HEAD")
		if err != nil {
			return struct{}{}, err
		}
		_, _ = git(ctx, top, "branch", "--no-track", branch, head)
		if !exists(worktree) {
			if _, err := git(ctx, top, "worktree", "add", "-f", worktree, branch); err != nil {
				return struct{}{}, err
			}
		} else {
			on, err := git(ctx, worktree, "branch", "--show-current")
			if err != nil {
				return struct{}{}, err
			}
			panes, _ := occupants(worktree)
			own := on == branch || slices.Contains(panes, owner.Pane)
			if !own && !isFree(ctx, worktree, on, paneExists) {
				return struct{}{}, fmt.Errorf(
					`"%s" cannot be reopened now: another subagent is using its git worktree %s, or left uncommitted changes there. Its commits are on branch %s. Message it again once that worktree is free, or start a new subagent and point it at the branch.`,
					owner.Title, worktree, branch,
				)
			}
			if !own {
				if _, err := git(ctx, worktree, "checkout", "-q", branch); err != nil {
					return struct{}{}, err
				}
			}
		}
		return struct{}{}, os.WriteFile(PaneFile(worktree), nil, 0o666)
	})
	return err
}

var heldElsewhere = regexp.MustCompile(`already (?:used by worktree|checked out) at '([^']+)'`)

// Checkout is where a pull request was checked out, and on which branch ("" when detached).
type Checkout struct {
	Where  string
	Branch string
}

// CheckOut is the part of checkOutPullRequest in src/main/prIpc.ts that deals with the pool.
// It checks a pull request out in root itself, or, with inPool, in a worktree claimed from
// the pool under name (pr-<number>-<four characters>). checkOut runs gh pr checkout in the
// folder it is given and returns what went wrong, nil for success.
//
// When git says another worktree of the pool already holds the branch, the claim is released
// and the checkout repeated there. When the checkout fails and leaves no branch checked out,
// the claimed worktree is released at once and the failure returned.
func CheckOut(
	ctx context.Context, root, name string, inPool bool, paneExists PaneCheck,
	checkOut func(ctx context.Context, dir string) *string,
) (Checkout, error) {
	where := root
	if inPool {
		claimed, err := Claim(ctx, root, name, "", paneExists)
		if err != nil {
			return Checkout{}, err
		}
		where = claimed
	}
	problem := checkOut(ctx, where)
	if inPool && problem != nil {
		if holder := heldElsewhere.FindStringSubmatch(*problem); holder != nil {
			pool, err := Pool()
			if err != nil {
				return Checkout{}, err
			}
			if filepath.Dir(holder[1]) == pool {
				if err := Release(where); err != nil {
					return Checkout{}, err
				}
				where = filepath.Join(filepath.Dir(where), filepath.Base(holder[1]))
				problem = checkOut(ctx, where)
			}
		}
	}
	branch, _ := git(ctx, where, "branch", "--show-current")
	if problem != nil && branch == "" {
		if where != root {
			if err := Release(where); err != nil {
				return Checkout{}, err
			}
		}
		return Checkout{}, errors.New(*problem)
	}
	return Checkout{Where: where, Branch: branch}, nil
}
