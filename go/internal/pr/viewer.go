package pr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
)

// src/main/prViewer.ts: the `claudesaurus pr` window.

// Page is the viewer's page, drawn in the terminal pane. It is the seam for the renderer
// (src/main/page.ts's openPage): whoever provides it loads PageOptions.HTML, carries the page's
// requests on Channel to the IPC it is given, and handles the keys every page has (Ctrl+Q to
// quit, zoom).
type Page interface {
	// SetTitle names the pane.
	SetTitle(title string)
	// SetClipboard puts text on the user's clipboard.
	SetClipboard(text string)
	// Theme is the terminal's theme as the page sees it, or nil. It is only passed on to the
	// panes the viewer opens.
	Theme() any
	// Serve answers the page's requests with ipc until the page is stopped.
	Serve(ctx context.Context, ipc *IPC) error
	// Stop closes the page, which ends Serve.
	Stop()
}

// PageOptions say what page to open.
type PageOptions struct {
	// Name is the pane's name: the pull request, as owner/repo#N.
	Name string
	// HTML is the page to load, relative to the app's pages: pr/index.html.
	HTML string
	// OnQuit runs when the user quits the page with Ctrl+Q.
	OnQuit func()
	// DebugDir is where to record a debug capture, if set (CLAUDESAURUS_DEBUG_DIR).
	DebugDir string
}

// Resume reports to the terminal how to bring this pane back after a restart (the program
// resume protocol, src/main/resume.ts). It is the seam for createResumeReporter, already bound
// to the terminal's token, the owner pid, the command and the working folder; the provider also
// reports again when the process is continued (SIGCONT).
type Resume interface {
	// ReportPullRequest records that this pane shows the pull request named target
	// ({version: 1, kind: "pr", target}).
	ReportPullRequest(target string)
	// Clear withdraws the report, when the user closes the viewer on purpose.
	Clear()
}

// ChatLink is the chat that opened the viewer from a link.
type ChatLink struct {
	// Socket is the chat's socket.
	Socket string
	// Block is the chat's Rex pane, to focus once a task is in its composer. Nil when unknown.
	Block *string
}

// Viewer is the pull request viewer's main process.
type Viewer struct {
	// Cwd is the folder the viewer was started in.
	Cwd string
	// Stderr gets the one line said when the viewer cannot start.
	Stderr io.Writer
	// DebugDir is passed to the page.
	DebugDir string

	// OpenPage opens the viewer's page. This is the renderer's seam; without it the viewer
	// cannot start.
	OpenPage func(options PageOptions) (Page, error)
	// Resume is the resume protocol's seam. Nil means the pane is not reported.
	Resume Resume
	// SendToChat leaves a draft in a chat's composer through its socket (internal/chatsocket:
	// sendToChat(socket, {type: "draft", text})). Nil means tasks always open a new chat.
	SendToChat func(ctx context.Context, socket, text string) error
	// Panes and Worktrees are the seams to internal/rex and internal/subagents.
	Panes     Panes
	Worktrees Worktrees

	// Exec runs git and gh for lookups and checkouts. Nil means Exec.
	Exec ExecFunc
	// Gh runs gh for GitHub's API. Nil means RunGh.
	Gh RunGhFunc
}

// noPullRequest is what the viewer says when it was given no pull request and the branch
// checked out here has none.
const noPullRequest = "This branch has no pull request. Name one: claudesaurus pr 15, claudesaurus pr owner/repo#15, or its URL."

// Run opens the viewer on the pull request named by arg, or on the current branch's when arg is
// empty, and returns the process's exit status once it is closed. chat is the chat that opened
// the viewer, if one did.
func (v *Viewer) Run(ctx context.Context, arg string, chat *ChatLink) int {
	if err := v.run(ctx, arg, chat); err != nil {
		fmt.Fprintf(v.Stderr, "claudesaurus pr: %s\n", err)
		return 1
	}
	return 0
}

func (v *Viewer) run(ctx context.Context, arg string, chat *ChatLink) error {
	if v.OpenPage == nil {
		return errors.New("the pull request viewer's page is not part of this build yet.")
	}
	run := v.Exec
	if run == nil {
		run = Exec
	}
	gh := v.Gh
	if gh == nil {
		gh = RunGh
	}
	if arg == "" {
		url, err := run(ctx, v.Cwd, "gh", "pr", "view", "--json", "url", "--jq", ".url")
		if err != nil {
			return errors.New(noPullRequest)
		}
		arg = jsTrim(url)
	}
	reference, err := ResolveTarget(ctx, gh, arg, v.Cwd)
	if err != nil {
		return err
	}
	target := reference.Repository + "#" + strconv.Itoa(reference.Number)
	if v.Resume != nil {
		v.Resume.ReportPullRequest(target)
	}

	var page Page
	closePage := func() {
		if v.Resume != nil {
			v.Resume.Clear()
		}
		page.Stop()
	}
	page, err = v.OpenPage(PageOptions{
		Name:     target,
		HTML:     filepath.Join("pr", "index.html"),
		OnQuit:   closePage,
		DebugDir: v.DebugDir,
	})
	if err != nil {
		return err
	}
	page.SetTitle(target)

	options := IPCOptions{
		Cwd:       v.Cwd,
		Theme:     page.Theme,
		Target:    func() Context { return Context{Reference: reference, OpenedFromChat: chat != nil} },
		OnCopy:    page.SetClipboard,
		OnQuit:    closePage,
		Panes:     v.Panes,
		Worktrees: v.Worktrees,
		Exec:      run,
		Gh:        gh,
	}
	if chat != nil {
		// A task goes to the chat that opened the viewer, and the focus follows it there.
		options.SendDraft = func(ctx context.Context, text string) bool {
			if v.SendToChat == nil || v.SendToChat(ctx, chat.Socket, text) != nil {
				return false
			}
			if chat.Block != nil && v.Panes != nil {
				if v.Panes.FocusPane(ctx, *chat.Block) != nil {
					return false
				}
			}
			return true
		}
	}
	return page.Serve(ctx, NewIPC(options))
}
