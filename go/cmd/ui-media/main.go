//go:build darwin && skia && cef

// Command ui-media runs native Markdown slots on a real terminal. Launch
// from the repository root with the built UI assets and a CEF bundle.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/htmlblock"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/math"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/video"
)

const demo = `<style>
body{margin:0}
label{display:block;height:84px;background:#116b77;color:white;padding:12px;cursor:pointer}
input:checked+label{background:#753799}
input{position:absolute;opacity:0}
b{display:block;height:20px;margin-top:12px;animation:pulse .5s steps(1) infinite}
@keyframes pulse{0%{background:#fcbb64}50%{background:#59cfbe}}
</style><input type=checkbox id=check><label for=check>Click to change the background<b></b></label>`

func main() {
	videoPath := flag.String("video", "", "movie path")
	assets := flag.String("assets", "dist/ui/assets", "UI assets")
	zoom := flag.Float64("scale", 2, "screen scale")
	probeOut := flag.String("probe", "", "capture the JSON fence on stdin to this PNG")
	flag.Parse()
	cef.Main(cef.Config{}, func() int {
		if *probeOut != "" {
			if err := capture(*assets, *probeOut); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return 0
		}
		if err := run(*assets, *videoPath, *zoom); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	})
}

func run(assets, path string, z float64) error {
	env, err := style.Load(assets)
	if err != nil {
		return err
	}
	tty, err := term.Open(term.Options{In: os.Stdin, KeyEventTypes: true})
	if err != nil {
		return err
	}
	defer tty.Close()
	surface := tty.NewSurface(term.SurfaceOptions{Z: 1, MaxFPS: 30})
	defer surface.Close()
	scene := ui.Scene{Env: env, Zoom: z}
	defer scene.Close()
	scene.Input.Scale = z
	scene.Input.Copy = tty.SetClipboard
	dirty := make(chan struct{}, 1)
	wake := func() {
		select {
		case dirty <- struct{}{}:
		default:
		}
	}
	previews := htmlblock.Manager{Wake: wake}
	defer previews.Close()
	cwd, _ := os.Getwd()
	movies := video.Manager{Wake: wake, CWD: cwd, WebM: previews.WebM}
	defer movies.Close()
	chat := state.NewChat(func(msg protocol.UiMessage) {
		if cp, ok := msg.(protocol.UiCopy); ok {
			tty.SetClipboard(cp.Text)
		}
	})
	content := `Linear fit $y = \beta_0 + \beta_1 x$

$$\sum_{n=1}^{\infty} \frac{1}{n^2} = \frac{\pi^2}{6}$$

~~~html
` + demo + "\n~~~"
	if path != "" {
		content += "\n\n![Movie](<" + path + ">)"
	}
	chat.Items = []state.Item{{Kind: "assistant", ID: "demo", Text: content}}
	app := shell.New(chat, shell.Slots{Media: shell.MediaSlots{Math: math.Render, Video: movies.Video, Image: markdown.Renderer{}.Picture}, Preview: previews.Preview})
	defer app.Close()
	wake()
	for {
		select {
		case e, ok := <-tty.Events():
			if !ok {
				return nil
			}
			if k, ok := e.(term.KeyEvent); ok && k.Key == "q" && k.Mods.Ctrl {
				return nil
			}
			if _, resize := e.(term.ResizeEvent); resize || scene.Root != nil && scene.Handle(e) {
				wake()
			}
		case <-dirty:
			size := tty.Size()
			if size.Width <= 0 || size.Height <= 0 {
				continue
			}
			scene.Update(app.Tree())
			f, d, again, err := scene.Frame(size.Width, size.Height, time.Now())
			if err != nil {
				return err
			}
			previews.Sweep()
			movies.Sweep()
			if len(d) > 0 {
				surface.Present(f, d...)
			}
			if again {
				time.AfterFunc(time.Second/30, wake)
			}
		}
	}
}
