//go:build darwin && skia

package video

import (
	"testing"
)

func TestVideoCard(t *testing.T) {
	m := Manager{}
	defer m.Close()
	n := m.Video("clip.mp4", "")
	if n.Cls != "card video-problem" || n.Kids[1].Kids[0].Kids[0].Text != "Cannot play clip.mp4" {
		t.Fatal("missing error card")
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
