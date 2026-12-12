//go:build darwin && skia

package video

import (
	"testing"
)

func TestVideoCard(t *testing.T) {
	m := Manager{}
	defer m.Close()
	n := m.Video("clip.mp4", "")
	if n.Cls != "card video-problem" || n.Kids[1].Kids[0].Kids[0].Text+n.Kids[1].Kids[0].Kids[1].Text != "Cannot play clip.mp4" {
		t.Fatal("missing error card")
	}
	if lines := n.Kids[1].Kids; len(lines) != 3 || lines[2].Cls != "mono dim" || lines[2].Kids[0].Text != "clip.mp4" {
		t.Fatal("missing source path in error card")
	}
}

func TestOffscreenPause(t *testing.T) {
	m := Manager{}
	defer m.Close()
	p := m.Video("/tmp/clip.mp4", "").Content.(*player)
	m.Sweep()
	if !p.Pause {
		t.Fatal("offscreen video did not pause")
	}
	m.Sweep()
	if len(m.players) != 0 {
		t.Fatal("removed video retained")
	}
}
