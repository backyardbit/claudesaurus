package projects

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/paths"
)

// src/main/projects/links.ts and iconFont.ts.

// OpensInTerminalBrowser reports whether a link is to a page of claude.ai, such as an
// artifact: those are opened in a terminal browser beside the viewer, where the user is signed
// in, and every other link on the computer the user sits at.
func OpensInTerminalBrowser(link string) bool {
	// Read as a browser reads an address: the scheme in any case, with or without its slashes,
	// and the host in any case.
	link = strings.TrimFunc(link, func(r rune) bool { return r <= ' ' })
	if len(link) < 6 || !strings.EqualFold(link[:6], "https:") {
		return false
	}
	parsed, err := url.Parse("https://" + strings.TrimLeft(link[6:], `/\`))
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "claude.ai" || host == "www.claude.ai"
}

// OpenInTerminalBrowser opens a link as a tab of the terminal browser beside the pane, or,
// when that fails (there is none, or several), in a new browser split to the right. launch
// runs terminal-browser with arguments; nil runs the real one.
func OpenInTerminalBrowser(link string, launch func(args []string) error) error {
	if launch == nil {
		launch = func(args []string) error {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			return exec.CommandContext(ctx, "terminal-browser", args...).Run()
		}
	}
	if launch([]string{"new-tab", link}) == nil {
		return nil
	}
	return launch([]string{"open", link, "--split", "right"})
}

// fontInApp is where the Claude desktop app keeps the font it draws project icons with: a file
// inside the archive of its own code.
var fontInApp = []string{"resources", "frame", "shell", "fonts", "anthropicons-variable.woff2"}

// ClaudeIconFontURL is the address of the font the Claude desktop app draws project icons
// with, for the page to draw them the same, and "" when the app is not installed.
//
// The font is inside the app's app.asar. Electron reads into such an archive as if it were a
// folder, so the TypeScript app hands the page the path into it. Nothing else can, so here the
// font is copied out of the archive into the cache once and the copy's address given.
func ClaudeIconFontURL() string {
	for _, folder := range []string{"/Applications", filepath.Join(paths.Home(), "Applications")} {
		archive := filepath.Join(folder, "Claude.app", "Contents", "Resources", "app.asar")
		info, err := os.Stat(archive)
		if err != nil {
			continue
		}
		// A copy is good for as long as the app it came from is unchanged.
		copied := filepath.Join(paths.Cache(), "fonts", "anthropicons-variable-"+info.ModTime().UTC().Format("20060102150405")+".woff2")
		if _, err := os.Stat(copied); err != nil {
			font, err := readFromAsar(archive, fontInApp)
			if err != nil || os.MkdirAll(filepath.Dir(copied), 0o755) != nil || os.WriteFile(copied, font, 0o644) != nil {
				continue
			}
		}
		return (&url.URL{Scheme: "file", Path: copied}).String()
	}
	return ""
}
