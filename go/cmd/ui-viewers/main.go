//go:build darwin && skia && native

// Command ui-viewers replays local viewer fixtures. Run from the go module.
package main

import (
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/composer"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/math"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/panel"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/pr"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/projects"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/video"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func must(e error) {
	if e != nil {
		log.Fatal(e)
	}
}

var epoch = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
var stamp = regexp.MustCompile(`\{\s*"\$(now|iso)"\s*:\s*(-?\d+)\s*\}`)

func read(path string, v any) {
	b, e := os.ReadFile(path)
	must(e)
	b = stamp.ReplaceAllFunc(b, func(t []byte) []byte {
		m := stamp.FindStringSubmatch(string(t))
		ms, _ := strconv.Atoi(m[2])
		d := epoch.Add(time.Duration(ms) * time.Millisecond)
		if m[1] == "iso" {
			return []byte(d.Format(`"2006-01-02T15:04:05.000Z"`))
		}
		return []byte(strconv.FormatInt(d.UnixMilli(), 10))
	})
	must(json.Unmarshal(b, v))
}

const fixtures = "../spec/golden/fixtures/"

func replay(c *state.Chat, name string) {
	now := epoch.UnixMilli()
	c.Now = func() int64 { return now }
	var f struct{ Messages []json.RawMessage }
	read(fixtures+name+".json", &f)
	for _, step := range f.Messages {
		if include := p.OptionalString(p.Field(step, "$include")); include != nil {
			replay(c, strings.TrimSuffix(*include, ".json"))
			continue
		}
		var pair [2]json.RawMessage
		must(json.Unmarshal(step, &pair))
		var delay int64
		must(json.Unmarshal(pair[0], &delay))
		now += delay
		c.Now = func() int64 { return now }
		m, e := p.DecodeMainMessage(pair[1])
		must(e)
		c.Apply(m)
	}
}
func bridge(calls map[string]any) state.PageBridge {
	return state.PageBridge{Invoke: func(done func(any, error), args ...any) {
		k := args[0].(string)
		if k == "call" {
			k = args[1].(string)
		}
		done(calls[k], nil)
	}}
}
func tree(name string, env style.Env) *ui.Node {
	c := state.NewChat(nil)
	c.Now = func() int64 { return epoch.UnixMilli() + 8000 }
	c.Layout.Viewport = int(env.Width)
	md := markdown.Renderer{Controls: &code.Controls{Chat: c}}
	if strings.HasPrefix(name, "projects-") {
		var calls map[string]any
		read("cmd/ui-viewers/testdata/projects.json", &calls)
		v := projects.Viewer{Page: state.NewProjects(bridge(calls), int(env.Width)), Markdown: md.Render}
		return v.Tree()
	}
	var f struct {
		Target any
		Calls  map[string]any
	}
	read(fixtures+"pr.json", &f)
	f.Calls["target"] = f.Target
	page := state.NewPR(bridge(f.Calls), nil)
	viewer := pr.Viewer{Page: page, Width: int(env.Width), Markdown: md.Render, Dark: env.Dark, Now: c.Now}
	if strings.HasPrefix(name, "pr-") {
		switch name {
		case "pr-actions-menu":
			viewer.Menu = "actions"
		case "pr-timeline":
			page.ShowTab("timeline")
		case "pr-code", "pr-code-diff", "pr-code-split":
			page.ShowTab("code")
			if name != "pr-code" {
				for _, file := range page.View().Files {
					if file.Name == "src/parser.ts" {
						page.ToggleFile(file.Key)
					}
				}
			}
			if name == "pr-code-split" {
				page.Mode = "split"
			}
		}
		return viewer.Tree()
	}
	switch {
	case strings.HasPrefix(name, "side-panel-pr"):
		replay(c, "markdown")
		c.OpenLink(page.Detail.URL)
		c.SetPRState(page.Reference, page.Detail.State)
	case strings.HasPrefix(name, "side-panel-activity"):
		replay(c, "subagents")
		c.OpenSidePanel("activity")
	case name == "side-panel-swarms":
		replay(c, "subagents")
		c.OpenSidePanel("swarms")
	default:
		replay(c, "subagents")
	}
	c.Now = func() int64 { return epoch.UnixMilli() + 8000 }
	viewer.Width = panel.PRViewportWidth(c.Layout.Widths["pr"], int(env.Width))
	pan := panel.Panel{Chat: c, PR: func(string) *ui.Node { return viewer.Content() }}
	var slots shell.Slots
	pan.Bind(&slots)
	movies := &video.Manager{}
	slots.Media = shell.MediaSlots{Math: math.Render, Video: movies.Video, Image: md.Picture}
	dock := composer.New(c, nil)
	slots.Composer = dock.Slot
	slots.Capture = append(slots.Capture, dock.Capture)
	el := ui.El
	slots.Timeline.Tool = func(r state.Row, _ func([]state.Row) []*ui.Node) *ui.Node {
		return el("div", "tool", el("button", "tool-row", el("span", "tool-icon active", subagents.Icon("SquareTerminal", 15, "")), el("span", "tool-label", ui.Text(r.Tool.Label)), el("span", "tool-detail", ui.Text(r.Tool.Detail)), el("span", "tool-meta", el("span", "background-state", ui.Text(r.Tool.Meta)))))
	}
	c.Scroll.Away = name != "subagents-updates"
	root := shell.New(c, slots).Tree()
	main := root.Kids[0].Kids[0].Kids[0].Kids[0]
	scroll := main.Kids[0]
	scroll.Inline = map[string]string{"scrollbar-width": "none"}
	scroll.BeforeScroll = nil
	if name == "subagents-updates" {
		scroll.BeforeScroll = func(n *ui.Node) { n.ScrollY = float64(int(n.MaxScrollY)) }
	}
	if strings.HasPrefix(name, "side-panel-activity") || name == "side-panel-swarms" {
		// The activity fixture opens after the initial user turn scrolls into view.
		scroll.BeforeScroll = func(n *ui.Node) { n.ScrollY = 72 }
	}
	return root
}
func render(name string, w, h int) (term.Frame, *ui.Node) {
	env, e := style.Load("../dist/ui/assets")
	must(e)
	env.Width, env.Height = float64(w)/2, float64(h)/2
	env.Dark = strings.HasSuffix(name, "-dark")
	scene := ui.Scene{Root: tree(name, env), Zoom: 2, Env: env}
	// The standalone reference set predates the production gutter captures.
	scene.Root.Walk(func(n *ui.Node) {
		if n.IsText {
			return
		}
		if n.Inline == nil {
			n.Inline = map[string]string{}
		}
		n.Inline["scrollbar-width"] = "none"
	})
	defer scene.Close()
	_, _, _, e = scene.Frame(w, h, epoch)
	must(e)
	frame, _, _, e := scene.Frame(w, h, epoch.Add(2*time.Second))
	must(e)
	return frame, scene.Root
}
func rgba(f term.Frame) *image.NRGBA {
	im := image.NewNRGBA(image.Rect(0, 0, f.Width, f.Height))
	for i := 0; i < len(f.Pix); i += 4 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = f.Pix[i+2], f.Pix[i+1], f.Pix[i], f.Pix[i+3]
	}
	return im
}
func main() {
	dir := flag.String("compare", "", "Chromium PNG and DOM dump directory")
	name := flag.String("state", "pr-summary", "fixture name")
	dump := flag.String("dump", "", "present to the terminal and save BGRA for term-trace")
	out := flag.String("out", "", "optional directory for native comparisons")
	boxes := flag.Bool("boxes", false, "print CSS element bounds for -state to stderr")
	flag.Parse()
	if *out != "" {
		must(os.MkdirAll(*out, 0755))
	}
	if *dir != "" {
		files, e := filepath.Glob(filepath.Join(*dir, "*.png.json"))
		must(e)
		if len(files) == 0 {
			log.Fatal("no oracle dumps")
		}
		fmt.Println(gfx.GPUName, "state, exact element boxes, text pixels, other pixels")
		for _, file := range files {
			compare(file, *out)
		}
		return
	}
	if *dump != "" {
		t, e := term.Open(term.Options{})
		must(e)
		defer t.Close()
		s := t.NewSurface(term.SurfaceOptions{Z: 1})
		defer s.Close()
		size := t.Size()
		f, _ := render(*name, size.Width, size.Height)
		s.Present(f)
		if !s.Flush(5 * time.Second) {
			panic("terminal flush timed out")
		}
		header := binary.LittleEndian.AppendUint32(nil, uint32(f.Width))
		header = binary.LittleEndian.AppendUint32(header, uint32(f.Height))
		must(os.WriteFile(*dump, append(header, f.Pix...), 0644))
		return
	}
	w, h := 1600, 1200
	if file, err := os.Open(filepath.Join("cmd/ui-viewers/testdata/oracle", *name+".png")); err == nil {
		cfg, err := png.DecodeConfig(file)
		file.Close()
		must(err)
		w, h = cfg.Width, cfg.Height
	}
	f, root := render(*name, w, h)
	if *boxes {
		root.Walk(func(n *ui.Node) {
			if !n.IsText {
				fmt.Fprintln(os.Stderr, n.Tag, n.Cls, n.X/2, n.Y/2, n.W/2, n.H/2)
			}
		})
	}
	must(png.Encode(os.Stdout, rgba(f)))
}
