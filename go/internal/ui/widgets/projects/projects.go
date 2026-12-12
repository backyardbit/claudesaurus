//go:build darwin && skia

// Package projects renders the project rail, conversation, dashboard and thread pane.
package projects

import (
	"cmp"
	"fmt"
	api "github.com/backyardbit/claudesaurus/go/internal/projects"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/pr/view"
	a "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
	"strings"
)

type Viewer struct {
	Page     *state.ProjectPage
	Markdown func(string, string, bool) *ui.Node
	drafts   map[string]string
}

var box = view.Box
var style = view.Style
var row = view.Row
var button = view.Button
var dim = view.Dim
var label = view.Label

func fill() *ui.Node { return ui.El("span", "spacer") }

func icon(name, title string, f func()) *ui.Node {
	b := button("", f)
	b.Inline = nil
	b.Attr = map[string]string{"title": title}
	b.Kids = nil
	b.Cls = "icon-button"
	size := 16.
	if name == "RefreshCw" {
		size = 15
	}
	glyph := a.Icon(name, size, "")
	if name == "Settings2" {
		glyph.Cls = "lucide lucide-settings-2"
	}
	return b.Add(glyph)
}
func logo(p api.Summary, size int) *ui.Node {
	color := ""
	if p.Color != nil {
		color = *p.Color
	}
	_, color = state.ProjectLogo("", color, false)
	n := box(fmt.Sprintf("display:flex;align-items:center;justify-content:center;width:%dpx;height:%dpx;color:%s;background:color-mix(in oklab, %s 17%%, var(--bg));border-radius:28%%", size, size, color, color), a.Icon("FolderKanban", float64(size)*.56, ""))
	n.Tag = "span"
	n.Cls = "project-logo"
	return n
}
func (p *Viewer) Tree() *ui.Node {
	s := p.Page
	v := s.View()
	if p.drafts == nil {
		p.drafts = map[string]string{}
	}
	rail := box("display:flex;flex-direction:column;align-items:center;flex:none;gap:5.85px;width:46.8px;padding:7.15px 0 6.5px;border-right:1px solid var(--line);background:var(--well);overflow:auto")
	rail.Tag = "nav"
	rail.Cls = "rail"
	for _, r := range v.Rail {
		b := style(button("", func() { s.Select(r.ID) }), "position:relative;height:36px;padding:3px;border-radius:13px;opacity:0.62")
		b.Kids = nil
		b.Add(logo(r, 30))
		b.Key = r.ID
		classes := []string{"rail-item", "", ""}
		b.Attr = map[string]string{"title": r.Name}
		if v.Project != nil && v.Project.ID == r.ID {
			style(b, "opacity:1;box-shadow:0 0 0 2px var(--accent)")
			classes[1] = "rail-item-on"
		}
		if r.Closed {
			classes[2] = "rail-item-closed"
		}
		b.Cls = strings.Join(classes, " ")
		if r.WaitingCount > 0 || r.HasUnread {
			pip := ""
			if r.WaitingCount > 0 {
				pip = fmt.Sprint(r.WaitingCount)
			}
			b.Add(style(label(pip), "position:absolute;right:0;top:0;min-width:7px;min-height:7px;border-radius:10px;background:var(--claude);color:white"))
		}
		rail.Add(b)
	}
	rail.Add(fill(), icon("RefreshCw", "Refresh", s.Refresh))
	main := style(view.Col(), "position:relative")
	main.Tag = "main"
	main.Cls = "main"
	app := box("display:flex;height:100%;font-size:13px;line-height:1.55", rail, main)
	app.Cls = "app"
	app.Handler = func(e *ui.Event) {
		k, ok := e.Input.(term.KeyEvent)
		if !ok || k.Kind == term.KeyRelease || e.PreventDefault || e.Type != "keypress" {
			return
		}
		key := k.Key
		if key == "escape" {
			key = "Escape"
		} else if key != "q" || !k.Mods.Ctrl {
			return
		}
		draft, thread := "", ""
		if v.Project != nil && s.ProjectData != nil {
			thread = s.ThreadID
			draft = p.drafts[v.Project.ID+":"+thread]
		}
		e.PreventDefault = s.Handle(state.Key{Key: key, Ctrl: k.Mods.Ctrl}, thread, draft)
	}
	if v.Project == nil {
		msg := "You have no Claude Code Projects yet."
		if s.Listing.Loading {
			msg = "Loading your projects…"
		}
		main.Add(dim(cmp.Or(s.Listing.Problem, msg)))
		return view.Document("projects", app)
	}
	project := *v.Project
	if project.Color != nil {
		_, accent := state.ProjectLogo("", *project.Color, false)
		style(app, "--accent:"+accent+";--tint:color-mix(in oklab, var(--accent) 14%, var(--bg))")
	}
	names := ui.El("div", "project-names", ui.El("span", "project-title", ui.Text(project.Name)))
	if project.Topic != nil {
		names.Add(ui.El("span", "project-topic", ui.Text(*project.Topic)))
	}
	live := ui.El("span", "live")
	if s.Live {
		style(live, "background:var(--green)")
	}
	toggle := icon("PanelRight", v.ThreadsLabel, func() {
		if v.ShowPane {
			s.ShowPane("closed", "", "")
		} else {
			s.ShowPane("dashboard", "", "")
		}
	})
	if v.ShowPane {
		toggle.Cls += " icon-button-on"
	}
	head := style(row(logo(project, 24), names, fill(), live, icon("Settings2", "Project settings", func() { s.OpenOverlay("settings", "") }), toggle), header)
	head.Tag = "header"
	head.Cls = "project-head"
	panes := box("display:flex;flex:1;min-height:0")
	panes.Cls = "panes"
	main.Add(head, panes)
	if v.ShowChat {
		panes.Add(p.conversation(v.Chat, ""))
	}
	if v.ShowPane {
		side := style(view.Col(), "border-left:1px solid var(--line);background:color-mix(in oklab, var(--well) 45%, var(--bg))")
		side.Tag = "section"
		side.Cls = "pane pane-side"
		panes.Add(side)
		if v.ShowChat {
			style(side, "flex:none;width:48%;max-width:442px")
		}
		if s.Pane == "thread" {
			id := s.ThreadID
			action := "Resolve"
			if v.ThreadSection == "done" {
				action = "Reopen"
			}
			side.Add(style(row(icon("ArrowLeft", "Back", func() { s.ShowPane("dashboard", "", "") }), label(v.ThreadTitle), fill(), button(action, func() { s.Resolve(id, action == "Resolve") })), header), p.conversation(v.Thread, id))
		} else {
			p.dashboard(side, v)
		}
	}
	if sh := v.Sheet; sh.Kind != "" {
		panel := box("position:absolute;top:10%;left:8%;width:84%;max-height:80%;padding:16px;border-radius:16px;border:1px solid var(--line);background:var(--bg);overflow:auto;z-index:5", row(label(sh.Title), fill(), icon("X", "Close", func() { s.OpenOverlay("", "") })))
		for _, t := range []string{sh.Message, sh.Problem, sh.Content, sh.Instructions, sh.Model, sh.Memory, strings.Join(sh.Repositories, "\n")} {
			if t != "" {
				panel.Add(box("white-space:pre-wrap;margin-top:10px", ui.Text(t)))
			}
		}
		panel.Content = paint.Layer(func(*ui.Node) bool { return true })
		main.Add(panel)
	}
	return view.Document("projects", app)
}

const header = "gap:6.5px;height:33.8px;flex:none;padding:0 9.1px;border-bottom:1px solid var(--line)"

func (p *Viewer) dashboard(n *ui.Node, v state.ProjectView) {
	d := v.Dashboard
	s := p.Page
	tabs := style(row(), header+";gap:3.25px")
	tabs.Tag = "header"
	tabs.Cls = "pane-head pane-tabs"
	for _, tab := range [][3]string{{"threads", "Threads", "MessagesSquare"}, {"library", "Library", "LibraryBig"}, {"prs", "Pull requests", "GitPullRequest"}, {"routines", "Scheduled tasks", "CalendarClock"}} {
		b := icon(tab[2], tab[1], func() { s.ShowPane("dashboard", tab[0], "") })
		b.Cls = "tab"
		b.Inline = nil
		if d.Tab == tab[0] {
			b.Cls += " tab-on"
			b.Add(label(tab[1]))
		}
		tabs.Add(b)
	}
	list := ui.El("div", "scroller")
	style(list, "overflow:auto;scrollbar-width:none;padding:13px 11.7px")
	list.Key = d.Tab
	n.Add(tabs, list)
	for _, problem := range d.Problems {
		list.Add(dim(problem))
	}
	if d.Tab == "threads" {
		search := view.Field(s.Query, "Search threads", func(q string) { s.Query = q }, nil)
		search.Tag = "input"
		search.Inline = nil
		style(search, "height:19.73px;padding:1px 2px")
		if s.Query == "" {
			style(search.Kids[0], "color:var(--faint)")
		}
		list.Add(ui.El("label", "search", a.Icon("Search", 14, ""), search))
		for _, g := range v.Groups {
			list.Add(button(fmt.Sprintf("%s  %d", g.Heading, g.Count), func() { s.ToggleGroup(g.ID) }))
			for _, t := range g.Threads {
				b := style(button(t.Title, func() { s.ShowPane("thread", "", t.ID) }), "height:auto;width:100%;padding:8px;white-space:normal;justify-content:flex-start")
				b.Add(fill(), dim(t.Age))
				list.Add(b)
				if t.Summary != "" {
					list.Add(dim(t.Summary))
				}
			}
			if g.More != "" {
				list.Add(button(g.More, func() { s.ShowMore(g) }))
			}
		}
	}
	for _, group := range [][]state.DashboardRow{d.Files, d.Artifacts, d.PullRequests, d.Routines} {
		for _, r := range group {
			b := style(button(r.Name, func() {
				if r.Target == "" {
					return
				}
				if strings.HasPrefix(r.Target, "https://") {
					s.Open(r.Target)
				} else {
					s.OpenOverlay("file", r.Target)
				}
			}), "width:100%;height:auto;padding:8px;white-space:normal")
			b.Add(fill(), dim(strings.Join([]string{r.Status, r.Detail, r.Changes, r.Age, r.Next}, " ")))
			list.Add(b)
			if r.Thread != "" {
				list.Add(button("Show thread", func() { s.ShowPane("thread", "", r.Thread) }))
			}
		}
	}
	if d.Empty != "" {
		list.Add(ui.El("div", "empty empty-tall", a.Icon("Inbox", 22, ""), label(d.Empty)))
	}
}
func (p *Viewer) conversation(c state.Conversation, id string) *ui.Node {
	s := p.Page
	scroll := box("flex:1;overflow:auto;padding:13px 11.7px")
	scroll.Cls = "scroller scroller-latest"
	if c.HasMore {
		scroll.Add(button("Load earlier", s.LoadEarlier))
	}
	if c.Empty != "" {
		style(scroll, "display:flex;flex-direction:column;justify-content:flex-end")
		scroll.Add(ui.El("div", "empty", ui.Text(c.Empty)))
	}
	if c.Error != "" {
		scroll.Add(dim(c.Error))
	}
	if l := c.Checklist; l != nil {
		scroll.Add(label(l.Title))
		for _, x := range l.Steps {
			scroll.Add(row(dim(x.State), label(x.Text)))
		}
	}
	for _, r := range c.Rows {
		n := box("padding:8px;overflow-wrap:anywhere")
		n.Key = r.ID
		scroll.Add(n)
		if r.Mine {
			style(n, "background:var(--well);border-radius:10px")
		}
		n.Add(row(label(cmp.Or(r.Author, r.Title)), fill(), dim(r.Age)))
		if r.Text != "" {
			n.Add(label(r.Text))
		}
		open := func(thread string) { n.Add(button("Open thread", func() { s.ShowPane("thread", "", thread) })) }
		if m := r.Message; m != nil {
			if p.Markdown != nil {
				n.Add(p.Markdown(m.ID, m.Body, false))
			} else {
				n.Add(box("white-space:pre-wrap", ui.Text(m.Body)))
			}
			if m.IsThread && id == "" {
				open(m.ID)
			}
			for _, f := range m.Files {
				n.Add(button(f.Filename, func() { s.OpenOutput(f.ID, f.Filename) }))
			}
		}
		if r.Kind == "thread-started" {
			open(r.ThreadID)
		}
		for _, thread := range r.RoutedTo {
			open(thread)
		}
		for _, it := range r.Items {
			n.Add(row(dim(it.Tool), label(it.Text), dim(it.Detail)))
		}
		if r.Kind == "decision" {
			n.Add(label(r.Decision.Question), dim(r.Decision.Reason))
			if r.Open {
				for i, opt := range r.Decision.Options {
					n.Add(button(opt.Label, func() { s.Act("choose", state.Input{"decisionId": r.ID, "choice": state.Input{"optionIndex": i}}) }))
				}
			} else if r.Outcome != nil {
				n.Add(dim(*r.Outcome))
			}
		}
		for _, block := range r.Blocks {
			n.Add(label(block.Label + " " + block.Text))
			for _, f := range block.Fields {
				n.Add(row(label(f.Label), dim(f.Value)))
			}
			for _, line := range block.Rows {
				n.Add(label(strings.Join(line, "  ")))
			}
			for _, b := range block.Buttons {
				n.Add(button(b.Label, func() { s.Act("press", state.Input{"messageId": r.ID, "actionId": b.ID}) }))
			}
		}
	}
	for _, pending := range c.Pending {
		scroll.Add(dim(pending.Body))
		if pending.Problem != "" {
			scroll.Add(row(label(pending.Problem), button("Retry", func() { s.Retry(pending.ID) }), button("Discard", func() { s.Discard(pending.ID) })))
		}
	}
	if c.Working {
		scroll.Add(dim("Working…"))
	}
	key := s.Project.ID + ":" + id
	send := func() { s.SendMessage(id, p.drafts[key]); delete(p.drafts, key) }
	input := style(view.Field(p.drafts[key], c.Placeholder, func(t string) { p.drafts[key] = t }, send), "flex:1;border:0;padding:0;min-height:25px")
	input.Tag = "textarea"
	input.Inline = nil
	style(input, "height:25px")
	sendButton := icon("ArrowUp", "Send", send)
	sendButton.Cls = "send"
	sendButton.Inline = nil
	if strings.TrimSpace(p.drafts[key]) == "" {
		sendButton.Attr["disabled"] = ""
		sendButton.Handler = nil
		style(input.Kids[0], "color:var(--faint)")
		input.Content = paint.Layer(func(*ui.Node) bool { return true })
	}
	form := ui.El("form", "composer", input, sendButton)
	style(form, "margin:0 11.7px 11.7px")
	form.Content = insetFrame{}
	n := view.Col(scroll, form)
	n.Key = key
	n.Tag = "section"
	n.Cls = "pane pane-chat"
	return n
}

// Projects uses an inset shadow so focus changes the outline without moving the editor.
type insetFrame struct{}

func (insetFrame) Paint(c paint.Canvas, n *ui.Node) {
	x, y, w, h := paint.SnapRect(n.X, n.Y, n.W, n.H)
	for _, sh := range n.S.Shadows {
		if !sh.Inset || sh.Spread <= 0 {
			continue
		}
		spread := sh.Spread * layout.Zoom
		r := n.S.Radius * layout.Zoom
		outer := gfx.Rect{float32(x), float32(y), float32(w), float32(h)}
		inner := gfx.Rect{float32(x + spread), float32(y + spread), float32(w - 2*spread), float32(h - 2*spread)}
		c.FillDRRect(outer, gfx.Uniform(float32(r)), inner, gfx.Uniform(float32(r-spread)), gfx.Color(sh.Color.Float32()), true)
	}
}
