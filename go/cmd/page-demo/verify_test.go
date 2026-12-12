//go:build darwin && cefbundle

package main

// Runs "page-demo verify" from the built bundle: the real CEF renderer, the tools fixture, hard
// scrolling, cards opened and folded, a resize, and after every present the simulated kitty
// pane compared with CEF's frame pixel for pixel. Build first, then:
//
//	go/internal/page/cef/build.sh
//	go test -tags cefbundle ./cmd/page-demo -run TestFramesReachTheTerminal -v
//
// (CEF needs the app bundle and the main thread, so the check runs in the bundled binary.)

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFramesReachTheTerminal(t *testing.T) {
	bin, _ := filepath.Abs("../../internal/page/cef/out/page-demo.app/Contents/MacOS/page-demo")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("build the bundle first: go/internal/page/cef/build.sh")
	}
	for _, args := range [][]string{{}, {"-rex"}} {
		out := t.TempDir()
		cmd := exec.Command(bin, append([]string{"verify", "-repo", "../../..", "-out", out}, args...)...)
		err := cmd.Run()
		log, _ := os.ReadFile(filepath.Join(out, "cef.stderr"))
		if err != nil {
			t.Fatalf("verify %v: %v\n%s", args, err, tail(log))
		}
		t.Logf("verify %v:\n%s", args, tail(log))
	}
}

func tail(b []byte) string {
	if len(b) > 1500 {
		b = b[len(b)-1500:]
	}
	return string(b)
}
