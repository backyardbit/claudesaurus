//go:build darwin && native && skia

package native

import (
	"encoding/json"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/projects"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/celebration"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/composer"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/panel"
	prview "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/pr"
	projectview "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/projects"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/prompts"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/tools"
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
}

func Compose(o page.Options, b Bridge) View {
	d := &Document{width: 800, height: 600}
	c := state.NewChat(func(m protocol.UiMessage) {
		if o.HTML == "ui/index.html" && b.Send != nil {
			b.Send(page.ChannelUI, m)
		}
	})
	controls := &code.Controls{Chat: c}
	md := markdown.Renderer{Controls: controls}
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
		d.panel = panel.Panel{Chat: c, PR: func(key string) *ui.Node {
			if d.PR == nil || state.PRKey(d.PR.Page.Reference) != key {
				p := state.NewPR(b.channel(page.ChannelPR), &pr.Context{Reference: *c.OpenPR, OpenedFromChat: true})
				p.OnState = c.SetPRState
				d.PR = &prview.Viewer{Page: p, Markdown: md.Render}
			}
			d.PR.Dark = d.dark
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
		d.app = shell.New(c, shell.Slots{
			Schedule: b.Schedule, Capture: []func(*ui.Event){d.panel.Capture, prompt.Capture, d.Composer.Capture},
			Composer:    func(state.ChatView) *ui.Node { return d.Composer.Tree() },
			PanelToggle: func(v state.ChatView) *ui.Node { return d.panel.Toggle(v.Panel) },
			Toast:       tools.Toast, UpdateToast: tools.UpdateToast, Plan: prompt.Plan, Question: prompt.Question,
			Working: d.anim.Working, Celebration: d.anim.Celebration,
			Timeline: shell.TimelineSlots{Notice: tools.Notice, Background: tools.Background, SubagentUpdate: func(rows []state.AgentRow) *ui.Node {
				return subagents.Row(c, state.Row{Kind: "subagent-update", Agents: rows})
			}, Tool: cards.ToolCall, Permission: prompt.Permission, Agent: func(r state.Row) *ui.Node { return subagents.Row(c, r) }},
		})
	default:
		return nil
	}
	return d
}

func (d *Document) Attach(scene *ui.Scene) {
	d.scene = scene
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
		return d.PR.Tree()
	}
	root := d.app.Tree()
	// Panel.Nodes returns siblings (scrim and aside). Keep them direct flex children.
	app := root.Kids[0].Kids[0].Kids[0]
	app.Add(d.panel.Nodes(d.Chat.View().Panel)...)
	return root
}
func (d *Document) Post(ch string, data json.RawMessage) {
	if d.app != nil {
		d.app.Post(ch, data)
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
func (d *Document) Close() {
	if d.timer != nil {
		d.timer.Stop()
	}
	if d.app != nil {
		d.anim.Close()
		d.app.Close()
		d.Composer.Close()
	}
}
