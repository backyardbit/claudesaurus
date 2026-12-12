//go:build darwin && skia && cef

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/term/kittysim"
)

func TestHTMLPreviewReachesTheTerminal(t *testing.T) {
	runTerminal(t, "")
}

func TestMovieReachesTheTerminal(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	for _, ext := range []string{"mp4", "mov", "m4v", "webm"} {
		t.Run(ext, func(t *testing.T) { runTerminal(t, ext) })
	}
}

func runTerminal(t *testing.T, ext string) {
	const bundle = "../../internal/page/cef/out/ui-media.app/Contents/MacOS/ui-media"
	if _, err := os.Stat(bundle); err != nil {
		t.Skip("run go/cmd/ui-media/build.sh first")
	}
	master, slave, err := term.OpenPty()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if err := term.SetWinsize(master.Fd(), term.Winsize{Cols: 80, Rows: 32, XPixel: 800, YPixel: 640}); err != nil {
		t.Fatal(err)
	}
	screen := kittysim.New(80, 32, 10, 20)
	screen.ReadShm = term.ReadSharedMemory
	screen.Reply = func(b []byte) { master.Write(b) }
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bundle, "-assets", "../../../dist/ui/assets")
	if ext != "" {
		file := filepath.Join(t.TempDir(), "movie."+ext)
		codec := "libx264"
		if ext == "webm" {
			codec = "libvpx-vp9"
		}
		if data, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=red:size=320x180:rate=10:duration=0.5", "-f", "lavfi", "-i", "color=blue:size=320x180:rate=10:duration=1", "-filter_complex", "[0:v][1:v]concat=n=2:v=1:a=0", "-threads", "2", "-c:v", codec, file).CombinedOutput(); err != nil {
			t.Fatal(string(data), err)
		}
		cmd.Args = append(cmd.Args, "-video", file)
	}
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	changes := make(chan [8]int, 8)
	go func() {
		buf := make([]byte, 65536)
		for {
			n, err := master.Read(buf)
			if err != nil {
				return
			}
			screen.Write(buf[:n])
			if len(screen.Images) == 0 {
				continue
			}
			img := screen.Render()
			var counts [8]int
			for i := 0; i < len(img.Pix); i += 4 {
				r, g, b := img.Pix[i], img.Pix[i+1], img.Pix[i+2]
				if r > 220 && g < 30 && b < 30 {
					counts[5]++
					counts[6] = i / 4 / img.Rect.Dx()
				}
				if r < 30 && g < 30 && b > 220 {
					counts[7]++
				}
				switch [3]byte(img.Pix[i : i+3]) {
				case [3]byte{117, 55, 153}:
					counts[3]++
				case [3]byte{17, 107, 119}:
					counts[4] = i / 4 / img.Rect.Dx()
					counts[0]++
				case [3]byte{252, 187, 100}:
					counts[1]++
				case [3]byte{89, 207, 190}:
					counts[2]++
				}
			}
			select {
			case changes <- counts:
			default:
			}
		}
	}()
	var seen [8]int
	clicked := false
	for {
		select {
		case err := <-done:
			t.Fatalf("early exit: %v", err)
		case counts := <-changes:
			for i, v := range counts {
				seen[i] = max(seen[i], v)
			}
			// The teal area alone must exceed the initial 48 CSS pixel viewport.
			if ext != "" {
				if counts[5] > 30000 && !clicked {
					fmt.Fprintf(master, "\x1b[<0;400;%dM\x1b[<0;400;%dm", counts[6]-110, counts[6]-110)
					clicked = true
				}
				if counts[7] < 30000 || !clicked {
					continue
				}
				master.Write([]byte("\x1b[113;5u"))
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				t.Log("terminal red and blue pixel counts", seen[5], seen[7])
				return
			}
			if seen[0] > 800*96 && seen[1] > 10000 && seen[2] > 10000 {
				if !clicked {
					fmt.Fprintf(master, "\x1b[<0;120;%dM\x1b[<0;120;%dm", counts[4]-20, counts[4]-20)
					clicked = true
				}
				if seen[3] < 50000 {
					continue
				}
				t.Log("terminal pixel counts", seen)
				master.Write([]byte("\x1b[113;5u"))
				if err := <-done; err != nil {
					t.Fatal(err)
				}
				return
			}
		case <-ctx.Done():
			t.Fatalf("missing preview pixels or animation: %v", seen)
		}
	}
}
