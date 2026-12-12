//go:build darwin && skia

package pr

import (
	"cmp"
	"fmt"
	api "github.com/backyardbit/claudesaurus/go/internal/pr"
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

func (p *Viewer) Tree() *ui.Node { return view.Document(p.Content()) }
func (p *Viewer) age(at string) string {
	now := time.Now().UnixMilli()
	if p.Now != nil {
		now = p.Now()
	}
	return state.FormatAge(at, now)
}
func (p *Viewer) md(id, s string) *ui.Node {
	if p.Markdown != nil {
		return p.Markdown(id, s, false)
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
func (p *Viewer) Content() *ui.Node {
	s := p.Page
	v := s.View()
	if p.drafts == nil || p.target != s.Reference {
		p.target = s.Reference
		p.drafts = map[string]string{}
		p.files = map[string]*fileView{}
		p.folded = map[string]bool{}
	}
	n := box("display:flex;position:relative;flex-direction:column;width:100%;height:100%;min-height:0;overflow:hidden;background:var(--bg);color:var(--fg);font-size:11.25px;line-height:1.333")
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
	more := button("", func() { p.toggle("actions") }).Add(a.Icon("Ellipsis", 14, ""))
	checkout := button("Check out", func() { p.toggle("checkout") }).Add(a.Icon("ChevronDown", 12, ""))
	top := style(row(dim(v.Repository), button(fmt.Sprintf("#%d", v.Number), func() { s.Copy(v.URL) }), fill(), more, style(checkout, "background:var(--well)")), "height:41.25px;gap:3.75px")
	if v.Primary != "" {
		top.Add(style(button(map[string]string{"merge": "Merge", "ready": "Ready", "resolve": "Resolve"}[v.Primary], func() {
			if v.Primary == "resolve" {
				s.Handoff("conflicts")
			} else {
				s.Action(v.Primary, "")
			}
		}), "background:var(--claude);color:white"))
	}
	head := box("flex:none;padding:0 15px 15px;border-bottom:1px solid var(--line)", top)
	title := style(label(v.Title), "font-size:15px;font-weight:600;line-height:1.375;flex:1")
	info := style(row(label(actor(v.Author)), dim("·"), dim("updated "+p.age(v.UpdatedAt))), "margin-top:7.5px;height:15px")
	branch := func(name string) *ui.Node {
		b := style(button(name, func() { s.Copy(name) }), "font-family:var(--mono);background:var(--well);max-width:240px;min-width:0;flex-shrink:1;overflow:hidden;text-overflow:ellipsis")
		return b
	}
	branches := style(row(branch(v.BaseBranch), a.Icon("ArrowLeft", 13, ""), branch(v.HeadBranch), fill(), label(fmt.Sprintf("%d files", v.ChangedFiles)), stats(v.Additions, v.Deletions)), "margin-top:15px")
	head.Add(style(row(title, a.Icon("GitPullRequest", 14, "")), "margin-top:11.25px;min-height:22.5px"), info, branches)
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
	nav := style(row(), "flex:none;margin:7.5px 11.25px 11.25px;height:41.25px;background:var(--well);border-radius:15px;padding:6px;gap:2px")
	nav.Tag = "nav"
	for _, name := range []string{"Summary", "Timeline", "Code"} {
		id := strings.ToLower(name)
		b := style(button(name, func() { s.ShowTab(id); p.Menu = "" }), "height:26.25px;padding:0 11.25px")
		if v.Tab == id {
			style(b, "background:var(--bg)")
		}
		nav.Add(b)
	}
	if v.Tab != "code" {
		nav.Add(fill(), dim(v.ChecksSummary))
	}
	n.Add(head, body, nav)
	if p.Menu != "" || v.ConfirmTitle != "" {
		n.Add(p.menu(v))
	}
	return n
}
func stats(add, del int) *ui.Node {
	return style(row(style(label(fmt.Sprintf("+%d", add)), "color:var(--green)"), style(label(fmt.Sprintf("-%d", del)), "color:var(--red)")), "font-family:var(--mono);gap:4px")
}
func (p *Viewer) menu(v state.PRView) *ui.Node {
	s := p.Page
	m := box("position:absolute;top:36px;right:15px;width:335px;max-width:95%;max-height:80%;overflow:auto;background:var(--well);border:1px solid var(--line);padding:6px;border-radius:14px;z-index:10")
	add := func(text string, f func()) {
		m.Add(style(button(text, func() { p.Menu = ""; f() }), "height:26.25px;width:100%;justify-content:flex-start;font-size:13px"))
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
		add("Ask about this PR", func() { s.Handoff("ask") })
		add("Explain this PR", func() { s.Handoff("explain") })
		add("Fix findings in a chat", func() { s.Handoff("findings") })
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
			for _, method := range v.MergeMethods {
				name := method
				if v.MergeMethod == method {
					name = "✓ " + name
				}
				add(name, func() { s.MergeMethod = method })
			}
		}
		add("Copy link", func() { s.Copy(v.URL) })
		action("close", "Close pull request")
		action("reopen", "Reopen pull request")
	}
	add("Dismiss", func() {})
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
	meta := box("padding:11.25px 15px;font-size:11.25px;line-height:1.333")
	field := func(name string) *ui.Node {
		k := row(style(dim(name), "width:90px"))
		meta.Add(style(k, "padding:5.625px 0"))
		return k
	}
	reviewers := field("Reviewers")
	for _, r := range v.Reviewers {
		reviewers.Add(label(r.Login))
	}
	if v.ViewerPermissions.RequestReviewers {
		reviewers.Add(button("+", func() { s.Reviewers(); p.toggle("reviewers") }))
	}
	labels := field("Labels")
	for _, l := range v.Labels {
		labels.Add(style(label(l.Name), "border:1px solid var(--line);border-radius:12px;padding:1.875px 5.625px"))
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
func (p *Viewer) timeline(n *ui.Node, v state.PRView) {
	n.Add(button("Reverse order", func() { p.Page.Oldest = !p.Page.Oldest }))
	for _, group := range v.Rows {
		g := box("margin:10px 15px;padding:10px;border:1px solid var(--line);border-radius:12px")
		n.Add(g)
		for _, ev := range group.Events {
			h := row(label(actor(ev.Actor)), label(ev.Title), fill(), dim(p.age(ev.At)))
			if ev.Kind == "commit" {
				h.Add(button("Code", func() { p.Page.SelectCommit(strings.TrimPrefix(ev.ID, "commit:")) }))
			}
			g.Add(h)
			if ev.Path != "" {
				g.Add(dim(ev.Path))
			}
			if ev.Body != "" {
				g.Add(p.md(ev.ID, ev.Body))
			}
		}
	}
}
