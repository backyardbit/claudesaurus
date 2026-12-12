package state

import (
	"testing"
)

func TestVideo(t *testing.T) {
	t.Run("tells videos from pictures by their extension", func(t *testing.T) {
		for s, w := range map[string]bool{"/tmp/demo.mp4": true, "/tmp/Demo.WEBM": true, "/tmp/screen%20recording.mov": true, "https://example.com/clip.m4v?raw=1": true, "/tmp/shot.png": false, "/tmp/mp4": false} {
			eq(t, IsVideo(s), w)
		}
	})
	t.Run("loads an absolute path as a file, escaping what a URL would read", func(t *testing.T) {
		for _, s := range []string{"/tmp/demo.mp4", "/tmp/my%20demo.mp4", "/tmp/take%20%232.webm"} {
			eq(t, VideoURL(s, "/w"), "file://"+s)
		}
	})
	t.Run("resolves a relative path from the session's folder", func(t *testing.T) {
		eq(t, VideoURL("demo.webm", "/w/app"), "file:///w/app/demo.webm")
		eq(t, VideoURL("./out/demo.webm", "/w/app/"), "file:///w/app/out/demo.webm")
		eq(t, VideoURL("demo.webm", ""), "")
	})
	t.Run("keeps web and file addresses, and gives up on a home-relative path", func(t *testing.T) {
		for _, s := range []string{"https://example.com/a.mp4", "file:///tmp/a.mp4"} {
			eq(t, VideoURL(s, "/w"), s)
		}
		for _, s := range []string{"~/Movies/a.mov", "javascript:alert(1)//a.mp4"} {
			eq(t, VideoURL(s, "/w"), "")
		}
	})
}
