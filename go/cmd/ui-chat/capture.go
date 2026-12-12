//go:build darwin && skia && native

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Reuse the same page, clock and user actions for both DOM and screenshot.
// Only the development capture tool runs Chromium. The page and tests use Go.
func capture(dir string) {
	out, err := filepath.Abs(dir)
	must(err)
	src := string(read("../spec/golden/capture.mjs"))
	// Playwright hides scrollbars by default. Opt in to the production
	// Chromium configuration for a separate, like-for-like gutter check.
	if os.Getenv("UI_CAPTURE_SCROLLBARS") == "1" {
		src = strings.Replace(src, "const LAUNCH = {", "const LAUNCH = { ignoreDefaultArgs: ['--hide-scrollbars'],", 1)
	}
	dump := string(read("internal/ui/spike/oracle/dump.mjs"))
	start := strings.Index(dump, "const dump = ")
	end := strings.Index(dump, "await browser.close()")
	shot := strings.Index(src, "await page.screenshot(")
	if start < 0 || end < start || shot < 0 {
		panic("golden scripts changed")
	}
	body := strings.Replace(dump[start:end], "outFile", "file + '.json'", 1)
	states := "welcome-light,welcome-dark,connecting,auth,failed,update-toast,conversation,conversation-dark,conversation-unfolded,conversation-jump-latest,conversation-copied-toast,streaming,markdown-top,markdown-table-math,markdown-blocks,markdown-html-source"
	if name := os.Getenv("UI_STATE"); name != "" {
		states = name
	}
	cmd := exec.Command("node", "--input-type=module", "-", "--only", states, "--no-build", "--out", out)
	cmd.Dir = "../spec/golden"
	cmd.Stdin = strings.NewReader(src[:shot] + body + src[shot:])
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	must(cmd.Run())
	for _, name := range strings.Split(states, ",") {
		f := filepath.Join(out, name)
		must(os.Rename(f+".png.json", f+".json"))
	}
}
