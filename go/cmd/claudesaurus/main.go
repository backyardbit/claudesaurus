// Command claudesaurus is the launcher and the app in one program. See internal/launcher.
package main

import (
	"context"
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/launcher"
	"github.com/backyardbit/claudesaurus/go/internal/pr"
)

func main() {
	// The seams of launcher.Apps are filled in here as their owners' packages land: Chat (the
	// chat session and its UI), Terminal (internal/term) and Prepare (what a first run has to
	// fetch). The pull request viewer is wired below, up to its own seams.
	os.Exit(launcher.Main(launcher.Apps{
		PullRequest: pullRequestViewer{},
	}))
}

// pullRequestViewer runs `claudesaurus pr` with internal/pr.
type pullRequestViewer struct{}

func (pullRequestViewer) RunPullRequest(ctx context.Context, session launcher.PullRequestSession) int {
	viewer := &pr.Viewer{
		Cwd:      session.Cwd,
		Stderr:   os.Stderr,
		DebugDir: session.DebugDir,
		// Still to plug in, each from its owner's package:
		//   OpenPage    the renderer's page for pr/index.html
		//   Resume      the resume reporter, bound to session.OwnerPid and session.Command
		//   SendToChat  the chat socket's sendToChat
		//   Panes       Rex panes: openChatPane and focusPane
		//   Worktrees   the worktree pool
	}
	var chat *pr.ChatLink
	if session.Chat != nil {
		chat = &pr.ChatLink{Socket: session.Chat.Socket, Block: session.Chat.Block}
	}
	return viewer.Run(ctx, session.Target, chat)
}
