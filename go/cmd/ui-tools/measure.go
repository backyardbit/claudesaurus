//go:build darwin && skia && native

package main

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/celebration"
)

type counts struct{ exact, total, lines, fragments, ink, other int }
type pair struct {
	node *ui.Node
	ref  *oracle
}

func children(n *ui.Node) []*ui.Node {
	var out []*ui.Node
	for _, k := range n.Children() {
		if k.Tag == "anon" {
			out = append(out, children(k)...)
			continue
		}
		if k.IsText && strings.TrimSpace(k.Text) == "" {
			continue
		}
		out = append(out, k)
	}
	return out
}
func debug(format string, a ...any) {
	if os.Getenv("DETAIL") != "" {
		fmt.Printf(format+"\n", a...)
	}
}

// DOM bounding rectangles include CSS scale, unlike the pre-paint layout box.
func screen(n *ui.Node, b [4]float64) [4]float64 {
	for ; n != nil; n = n.Parent {
		if n.S.Scale > 0 {
			scale, x, y := n.ScaleTransform()
			b[0], b[1] = x/2+(b[0]-x/2)*scale, y/2+(b[1]-y/2)*scale
			b[2], b[3] = b[2]*scale, b[3]*scale
		}
	}
	return b
}
func equal(a, b [4]float64) bool {
	for i, x := range a {
		if math.Round(x*128) != math.Round(b[i]*128) {
			return false
		}
	}
	return true
}
func (c *counts) compare(n *ui.Node, o *oracle) {
	if o.Tag == "" {
		c.fragments += max(len(n.Frags), len(o.Lines))
		for i, f := range n.Frags {
			got := [4]float64{f.X / 2, f.Y / 2, f.W / 2, f.H / 2}
			if i < len(o.Lines) && equal(screen(n, got), o.Lines[i]) && strings.TrimSpace(n.Text) == strings.TrimSpace(o.Text) {
				c.lines++
			} else {
				debug("text %q %v want %q %v", n.Text, got, o.Text, o.Lines)
			}
		}
		return
	}
	c.total++
	got := [4]float64{n.X / 2, n.Y / 2, n.W / 2, n.H / 2}
	if equal(screen(n, got), o.Box) && n.Tag == o.Tag {
		c.exact++
	} else {
		debug("%s.%s %v want %s.%s %v", n.Tag, n.Cls, got, o.Tag, o.Cls, o.Box)
	}
	if o.Tag == "svg" || o.Tag == "iframe" {
		return
	}
	kids := children(n)
	for i, k := range o.Children {
		if i < len(kids) {
			c.compare(kids[i], k)
		} else {
			c.compare(&ui.Node{}, k)
		}
	}
	if len(kids) > len(o.Children) {
		debug("extra children %s %d", o.Cls, len(kids)-len(o.Children))
		c.total += len(kids) - len(o.Children)
	}
}
func hover(n *ui.Node, o *oracle) {
	n.Hover = o.Hover
	if n.Tag == "svg" {
		return
	}
	kids := children(n)
	for i, k := range o.Children {
		if i < len(kids) {
			hover(kids[i], k)
		}
	}
}
func rect(b [4]float64) image.Rectangle {
	return image.Rect(int(math.Round(2*b[0])), int(math.Round(2*b[1])), int(math.Round(2*(b[0]+b[2]))), int(math.Round(2*(b[1]+b[3]))))
}
func px(x float64) string { return fmt.Sprintf("%gpx", x) }

// Isolate the widgets from shell layout. Only the allocation of each external
// slot comes from the browser. All descendants are built by the Go renderer.
func (f *fixture) measure(env style.Env) (c counts) {
	v := f.View()
	body := ui.El("div", "")
	root := document(body)
	root.Inline = map[string]string{"background": "var(--bg)"}
	var pairs []pair
	var regions []image.Rectangle
	var notices []*ui.Node
	tools := map[string]*ui.Node{}
	app := f.app()
	defer app.Close()
	app.Tree().Walk(func(n *ui.Node) {
		if id := n.Attr["data-tool"]; id != "" {
			tools[id] = n
		}
		if strings.HasPrefix(n.Cls, "notice ") {
			notices = append(notices, n)
		}
	})
	viewport := image.Rect(0, 0, 1600, 1200)
	clip := viewport
	stage := celebration.Measure(nil, viewport.Dx(), viewport.Dy(), 2)
	var findComposer func(*oracle)
	findComposer = func(o *oracle) {
		if o.Cls == "composer-wrap" {
			stage.Ground = o.Box[1]
			stage.Left = o.Box[0]
			stage.Right = o.Box[0] + o.Box[2]
			return
		}
		for _, kid := range o.Children {
			findComposer(kid)
		}
	}
	findComposer(f.dump.Root)
	var walk func(*oracle)
	walk = func(o *oracle) {
		var n *ui.Node
		switch {
		case o.Cls == "scroller":
			clip = rect(o.Box)
		case o.ID != "":
			n = tools[o.ID]
		case o.Cls == "permission question":
			n = f.prompts.Question(v.Questions[0])
		case strings.HasPrefix(o.Cls, "notice "):
			n = notices[0]
			notices = notices[1:]
		case o.Cls == "working":
			now := int64(f.dump.WorkingTick)
			if now == 0 {
				now = f.Now()
			}
			n = celebration.Working(v, now-*f.TurnStartedAt, false)
		case o.Cls == "plan-pill":
			n = f.prompts.Plan(v)
		case o.Cls == "celebration":
			index := 0
			party := celebration.Party{Stage: stage, PR: v.Celebration.PR, Random: func() float64 { v := f.dump.Random[index]; index++; return v }}
			for _, tick := range f.dump.Timers {
				index = int(tick[1])
				n, _ = party.Frame(tick[0] / 1000)
			}
		case o.Tag == "svg":
			return
		}
		if n == nil {
			for _, k := range o.Children {
				walk(k)
			}
			return
		}
		hover(n, o)
		pairs = append(pairs, pair{n, o})
		box := o.Box
		bounds := rect(box)
		if o.Cls == "plan-pill" || o.Cls == "celebration" {
			clip = viewport
			if o.Cls == "plan-pill" && v.Popover == "plan" {
				regions = append(regions, rect(o.Children[0].Children[1].Box))
			}
		}
		regions = append(regions, bounds.Intersect(clip))
		host := ui.El("div", "", n)
		if n.Cls == "permission question" {
			box[1] -= 7.5
		}
		host.Inline = map[string]string{"position": "absolute", "left": px(box[0]), "top": px(box[1]), "width": px(box[2])}
		body.Add(host)
	}
	walk(f.dump.Root)
	if len(pairs) == 0 {
		panic("no widget slots: " + f.name)
	}
	env.Dark = strings.HasSuffix(f.name, "-dark")
	scene := ui.Scene{Env: env, Zoom: 2, Root: root}
	defer scene.Close()
	frame, _, _, err := scene.Frame(1600, 1200, time.UnixMilli(f.Now()))
	check(err)
	for _, p := range pairs {
		c.compare(p.node, p.ref)
	}
	got := image.NewNRGBA(viewport)
	for i := 0; i < len(frame.Pix); i += 4 {
		got.Pix[i], got.Pix[i+1], got.Pix[i+2], got.Pix[i+3] = frame.Pix[i+2], frame.Pix[i+1], frame.Pix[i], frame.Pix[i+3]
	}
	out, err := os.Create(dir + f.name + ".native.png")
	check(err)
	check(png.Encode(out, got))
	check(out.Close())
	file, err := os.Open(dir + f.name + ".png")
	check(err)
	defer file.Close()
	ref, err := png.Decode(file)
	check(err)
	bare := image.NewNRGBA(viewport)
	canvas, err := paint.Metal(1600, paint.TileHeight(1200))
	check(err)
	defer canvas.Close()
	var cache paint.TileCache
	previous := layout.Zoom
	layout.Zoom = 2
	defer func() { layout.Zoom = previous }()
	// Custom controls draw their own ink rather than going through painter.text.
	root.Walk(func(n *ui.Node) {
		if n.Editor != nil {
			n.Content = nil
		}
	})
	cache.Raster(canvas, root, 1200, true, func(y, end, origin int) {
		tile := canvas.Image()
		copy(bare.Pix[y*bare.Stride:end*bare.Stride], tile.Pix[(y-origin)*tile.Stride:])
	})
	var text []image.Rectangle
	root.Walk(func(n *ui.Node) {
		for _, f := range n.Frags {
			b := screen(n, [4]float64{f.X / 2, f.Y / 2, f.W / 2, f.H / 2})
			text = append(text, image.Rect(int(math.Floor(b[0]*2)), int(math.Floor(b[1]*2)), int(math.Ceil((b[0]+b[2])*2)), int(math.Ceil((b[1]+b[3])*2))))
		}
		if n.Tag == "input" {
			text = append(text, image.Rect(int(n.X), int(n.Y), int(n.X+n.W), int(n.Y+n.H)))
		}
	})
	for _, bounds := range regions {
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				color := got.NRGBAAt(x, y)
				r, g, b, _ := ref.At(x, y).RGBA()
				if color.R == uint8(r>>8) && color.G == uint8(g>>8) && color.B == uint8(b>>8) {
					continue
				}
				ink := false
				for _, line := range text {
					if !image.Pt(x, y).In(line) {
						continue
					}
					for j := y - 1; j <= y+1; j++ {
						for i := x - 1; i <= x+1; i++ {
							if got.NRGBAAt(i, j) != bare.NRGBAAt(i, j) {
								ink = true
							}
						}
					}
				}
				if ink {
					c.ink++
				} else {
					c.other++
				}
			}
		}
	}
	return
}
