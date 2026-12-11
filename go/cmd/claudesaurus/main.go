// Command claudesaurus is the launcher and the app in one program. See internal/launcher.
package main

import (
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/launcher"
)

func main() {
	// The seams in launcher.Apps are filled in here as their owners' packages land: the chat
	// (internal/agent with the renderer), the pull request viewer's page (pr.Viewer with the
	// renderer), and the terminal probe (internal/term).
	os.Exit(launcher.Main(launcher.Apps{}))
}
