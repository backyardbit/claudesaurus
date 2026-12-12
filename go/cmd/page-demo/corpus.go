//go:build darwin

package main

// "page-demo corpus -out DIR page.html..." renders bench/corpus pages through the page host as
// the bench contract asks (800×600 CSS at scale 2, file:// URL, title "ready" and then the
// frames settle), and writes the last frame Go received as DIR/<page>.png, to check the host
// against bench/reference.

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
)

func corpus(args []string) {
	fs := flag.NewFlagSet("corpus", flag.ExitOnError)
	out := fs.String("out", "", "directory for the PNGs")
	cpuRaster := fs.Bool("cpu-raster", false, "rasterize on the CPU")
	fs.Parse(args)
	os.MkdirAll(*out, 0o755)
	logger := log.New(os.Stderr, "corpus: ", log.Lmicroseconds)
	switches := []string{"hide-scrollbars"}
	if *cpuRaster {
		switches = append(switches, "disable-gpu-rasterization")
	}
	cef.Main(cef.Config{Stderr: filepath.Join(*out, "cef.stderr"), Locale: "en-US", Switches: switches}, func() int {
		for _, page := range fs.Args() {
			if err := renderCorpus(logger, page, *out); err != nil {
				fmt.Fprintf(os.Stdout, "%s: %v\n", page, err)
				return 1
			}
		}
		return 0
	})
}

func renderCorpus(logger *log.Logger, page, out string) error {
	abs, _ := filepath.Abs(page)
	host, err := cef.OpenHost(cef.Options{
		Terminal:    goldenTerm{width: 1600, height: 1200},
		URL:         (&url.URL{Scheme: "file", Path: abs}).String(),
		NoBridge:    true,
		Surface:     discard{},
		Scale:       2,
		Zoom:        1,
		ColorScheme: "light",
		Log:         logger.Printf,
	})
	if err != nil {
		return err
	}
	defer func() {
		host.Close()
		<-host.Browser().Closed()
	}()
	g := &goldenRun{log: logger, host: host, scale: 2, contexts: map[int]bool{}}
	deadline := time.Now().Add(15 * time.Second)
	for {
		v, _ := g.eval(0, "document.title")
		var title string
		json.Unmarshal(v, &title)
		if title == "ready" {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("title never became ready")
		}
		time.Sleep(50 * time.Millisecond)
	}
	g.eval(0, "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
	pix, w, h, err := g.capture()
	if err != nil {
		return err
	}
	return cef.WritePNG(filepath.Join(out, strings.TrimSuffix(filepath.Base(page), ".html")+".png"), pix, w, h)
}
