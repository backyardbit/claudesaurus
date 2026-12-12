//go:build darwin && skia

package pr

import (
	"cmp"
	"fmt"
	api "github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/pr/view"
	a "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
	"slices"
	"strings"
	"time"
)

type Viewer struct {
	Page     *state.PRPage
	Dark     bool
	Width    int // CSS pixels of the page or embedded panel
	Menu     string
	Now      func() int64
	Markdown func(string, string, bool) *ui.Node
	drafts   map[string]string
	files    map[string]*fileView
	folded   map[string]bool
	target   api.Ref
}

var box = view.Box
var row = view.Row
var label = view.Label
var dim = view.Dim
var button = view.Button
var style = view.Style
var fill = view.Fill

func (p *Viewer) Tree() *ui.Node { return view.Document("pr", p.content()) }
func (p *Viewer) Content() *ui.Node {
	n := p.content()
	n.Attr = map[string]string{"data-native-page": "pr"}
	return n
}
func (p *Viewer) age(at string) string {
	now := time.Now().UnixMilli()
	if p.Now != nil {
		now = p.Now()
	}
	return state.FormatAge(at, now)
}
func (p *Viewer) md(id, s string) *ui.Node {
	if p.Markdown != nil {
		n := p.Markdown(id, s, false)
		style(n, "font-size:13.125px;line-height:1.625")
		for i, k := range n.Kids {
			style(k, "margin:0")
			if i > 0 {
				style(k, "margin-top:9.375px")
			}
			if k.Tag == "ul" || k.Tag == "ol" {
				style(k, "padding-left:18.75px")
				for j, li := range k.Kids {
					style(li, "margin:0")
					if j > 0 {
						style(li, "margin-top:3.75px")
					}
				}
			}
		}
		return n
	}
	return box("white-space:pre-wrap;overflow-wrap:anywhere", ui.Text(s))
}
func actor(x *api.Actor) string {
	if x == nil {
		return ""
	}
	return x.Login
}
func (p *Viewer) toggle(id string) {
	if p.Menu == id {
		p.Menu = ""
	} else {
		p.Menu = id
	}
}
func (p *Viewer) content() *ui.Node {
	s := p.Page
	v := s.View()
	if p.drafts == nil || p.target != s.Reference {
		p.target = s.Reference
		p.drafts = map[string]string{}
		p.files = map[string]*fileView{}
		p.folded = map[string]bool{}
	}
	n := box("display:flex;position:relative;flex-direction:column;width:100%;height:100%;min-height:0;overflow:hidden;background:var(--bg);color:var(--fg);font-size:11.25px;line-height:1.3333333334")
	if v.Loading {
		return n.Add(dim("Loading pull request…"))
	}
	for _, msg := range []string{v.Target.Problem, v.DetailLoad.Problem, v.ActivityLoad.Problem, v.Problem, v.Toast} {
		if msg != "" {
			n.Add(label(msg))
		}
	}
	if !v.DetailLoad.Loaded {
		return n
	}
	more := style(button("", func() { p.toggle("actions") }).Add(a.Icon("Ellipsis", 14, "")), "width:22.5px;padding:0")
	checkout := button("", func() { p.toggle("checkout") }).Add(a.Icon("GitBranch", 12, ""), ui.Text("Check out"), a.Icon("ChevronDown", 12, ""))
	badge := style(button(fmt.Sprintf("#%d", v.Number), func() { s.Copy(v.URL) }), "color:var(--green);height:15px;padding:0")
	if v.StateLabel == "merged" {
		style(badge, "color:#8250df")
	} else if v.StateLabel == "closed" {
		style(badge, "color:var(--red)")
	} else if v.StateLabel == "draft" {
		style(badge, "color:var(--muted)")
	}
	badge.Attr = map[string]string{"title": v.StateLabel}
	repo := style(dim(v.Repository), "white-space:nowrap;min-width:0;overflow:hidden;text-overflow:ellipsis")
	top := style(row(repo, badge, fill(), more, style(checkout, "background:var(--hover);width:101.805px")), "height:41.25px;gap:3.75px")
	if v.Primary != "" {
		top.Add(style(button(map[string]string{"merge": "Merge", "ready": "Ready", "resolve": "Resolve"}[v.Primary], func() {
			if v.Primary == "resolve" {
				s.Handoff("conflicts")
			} else {
				s.Action(v.Primary, "")
			}
		}), "background:var(--claude);color:white;padding:0 9.375px"))
	}
	head := box("flex:none;padding:0 15px 15px;border-bottom:1px solid color-mix(in oklab, var(--fg) 10%, var(--bg))", top)
	title := style(label(v.Title), "font-size:15px;font-weight:600;line-height:1.375;flex:1")
	info := style(row(avatar(actor(v.Author), 15), label(actor(v.Author)), dim("·"), dim("updated "+p.age(v.UpdatedAt))), "margin-top:7.5px;height:15px;gap:5.625px;color:var(--muted)")
	branch := func(name string) *ui.Node {
		b := style(button(name, func() { s.Copy(name) }), "font-family:var(--mono);background:var(--well);padding:0 7.5px;max-width:240px;min-width:0;flex-shrink:1;overflow:hidden;text-overflow:ellipsis")
		return b
	}
	branches := style(row(branch(v.BaseBranch), style(a.Icon("CircleHelp", 13, ""), "color:var(--yellow)"), a.Icon("ArrowLeft", 13, ""), branch(v.HeadBranch), fill(), style(label(fmt.Sprintf("%d files", v.ChangedFiles)), "white-space:nowrap;flex:none"), stats(v.Additions, v.Deletions)), "margin-top:15px")
	head.Add(style(row(title), "margin-top:11.25px;min-height:22.5px"), info, branches)
	body := box("flex:1;min-height:0;overflow:auto;font-size:13px;line-height:1.625")
	body.Key = v.Tab
	switch v.Tab {
	case "code":
		p.diff(body, v)
	case "timeline":
		p.timeline(body, v)
	default:
		p.summary(body, v)
	}
	nav := style(row(), "flex:none;margin:7.5px 11.25px 11.25px;height:41.25px;background:var(--well);border-radius:18px;border:1px solid var(--line);padding:5.625px;gap:1.875px")
	nav.Tag = "nav"
	for _, name := range []string{"Summary", "Timeline", "Code"} {
		id := strings.ToLower(name)
		b := style(button(name, func() { s.ShowTab(id); p.Menu = "" }), "height:26.25px;padding:0 11.25px;color:var(--muted)")
		if v.Tab == id {
			style(b, "background:var(--hover);color:var(--fg)")
		}
		nav.Add(b)
	}
	if v.Tab == "timeline" {
		order := "Newest first"
		if s.Oldest {
			order = "Oldest first"
		}
		nav.Add(fill(), dim(fmt.Sprintf("%d  ·  %d", v.Activity.CommentCount, len(v.Commits))), button(order, func() { s.Oldest = !s.Oldest }))
	} else if v.Tab != "code" {
		nav.Add(fill(), dim(v.ChecksSummary))
	}
	n.Add(head, body, nav)
	if p.Menu != "" || v.ConfirmTitle != "" {
		dismiss := func() {
			p.Menu = ""
			if v.ConfirmTitle != "" {
				s.ConfirmAction(false)
			}
		}
		cover := box("position:absolute;inset:0;z-index:9")
		cover.Handler = func(e *ui.Event) {
			if e.Type == "click" {
				dismiss()
				e.Stopped = true
			}
		}
		n.Capture = func(e *ui.Event) {
			if k, ok := e.Input.(term.KeyEvent); ok && k.Key == "escape" && k.Kind != term.KeyRelease {
				dismiss()
				e.PreventDefault = true
				e.Stopped = true
			}
		}
		n.Add(cover, p.menu(v))
	}
	return n
}
func stats(add, del int) *ui.Node {
	return style(row(style(label(fmt.Sprintf("+%d", add)), "color:var(--green)"), style(label(fmt.Sprintf("-%d", del)), "color:var(--red)")), "font-family:var(--mono);gap:4px")
}
func (p *Viewer) menu(v state.PRView) *ui.Node {
	s := p.Page
	m := box("position:absolute;top:36px;right:15px;width:335.68px;max-width:95%;max-height:80%;overflow:auto;background:var(--well);border:1px solid var(--line);padding:3.75px;border-radius:10px;box-shadow:0 10px 20px #0002;z-index:10")
	add := func(text string, f func()) {
		m.Add(style(button(text, func() { p.Menu = ""; f() }), "height:26.25px;width:100%;justify-content:flex-start;font-size:13.125px;font-weight:400;padding:0 7.5px"))
	}
	if v.ConfirmTitle != "" {
		m.Add(label(v.ConfirmTitle), box("padding:8px", ui.Text(v.ConfirmText)))
		add("Cancel", func() { s.ConfirmAction(false) })
		add("Confirm", func() { s.ConfirmAction(true) })
		return m
	}
	switch p.Menu {
	case "commits":
		add("All commits", func() { s.SelectCommit("") })
		for _, c := range v.Commits {
			add(c.MessageHeadline, func() { s.SelectCommit(c.OID) })
		}
	case "reviewers":
		for _, c := range v.Candidates {
			add(c.Login, func() { s.ToggleReviewer(c) })
		}
	case "checkout":
		add("In a worktree", func() { s.Handoff("checkout:worktree") })
		add("Locally", func() { s.Handoff("checkout:local") })
	default:
		// Align to the end of the ellipsis, keeping a margin in narrow panes.
		right := 120.555
		if v.Primary != "" {
			right += 55.265
		}
		if p.Width > 0 {
			right = min(right, max(float64(p.Width)*0.025, float64(p.Width)-345))
		}
		style(m, fmt.Sprintf("right:%.3fpx", right))
		separator := func() { m.Add(box("height:1px;margin:3.75px 7.5px;background:var(--line)")) }
		add("Refresh", s.Refresh)
		handoff := func(kind, title, detail, icon string) {
			b := button("", func() { p.Menu = ""; s.Handoff(kind) })
			b.Kids = nil
			b.Add(a.Icon(icon, 13.125, ""), box("display:flex;flex-direction:column;text-align:left;line-height:18.75px", label(title), style(dim(detail), "font-size:11.25px;line-height:15px;white-space:normal")))
			m.Add(style(b, "min-height:41.25px;height:auto;width:100%;justify-content:flex-start;font-size:13.125px;font-weight:400;gap:7.5px;padding:3.75px 7.5px"))
		}
		handoff("ask", "Ask a question", "Opens a chat that knows which pull request you mean.", "CircleHelp")
		handoff("explain", "Explain this PR", "A walk through the diff and what to read closely.", "GitPullRequest")
		add("Fix findings in a chat", func() { s.Handoff("findings") })
		separator()
		action := func(k, text string) {
			if slices.Contains(v.ViewerPermissions.Actions, k) {
				add(text, func() { s.Action(k, "") })
			}
		}
		if v.ShowDraftToggle {
			action("draft", "Convert to draft")
		}
		if v.ShowAutoMerge {
			if v.AutoMergeEnabled {
				action("disable-auto-merge", "Disable auto-merge")
			} else {
				action("enable-auto-merge", "Enable auto-merge")
			}
		}
		if v.ShowMergeMethods {
			separator()
			for _, method := range v.MergeMethods {
				name := method
				if v.MergeMethod == method {
					name = "✓ " + name
				}
				add(name, func() { s.MergeMethod = method })
			}
		}
		separator()
		add("Copy link", func() { s.Copy(v.URL) })
		separator()
		action("close", "Close pull request")
		action("reopen", "Reopen pull request")
	}

	return m
}
func (p *Viewer) editor(id, hint, action string, submit func(string)) *ui.Node {
	send := func() {
		if s := strings.TrimSpace(p.drafts[id]); s != "" {
			submit(s)
			delete(p.drafts, id)
		}
	}
	return box("padding:8px", view.Field(p.drafts[id], hint, func(s string) { p.drafts[id] = s }, nil), row(fill(), button(action, send)))
}
func (p *Viewer) summary(n *ui.Node, v state.PRView) {
	s := p.Page
	meta := box("padding:11.25px 15px;font-size:11.25px;line-height:1.3333333334")
	meta.Tag = "section"
	field := func(name string) *ui.Node {
		k := row(style(dim(name), "width:90px"))
		meta.Add(style(k, "padding:5.625px 0"))
		return k
	}
	reviewers := field("Reviewers")
	for _, r := range v.Reviewers {
		reviewers.Add(avatar(r.Login, 15))
	}
	if v.ViewerPermissions.RequestReviewers {
		reviewers.Add(button("+", func() { s.Reviewers(); p.toggle("reviewers") }))
	}
	labels := field("Labels")
	style(labels, "gap:4.375px")
	for _, l := range v.Labels {
		color := "var(--blue)"
		if l.Color != nil {
			color = "#" + strings.TrimPrefix(*l.Color, "#")
		}
		chip := style(row(box("width:7.5px;height:7.5px;border-radius:4px;background:"+color), label(l.Name)), "border:1px solid var(--line);border-radius:12px;padding:1.875px 5.625px;gap:5.625px")
		labels.Add(chip)
	}
	field("Comments").Add(label(fmt.Sprintf("%d comments", v.Activity.CommentCount)))
	n.Add(meta)
	section := func(name string, content *ui.Node) {
		n.Add(style(button(name, func() { p.folded[name] = !p.folded[name] }), "width:100%;border-top:1px solid var(--line);border-radius:0;height:42.25px;justify-content:flex-start;padding:0 15px;font-size:13.125px;font-weight:600"))
		if !p.folded[name] {
			n.Add(style(content, "padding:0 15px 15px"))
		}
	}
	desc := box("", p.md("body", v.Body))
	reactions := row()
	for _, r := range v.Activity.Reactions {
		reactions.Add(button(fmt.Sprintf("%s %d", cmp.Or(map[string]string{"ROCKET": "🚀", "HEART": "❤️", "THUMBS_UP": "👍"}[strings.ToUpper(r.Content)], r.Content), r.Count), func() { s.React("", r.Content, !r.ViewerHasReacted) }))
	}
	desc.Add(style(reactions, "margin-top:7.5px"))
	section("Description", desc)
	checks := box("")
	for _, k := range v.Checks {
		checks.Add(style(row(label(k.Name), fill(), dim(k.Status)), "height:27.5px"))
	}
	section("Checks", checks)
	if v.Freshness != "" {
		u := row(dim(v.Freshness))
		for _, m := range v.UpdateMethods {
			u.Add(button(m, func() { s.Action("update-branch", m) }))
		}
		n.Add(u)
	}
	conversation := box("", button("Reverse order", func() { s.OldestComments = !s.OldestComments }))
	if v.HiddenComments > 0 {
		conversation.Add(button("Show earlier", func() { s.ShownComments += 30 }))
	}
	for _, c := range v.Comments {
		conversation.Add(box("padding:10px;border:1px solid var(--line);border-radius:12px;margin-top:8px", row(label(actor(c.Author)), dim(p.age(c.CreatedAt))), p.md(c.ID, c.Body)))
	}
	if v.ViewerPermissions.Comment {
		conversation.Add(p.editor("comment", "Leave a comment", "Comment", s.PostComment))
	}
	section("Conversation", conversation)
}
func avatar(name string, size float64) *ui.Node {
	initial := ""
	for _, r := range name {
		initial = strings.ToUpper(string(r))
		break
	}
	n := style(label(initial), fmt.Sprintf("display:flex;align-items:center;justify-content:center;background:var(--well);color:var(--muted);border-radius:50%%;width:%gpx;height:%gpx;font-size:%gpx;flex:none", size, size, size*.5))
	n.Attr = map[string]string{"title": name}
	return n
}
func (p *Viewer) timeline(n *ui.Node, v state.PRView) {
	list := box("max-width:720px;margin:0 auto;padding:18.75px 0;font-size:11.25px;line-height:1.3333333334")
	n.Add(list)
	for _, g := range v.Rows {
		if len(g.Events) == 0 {
			continue
		}
		e := g.Events[0]
		key := "group:" + e.ID
		item := box("position:relative;margin-bottom:18.75px;padding-left:45px")
		item.Key = key
		list.Add(item)
		glyph := avatar(actor(e.Actor), 26.25)
		body := style(row(), "height:45px;width:100%;cursor:pointer")
		item.Add(style(row(glyph), "position:absolute;left:0;top:7.5px;width:30px;height:30px;justify-content:center"), body)
		title, meta := e.Title, p.age(e.At)
		switch {
		case g.Kind == "comments":
			authors := map[string]bool{}
			for _, x := range g.Events {
				authors[actor(x.Actor)] = true
			}
			count := func(n int, s string) string {
				if n != 1 {
					s += "s"
				}
				return fmt.Sprintf("%d %s", n, s)
			}
			title = count(len(g.Events), "comment")
			meta = count(len(authors), "author") + " · " + meta
			body.Tag = "button"
			body.Handler = func(ev *ui.Event) {
				if ev.Type == "click" {
					p.folded[key] = !p.folded[key]
				}
			}
			if p.folded[key] {
				for _, x := range g.Events {
					item.Add(row(label(actor(x.Actor)), dim(x.Path)), p.md(x.ID, x.Body))
				}
			}
		case e.Kind == "commit":
			title = e.Body
			meta = strings.TrimPrefix(e.Title, "Commit ") + "  " + meta
			body.Tag = "button"
			body.Handler = func(ev *ui.Event) {
				if ev.Type == "click" {
					p.Page.SelectCommit(e.ID)
				}
			}
		case e.Kind == "opened":
			title = actor(e.Actor) + "    Pull request opened"
		}
		body.Add(box("flex:1;text-align:left", box("font-weight:600", ui.Text(title)), box("font-size:10px;line-height:1.5;color:var(--muted)", ui.Text(meta))))
		if e.Additions != nil && e.Deletions != nil {
			body.Add(stats(*e.Additions, *e.Deletions))
		} else if g.Kind == "comments" {
			body.Add(a.Icon("ChevronDown", 13, ""))
		}
	}
}
