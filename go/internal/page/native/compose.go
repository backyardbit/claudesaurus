//go:build darwin && native && skia

package native

import (
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/projects"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/celebration"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/composer"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
	mathview "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/math"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/panel"
	prview "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/pr"
	projectview "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/projects"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/prompts"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/tools"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/video"
)

func (b Bridge) channel(ch string) state.PageBridge {
	return state.PageBridge{Send: func(a ...any) {
		if b.Send != nil {
			b.Send(ch, a...)
		}
	}, Invoke: func(done func(any, error), a ...any) {
		if b.Typed != nil {
			b.Typed(ch, done, a...)
		}
	}}
}

type previews interface {
	Preview(key, language, source string) *ui.Node
	WebM(key, src, title string) *ui.Node
	Sweep()
	Close()
}

var openPreviews func(func()) previews

// Document owns each widget for the lifetime of one terminal page.
type Document struct {
	Chat          *state.Chat
	Composer      *composer.Widget
	PR            *prview.Viewer
	Projects      *projectview.Viewer
	app           *shell.App
	panel         panel.Panel
	anim          celebration.View
	scene         *ui.Scene
	width, height int
	dark          bool
	timer         *time.Timer
	previews      previews
	videos        video.Manager
}

func Compose(o page.Options, b Bridge) View {
	d := &Document{width: 800, height: 600}
	c := state.NewChat(func(m protocol.UiMessage) {
		if o.HTML == "ui/index.html" && b.Send != nil {
			b.Send(page.ChannelUI, m)
		}
	})
	controls := &code.Controls{Chat: c}
	wake := b.Redraw
	if wake == nil {
		wake = func() {
			if b.Schedule != nil {
				b.Schedule(func() {})
			}
		}
	}
	d.videos.CWD, _ = os.Getwd()
	d.videos.Wake = wake
	if openPreviews != nil {
		d.previews = openPreviews(wake)
		controls.Preview = d.previews.Preview
		d.videos.WebM = d.previews.WebM
	}
	md := markdown.Renderer{Controls: controls, Media: markdown.Media{
		Math: mathview.Render, Video: d.videos.Video,
		Image: func(src, alt, title string) *ui.Node {
			if strings.HasPrefix(src, "data:image/") {
				return (markdown.Renderer{}).Picture(src, alt, title)
			}
			return nil
		},
	}}
	switch o.HTML {
	case "pr/index.html":
		d.PR = &prview.Viewer{Page: state.NewPR(b.channel(page.ChannelPR), nil), Markdown: md.Render}
	case "projects/index.html":
		d.Projects = &projectview.Viewer{Page: state.NewProjects(b.channel(page.ChannelProjects), d.width), Markdown: md.Render}
		if b.Schedule != nil {
			var tick func()
			tick = func() {
				d.timer = time.AfterFunc(time.Second, func() { b.Schedule(func() { d.Projects.Page.Tick(true); tick() }) })
			}
			tick()
		}
	case "ui/index.html":
		d.Chat = c
		d.Composer = composer.New(c, b.Schedule)
		d.panel = panel.Panel{Chat: c, Jump: d.jump, PR: func(key string) *ui.Node {
			if d.PR == nil || state.PRKey(d.PR.Page.Reference) != key {
				p := state.NewPR(b.channel(page.ChannelPR), &pr.Context{Reference: *c.OpenPR, OpenedFromChat: true})
				p.OnState = c.SetPRState
				d.PR = &prview.Viewer{Page: p, Markdown: md.Render}
			}
			d.PR.Dark = d.dark
			d.PR.Width = panel.PRViewportWidth(c.Layout.Widths["pr"], d.width)
			d.PR.Now = c.Now
			return d.PR.Content()
		}}
		d.anim = celebration.View{Chat: c, Schedule: b.Schedule, Stage: func() celebration.Stage {
			if d.scene == nil {
				return celebration.Measure(nil, d.width, d.height, 1)
			}
			z := d.scene.Zoom
			return celebration.Measure(d.scene.Root, int(float64(d.width)*z), int(float64(d.height)*z), z)
		}}
		prompt := &prompts.View{Chat: c, Controls: controls}
		cards := &tools.Cards{Chat: c, Controls: controls}
		slots := shell.Slots{
			Media:       md.Media,
			LoadImage:   imageLoader(o),
			Preview:     controls.Preview,
			Schedule:    b.Schedule,
			Capture:     []func(*ui.Event){prompt.Capture, d.Composer.Capture},
			Composer:    d.Composer.Slot,
			Toast:       tools.Toast,
			UpdateToast: tools.UpdateToast,
			Plan:        prompt.Plan,
			Question:    prompt.Question,
			Working:     d.anim.Working,
			Celebration: d.anim.Celebration,
			Timeline:    shell.TimelineSlots{Notice: tools.Notice, Tool: cards.ToolCall, Permission: prompt.Permission},
		}
		d.panel.Bind(&slots)
		d.app = shell.New(c, slots)
	default:
		return nil
	}
	return d
}

func (d *Document) jump(id string) {
	if d.scene == nil || d.scene.Root == nil || id == "" {
		return
	}
	d.scene.Root.Walk(func(n *ui.Node) {
		if n.Attr["data-tool"] != id {
			return
		}
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Cls == "scroller" {
				p.ScrollBy(0, n.Y-p.Y-16*d.scene.Zoom)
				p.Handler(&ui.Event{Type: "scroll", Current: p, Target: p})
				return
			}
		}
	})
}

// ReplayAnimation binds a virtual animation clock to an unscheduled test document.
func (d *Document) ReplayAnimation(seconds, random func() float64) {
	if d.anim.Schedule == nil {
		d.anim.ReplaySeconds, d.anim.ReplayRandom = seconds, random
	}
}

func (d *Document) Attach(scene *ui.Scene) {
	d.scene = scene
	scene.ScrollbarGutter = 10
	d.anim.Reduced = scene.Env.Reduced
}
func (d *Document) Viewport(w, h int, dark bool) {
	d.width, d.height, d.dark = w, h, dark
	if d.Chat != nil {
		d.Chat.Layout.Viewport = w
	}
	if d.Projects != nil {
		d.Projects.Page.Width = w
	}
}
func (d *Document) Tree() *ui.Node {
	if d.Projects != nil {
		return d.Projects.Tree()
	}
	if d.app == nil {
		d.PR.Dark = d.dark
		d.PR.Width = d.width
		return d.PR.Tree()
	}
	root := d.app.Tree()
	if d.Chat.SidePanelOpen && d.Chat.SidePanelTab == "pr" && d.Chat.OpenPR != nil {
		// With a docked iframe Chromium composites transcript ink over the
		// opaque scroller. Promoting the scroller itself includes its background
		// and changes the rounding of antialiased glyphs.
		if _, overlay := state.PanelWidth("pr", d.Chat.Layout.Widths["pr"], d.width); !overlay {
			promoteTranscript(root)
		}
	}
	return root
}

func promoteTranscript(n *ui.Node) bool {
	if n.Cls == "column" {
		n.Content = paint.Layer(func(*ui.Node) bool { return true })
		return true
	}
	for _, k := range n.Kids {
		if promoteTranscript(k) {
			return true
		}
	}
	return false
}
func (d *Document) Post(ch string, data json.RawMessage) {
	if d.app != nil {
		d.app.Post(ch, data)
		if d.Chat.Session != nil {
			d.videos.CWD = d.Chat.Session.Cwd
		}
		return
	}
	if d.Projects == nil {
		return
	}
	switch ch {
	case page.ChannelProjectsEvent:
		var e projects.Event
		if json.Unmarshal(data, &e) == nil {
			d.Projects.Page.Apply(e)
		}
	case page.ChannelProjectsFocus:
		d.Projects.Page.Focus(string(data) == "true")
	}
}

// AfterFrame releases hidden browsers and pauses clipped media.
func (d *Document) AfterFrame() {
	d.videos.Sweep()
	if d.previews != nil {
		d.previews.Sweep()
	}
}
func (d *Document) Close() {
	d.videos.Close()
	if d.previews != nil {
		d.previews.Close()
	}
	if d.timer != nil {
		d.timer.Stop()
	}
	if d.app != nil {
		d.anim.Close()
		d.app.Close()
		d.Composer.Close()
	}
}
