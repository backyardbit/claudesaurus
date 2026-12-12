//go:build darwin

package main

// "page-demo shot" renders a page through the host at a given size, scale and zoom, runs a
// script after a wait, and writes the frame Go received: the CEF side of a comparison with
// Electron's off-screen rendering (the TypeScript app's renderer) at the app's own zoom.
//
//	page-demo shot -url URL -width 800 -height 600 -scale 2 -zoom 0.466 -wait 25s -script JS -out out.png

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
)

func shot(args []string) {
	fs := flag.NewFlagSet("shot", flag.ExitOnError)
	pageURL := fs.String("url", "", "page URL")
	width := fs.Int("width", 800, "view width, CSS pixels")
	height := fs.Int("height", 600, "view height, CSS pixels")
	scale := fs.Float64("scale", 2, "device scale")
	zoom := fs.Float64("zoom", 1, "page zoom")
	wait := fs.Duration("wait", 5*time.Second, "wait before the script")
	script := fs.String("script", "", "JavaScript to run after the wait")
	out := fs.String("out", "shot.png", "PNG to write")
	fs.Parse(args)
	logger := log.New(os.Stderr, "shot: ", log.Lmicroseconds)
	cef.Main(cef.Config{Stderr: *out + ".log", Locale: "en-US"}, func() int {
		host, err := cef.OpenHost(cef.Options{
			Terminal: goldenTerm{width: int(float64(*width) * *scale), height: int(float64(*height) * *scale)},
			URL:      *pageURL,
			NoBridge: true,
			Surface:  discard{},
			Scale:    *scale,
			Zoom:     *zoom,
			Log:      logger.Printf,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer host.Close()
		g := &goldenRun{log: logger, host: host, scale: *scale, contexts: map[int]bool{}}
		time.Sleep(*wait)
		if *script != "" {
			if _, err := g.eval(0, *script); err != nil {
				logger.Println("script:", err)
			}
		}
		time.Sleep(1500 * time.Millisecond)
		pix, w, h, err := g.capture()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return map[bool]int{true: 0, false: 1}[cef.WritePNG(*out, pix, w, h) == nil]
	})
}
