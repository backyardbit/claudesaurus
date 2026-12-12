//go:build !cef

// Command claudesaurus is the whole of Claudesaurus's main process in one program: the
// launcher, the chat, the pull request viewer and the chat's MCP server. See internal/launcher
// for how one program is all of them, and internal/app for the apps.
package main

import (
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/app"
	"github.com/backyardbit/claudesaurus/go/internal/launcher"
)

func main() {
	os.Exit(launcher.Main(app.Apps()))
}
