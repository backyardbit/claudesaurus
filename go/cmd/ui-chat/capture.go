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
