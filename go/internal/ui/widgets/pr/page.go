//go:build darwin && skia

package pr

import (
	"cmp"
	"fmt"
	api "github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	css "github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/pr/view"
	a "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
	"math"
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

func (p *Viewer) Tree() *ui.Node { return view.Document("pr", p.content(false)) }
func (p *Viewer) Content() *ui.Node {
	n := p.content(true)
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
		n.Cls = "chat-markdown w-full min-w-0 text-sm"
		style(n, "font-size:13.125px;line-height:1.625;color:color-mix(in oklab, var(--fg) 80%, transparent)")
		for i, k := range n.Kids {
			style(k, "margin:0")
			if i > 0 {
				style(k, "margin-top:9.75px")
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
func (p *Viewer) content(embedded bool) *ui.Node {
	s := p.Page
	v := s.View()
	if p.drafts == nil || p.target != s.Reference {
		p.target = s.Reference

		p.drafts = map[string]string{}
		p.files = map[string]*fileView{}
		p.folded = map[string]bool{}
	}
	n := box("--muted:var(--muted-foreground);--mono:var(--font-mono);--sans:var(--font-sans);--faint:var(--muted-foreground);display:flex;position:relative;flex-direction:column;width:100%;height:100%;min-height:0;overflow:hidden;background:var(--bg);color:var(--fg);font-size:11.25px;line-height:1.3333333334")
	n.Cls = "flex h-full min-h-0 w-full flex-col bg-background"
	style(n, "--positive:#009966;--pending:#e17100")
	if p.Dark {
		style(n, "--positive:color-mix(in srgb, #5ee9b5 90%, transparent);--pending:color-mix(in srgb, #ffb900 90%, transparent)")
	}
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
	more := style(button("", func() { p.toggle("actions") }).Add(a.Icon("Ellipsis", 15, "")), "width:22.5px;padding:0;color:var(--muted)")
	if p.Menu == "actions" {
		style(more, "background:var(--hover);border-radius:999px")
	}
	checkout := button("", func() { p.toggle("checkout") })
	checkout.Kids = nil
	checkout.Add(a.Icon("GitBranch", 11.25, ""), ui.Text("Check out"), a.Icon("ChevronDown", 11.25, ""))
	prNumber := func() *ui.Node {
		badge := style(button("#", func() { s.Copy(v.URL) }), "color:var(--positive);height:15px;padding:0;gap:0")
		badge.Add(ui.Text(fmt.Sprint(v.Number)))
		if v.StateLabel == "merged" {
			style(badge, "color:#8250df")
		} else if v.StateLabel == "closed" {
			style(badge, "color:var(--red)")
		} else if v.StateLabel == "draft" {
			style(badge, "color:var(--muted)")
		}
		badge.Attr = map[string]string{"title": v.StateLabel}
		return badge
	}
	repo := style(dim(v.Repository), "white-space:nowrap;min-width:0;overflow:hidden;text-overflow:ellipsis")
	identity := style(row(repo, prNumber()), "gap:3.75px")
	short := style(row(prNumber(), style(label(v.Title), "font-weight:500;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;min-width:0")), "position:absolute;top:13.125px;left:0;right:0;gap:5.625px")
	checkIcon := func() *ui.Node { return asSpan(row(style(a.Icon("CircleDot", 13.125, ""), "color:var(--pending)"))) }
	if v.ChecksSummary != "" {
		short.Add(asSpan(style(row(checkIcon(), ui.Text(v.ChecksSummary)), "gap:3.75px;font-size:10px;flex:none;color:var(--muted)")))
	}
	if embedded {
		style(short, "top:9.375px")
	}
	if v.Condensed {
		style(identity, "visibility:hidden;pointer-events:none")
	} else {
		style(short, "visibility:hidden;pointer-events:none")
	}
	titleArea := box("flex:1;min-width:0;position:relative;display:flex;flex-direction:column;justify-content:center;height:100%", identity, short)
	actions := style(row(more, style(checkout, "background:var(--well);border:1px solid var(--line);gap:3.75px;padding:0 7.5px;box-shadow:0 1px 2px color-mix(in srgb, black 5%, transparent)")), "flex:none;height:41.25px;gap:3.75px")
	if p.Dark {
		style(checkout, "background:color-mix(in oklab, var(--line) 32%, transparent)")
	}
	top := style(row(titleArea, actions), "height:41.25px")
	if v.Primary != "" {
		actions.Add(style(button(map[string]string{"merge": "Merge", "ready": "Ready", "resolve": "Resolve"}[v.Primary], func() {
			if v.Primary == "resolve" {
				s.Handoff("conflicts")
			} else {
				s.Action(v.Primary, "")
			}
		}), "background:var(--claude);color:white;padding:0 7.5px;border:1px solid var(--claude);box-shadow:0 1px 2px color-mix(in srgb, black 5%, transparent)"))
	}
	if embedded {
		style(top, "height:33.75px")
		style(actions, "height:33.75px")
	}
	style(top, "padding:0 15px")
	head := box("flex:none;border-bottom:1px solid color-mix(in oklab, var(--line) 60%, transparent)", top)
	title := ui.El("h1", "min-w-0 flex-1 text-base font-semibold leading-snug", ui.Text(v.Title))
	style(title, "font-size:15px;font-weight:600;line-height:1.375;flex:1")
	titleRow := style(row(title), "min-height:22.5px;align-items:flex-start;gap:3.75px")
	if v.CanEdit {
		p.edit(titleRow, "title", v.Title, s.UpdateTitle)
	}
	author := asSpan(style(row(avatar(actor(v.Author), 15), label(actor(v.Author))), "gap:5.625px;font-weight:500"))
	info := asSpan(style(row(author, dim("·"), ui.El("span", "", ui.Text("updated "), ui.Text(p.age(v.UpdatedAt)))), "margin-top:7.5px;height:15px;gap:5.625px;color:var(--muted)"))
	branch := func(name string) *ui.Node {
		b := style(button("", func() { s.Copy(name) }), "font-family:var(--mono);background:var(--well);padding:3.75px 7.5px;max-width:240px;border-radius:11.5px;min-width:0;flex-shrink:1;overflow:hidden;text-overflow:ellipsis;font-weight:400")
		b.Kids = nil
		b.Add(style(ui.El("code", "truncate", ui.Text(name)), "text-align:left;min-width:0;overflow:hidden;text-overflow:ellipsis"))
		return b
	}
	base := branch(v.BaseBranch)
	base.Tag = "code"
	base.Kids = nil
	base.Add(ui.Text(v.BaseBranch))
	style(base, "max-width:180px;display:block")
	files := asSpan(style(row(a.Icon("FileDiff", 13.125, ""), ui.El("span", "", ui.Text(fmt.Sprint(v.ChangedFiles)), ui.Text(" files"))), "gap:5.625px;white-space:nowrap;color:var(--muted);font-variant-numeric:tabular-nums"))
	counts := asSpan(style(row(files, stats(v.Additions, v.Deletions)), "flex:none;margin-left:auto"))
	branches := style(row(base), "margin-top:15px")
	if v.Freshness != "" {
		warning := style(button("", func() { p.toggle("freshness") }), "padding:0;width:13.125px;height:13.125px;color:#e17100")
		warning.Kids = nil
		warning.Attr = map[string]string{"title": v.Freshness}
		branches.Add(warning.Add(a.Icon("TriangleAlert", 13.125, "")))
	}
	headBranch := branch(v.HeadBranch)
	headBranch.BeforeScroll = func(n *ui.Node) {
		if n.Hover {
			n.S.Background = css.Color(n.Vars["--hover"])
		} else {
			n.S.Background = css.Color(n.Vars["--well"])
		}
	}
	branches.Add(style(a.Icon("ArrowLeft", 15, ""), "color:var(--muted)"), headBranch, counts)
	compact := asSpan(style(row(label(v.BaseBranch)), "font-family:var(--font-mono);gap:3.75px;color:var(--muted);min-width:0"))
	if v.Freshness != "" {
		warning := style(button("", func() { p.toggle("freshness") }), "width:11.25px;height:11.25px;padding:0;color:var(--pending)")
		warning.Kids = nil
		compact.Add(warning.Add(a.Icon("TriangleAlert", 11.25, "")))
	}
	compact.Add(a.Icon("ArrowLeft", 11.25, ""), style(label(v.HeadBranch), "white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0"))
	compactCounts := asSpan(style(row(asSpan(style(row(a.Icon("FileDiff", 11.25, ""), ui.Text(fmt.Sprint(v.ChangedFiles))), "gap:3.75px;font-variant-numeric:tabular-nums")), stats(v.Additions, v.Deletions)), "margin-left:auto;flex:none;color:var(--muted)"))
	summaryLine := style(row(compact, compactCounts), "padding:0 15px 7.5px;font-size:11px;line-height:1.5;gap:3.75px")
	full := box("display:flex;flex-direction:column", box("margin-top:11.25px;padding:0 15px 15px", titleRow, info, branches))
	fold := func(content *ui.Node, open bool) *ui.Node {
		wrapper := box("overflow:hidden", content)
		if !open {
			style(wrapper, "height:0;visibility:hidden;pointer-events:none")
		}
		return wrapper
	}
	head.Add(fold(summaryLine, v.Condensed), fold(full, !v.Condensed))
	body := box("position:relative;flex:1;min-height:0;overflow:hidden")

	body.Capture = func(e *ui.Event) {
		if e.Type != "scroll" || e.Target == nil {
			return
		}
		z := layout.Zoom
		top := int(math.Round(e.Target.ScrollY / z))
		adjusted := s.Scroll(top, int(math.Round(full.H/z)), int(math.Round(summaryLine.H/z)))
		if adjusted != top {
			e.Target.ScrollY = float64(adjusted) * z
		}
	}
	for _, tab := range []string{"summary", "timeline", "code"} {
		if !s.Mounted[tab] {
			continue
		}
		page := box("height:100%;overflow:auto;font-size:13.125px;line-height:1.625")
		layer := box("position:absolute;inset:0", page)
		layer.Key = tab
		if tab == "summary" {
			style(layer, "overflow:hidden;z-index:1")
			layer.Content = paint.Layer(func(n *ui.Node) bool { return n.S.Visibility != "hidden" })
		}
		if v.Tab != tab {
			style(layer, "visibility:hidden;pointer-events:none")
		}
		switch tab {
		case "code":
			p.diff(page, v)
		case "timeline":
			p.timeline(page, v)
		default:
			p.summary(page, v)
		}
		body.Add(layer)
	}
	nav := style(row(), "flex:none;margin:7.5px 11.25px 11.25px;height:41.25px;background:var(--well);border-radius:18px;border:1px solid var(--line);padding:5.625px 15px 5.625px 5.625px;gap:1.875px")
	nav.Tag = "nav"
	if embedded {
		nav = style(row(), "flex:none;gap:1.875px;height:36px;padding:0 11.25px;border-top:1px solid color-mix(in oklab, var(--line) 60%, transparent);background:var(--bg)")
		nav.Tag = "nav"
	}
	for _, name := range []string{"Summary", "Timeline", "Code"} {
		id := strings.ToLower(name)
		b := style(button(name, func() { s.ShowTab(id); p.Menu = "" }), "height:26.25px;padding:0 11.25px;color:var(--muted);font-weight:400")
		if embedded {
			style(b, "height:22.5px;padding:0 9.375px;border-radius:11.5px")
		}
		if v.Tab == id {
			style(b, "background:color-mix(in oklab, var(--fg) 12%, transparent);color:var(--fg)")
		}
		nav.Add(b)
	}
	if v.Tab == "timeline" {
		order := "Newest first"
		if s.Oldest {
			order = "Oldest first"
		}
		info := asSpan(style(row(asSpan(style(row(a.Icon("MessageSquare", 11.25, ""), ui.Text(fmt.Sprint(v.Activity.CommentCount))), "gap:3.75px")), dim("·"), asSpan(style(row(a.Icon("GitCommitHorizontal", 11.25, ""), ui.Text(fmt.Sprint(len(v.Commits)))), "gap:3.75px"))), "gap:5.625px;font-size:11px;color:var(--muted)"))
		orderButton := style(button("", func() { s.Oldest = !s.Oldest }), "height:26.25px;padding:0 8.5px;gap:3.75px;color:var(--muted);font-weight:400")
		orderButton.Kids = nil
		orderButton.Add(a.Icon("ArrowDownUp", 11.25, ""), ui.Text(order))
		if !embedded {
			style(nav, "padding-right:26.25px")
		}
		nav.Add(fill(), row(info, orderButton))
	} else if v.Tab != "code" {
		nav.Add(fill(), asSpan(style(row(checkIcon(), ui.Text(v.ChecksSummary)), "gap:5.625px;color:var(--muted)")))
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
func asSpan(n *ui.Node) *ui.Node { n.Tag = "span"; return n }
func (p *Viewer) edit(container *ui.Node, id, text string, save func(string)) {
	key := "edit:" + id
	if current, ok := p.drafts[key]; ok {
		container.Kids = nil
		container.Add(box("flex:1;min-width:0", view.Field(current, "Edit "+id, func(s string) { p.drafts[key] = s }, nil), row(button("Cancel", func() { delete(p.drafts, key) }), button("Save", func() { save(p.drafts[key]); delete(p.drafts, key) }))))
		return
	}
	b := style(button("", func() { p.drafts[key] = text }).Add(a.Icon("Pencil", 11.25, "")), "width:22.5px;padding:0;opacity:0")
	b.Attr = map[string]string{"title": "Edit " + id}
	b.BeforeScroll = func(n *ui.Node) {
		n.S.Opacity = 0
		if n.FocusVisible || n.Hover || container.Hover {
			n.S.Opacity = 1
		}
	}
	container.Add(b)
}
func stats(add, del int) *ui.Node {
	return asSpan(style(row(style(label(fmt.Sprintf("+%d", add)), "color:var(--positive)"), style(label(fmt.Sprintf("-%d", del)), "color:var(--red)")), "font-family:var(--mono);gap:3.75px;flex:none"))
}
func (p *Viewer) menu(v state.PRView) *ui.Node {
	s := p.Page
	m := box("position:absolute;top:36px;right:15px;width:335.68px;max-width:95%;max-height:80%;overflow:auto;background:var(--well);border:1px solid var(--line);padding:3.75px;border-radius:13.5px;box-shadow:0 10px 15px -3px #0000001a, 0 4px 6px -4px #0000001a;z-index:10")
	m.Content = paint.Layer(func(*ui.Node) bool { return true })
	add := func(text string, f func()) {
		b := style(button("", func() { p.Menu = ""; f() }), "height:26.25px;width:100%;justify-content:flex-start;font-size:13.125px;font-weight:400;padding:0 7.5px;gap:7.5px;line-height:18.75px")
		b.Tag = "div"
		b.Attr = map[string]string{"role": "menuitem", "tabindex": "0"}
		b.Kids = nil
		if p.Menu == "actions" {
			icon := cmp.Or(map[string]string{"Refresh": "RefreshCw", "Fix findings in a chat": "Hammer", "Convert to draft": "GitPullRequestDraft", "Copy link": "Link", "Close pull request": "GitPullRequestClosed"}[text], "GitMerge")
			b.Add(a.Icon(icon, 13.125, ""))
			if text == "Close pull request" {
				style(b, "color:var(--error-foreground)")
			}
			if strings.HasPrefix(text, "✓ ") {
				style(b, "background:color-mix(in oklab, var(--fg) 8%, transparent);border-radius:9.5px")
				text = strings.TrimPrefix(text, "✓ ")
			}
			if slices.Contains(v.MergeMethods, text) {
				text = strings.ToUpper(text[:1]) + text[1:]
			}
		}
		m.Add(b.Add(label(text)))
	}
	if v.ConfirmTitle != "" {
		m.Add(label(v.ConfirmTitle), box("padding:8px", ui.Text(v.ConfirmText)))
		add("Cancel", func() { s.ConfirmAction(false) })
		add("Confirm", func() { s.ConfirmAction(true) })
		return m
	}
	switch p.Menu {
	case "freshness":
		m.Add(box("padding:8px", ui.Text(v.Freshness)))
		for _, method := range v.UpdateMethods {
			add(method, func() { s.Action("update-branch", method) })
		}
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
		right := 120.5546875
		if v.Primary != "" {
			right += 55.265625
		}
		if p.Width > 0 {
			right = min(right, max(float64(p.Width)*0.025, float64(p.Width)-345))
		}
		style(m, fmt.Sprintf("right:%.8fpx", right))
		separator := func() { m.Add(box("height:1px;margin:3.75px 7.5px;background:var(--line)")) }
		add("Refresh", s.Refresh)
		handoff := func(kind, title, detail, icon string) {
			b := button("", func() { p.Menu = ""; s.Handoff(kind) })
			b.Kids = nil
			b.Tag = "div"
			b.Attr = map[string]string{"role": "menuitem", "tabindex": "0"}
			b.Add(asSpan(style(row(a.Icon(icon, 13.125, "")), "align-self:flex-start;margin-top:1.875px;flex:none")), asSpan(box("display:flex;flex-direction:column;text-align:left;line-height:18.75px;min-width:0;white-space:normal", label(title), style(dim(detail), "font-size:11.25px;line-height:15px;white-space:normal"))))
			m.Add(style(b, "min-height:41.25px;height:auto;width:100%;justify-content:flex-start;font-size:13.125px;font-weight:400;gap:7.5px;padding:3.75px 7.5px"))
		}
		handoff("ask", "Ask a question", "Opens a chat that knows which pull request you mean.", "MessageCircleQuestion")
		handoff("explain", "Explain this PR", "A walk through the diff and what to read closely.", "BookOpen")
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
	meta := ui.El("section", "px-4 py-3 text-xs")
	style(meta, "line-height:1.3333333334")
	field := func(name, icon string) *ui.Node {
		heading := asSpan(style(row(a.Icon(icon, 13.125, ""), ui.Text(name)), "gap:5.625px;width:90px;flex:none;color:var(--muted)"))
		value := asSpan(style(row(), "gap:5.625px"))
		meta.Add(style(row(heading, asSpan(box("flex:1;min-width:0", value))), "padding:5.625px 0"))
		return value
	}
	reviewers := field("Reviewers", "Users")
	people := asSpan(style(row(), "gap:0"))
	for _, r := range v.Reviewers {
		people.Add(asSpan(box("position:relative", asSpan(row(avatar(r.Login, 15))))))
	}
	reviewers.Add(people)
	if v.ViewerPermissions.RequestReviewers {
		reviewers.Add(style(button("", func() { s.Reviewers(); p.toggle("reviewers") }).Add(a.Icon("UserPlus", 13.125, "")), "width:22.5px;padding:0"))
	}
	labels := field("Labels", "Tag")
	style(labels, "gap:3.75px")
	for _, l := range v.Labels {
		color := "var(--blue)"
		if l.Color != nil {
			color = "#" + strings.TrimPrefix(*l.Color, "#")
		}
		dot := asSpan(box("width:7.5px;height:7.5px;border-radius:4px;background:" + color))
		labels.Add(asSpan(style(row(dot, label(l.Name)), "border:1px solid color-mix(in oklab, var(--line) 70%, transparent);background:color-mix(in oklab, var(--well) 40%, transparent);border-radius:12px;padding:1.875px 7.5px 1.875px 5.625px;gap:5.625px")))
	}
	comments := field("Comments", "MessageSquare")
	comments.Add(ui.Text(fmt.Sprintf("%d comments", v.Activity.CommentCount)))
	n.Add(meta)
	section := func(name string, content *ui.Node) {
		group := box("")
		n.Add(group)
		heading := style(button("", func() { p.folded[name] = !p.folded[name] }), "flex:1;border-radius:0;height:41.25px;justify-content:flex-start;padding:0 15px;font-size:13.125px;font-weight:500;line-height:18.75px;gap:5.625px")
		heading.Kids = nil
		arrow := "ChevronDown"
		if p.folded[name] {
			arrow = "ChevronRight"
		}
		heading.Add(label(name), style(a.Icon(arrow, 13.125, ""), "color:var(--muted)"))
		bar := style(row(heading), "border-top:1px solid color-mix(in oklab, var(--line) 60%, transparent);padding-right:15px;gap:0")
		if name == "Checks" || name == "Comments" {
			count := len(v.Checks)
			if name == "Comments" {
				count = v.Activity.CommentCount
			}
			heading.Add(style(dim(fmt.Sprint(count)), "font-size:11.25px;line-height:15px;font-weight:400;font-variant-numeric:tabular-nums"))
		}
		if name == "Comments" && len(v.Comments) > 0 {
			order := "Newest first"
			if s.OldestComments {
				order = "Oldest first"
			}
			b := style(button("", func() { s.OldestComments = !s.OldestComments }), "height:26.25px;padding:0 8.5px;gap:3.75px;color:var(--muted);line-height:15px;font-size:11.25px;font-weight:400")
			b.Kids = nil
			bar.Add(b.Add(a.Icon("ArrowDownUp", 11.25, ""), ui.Text(order)))
		}
		group.Add(bar)
		if !p.folded[name] {
			group.Add(box("", box("padding:0 15px 15px", content)))
		}
	}
	text := box("flex:1;min-width:0", p.md("body", v.Body))
	description := style(row(text), "align-items:flex-start;gap:3.75px")
	if v.CanEdit {
		p.edit(description, "body", v.Body, s.UpdateBody)
	}
	desc := box("", description)
	p.reactionBar(desc, v, "")
	section("Description", desc)
	checks := box("")
	for i, k := range v.Checks {
		title, icon, color := "Failed", "X", "var(--red)"
		switch k.Status {
		case "success":
			title, icon, color = "Passed", "CheckCircle2", "var(--positive)"
		case "pending":
			title, icon, color = "Running", "Loader", "var(--pending)"
		case "skipped":
			title, icon, color = "Skipped", "Minus", "var(--muted)"
		}
		b := style(button("", func() {
			if k.URL != nil && s.Send != nil {
				s.Send("open", *k.URL)
			}
		}), "flex:1;height:26.25px;gap:7.5px;font-weight:400;line-height:15px;padding:0 7.5px")
		b.Kids = nil
		b.Add(style(a.Icon(icon, 13.125, ""), "color:"+color), style(label(k.Name), "flex:1;text-align:left"), dim(title))
		krow := style(row(b), "padding-right:3.75px")
		if i > 0 {
			style(krow, "margin-top:1.875px")
		}
		checks.Add(krow)
	}
	section("Checks", checks)
	commentList := box("")
	conversation := box("", commentList)
	if v.HiddenComments > 0 {
		commentList.Add(button("Show earlier", func() { s.ShownComments += 30 }))
	}
	if len(v.Comments) == 0 {
		commentList.Add(dim("No comments yet."))
	}
	for i, c := range v.Comments {
		article := box("padding:11.25px;border:1px solid color-mix(in oklab, var(--line) 60%, transparent);border-radius:13.5px;background:var(--well);min-height:144.5px")
		article.Tag = "article"
		article.Key = c.ID
		if i > 0 {
			style(article, "margin-top:11.25px")
		}
		commentList.Add(article)
		who := asSpan(style(row(asSpan(box("", avatar(actor(c.Author), 15))), label(p.age(c.CreatedAt))), "flex:1;font-size:11.25px;line-height:15px;color:var(--muted)"))
		if c.ReviewState != nil {
			status := strings.ToLower(strings.ReplaceAll(*c.ReviewState, "_", " "))
			if status != "" {
				who.Add(label(strings.ToUpper(status[:1]) + status[1:]))
			}
		}
		top := row(who)
		if c.Finding != "" {
			top.Add(button("Fix", func() { s.Handoff(c.Finding) }))
		}
		article.Add(top)
		if c.Path != nil {
			article.Add(dim(*c.Path))
		}
		body := style(row(box("flex:1;min-width:0", p.md(c.ID, c.Body))), "margin-top:7.5px;align-items:flex-start;gap:3.75px")
		if c.Editable {
			p.edit(body, c.ID, c.Body, func(text string) { s.EditComment(c.ID, c.Kind, text) })
		}
		article.Add(body)
		p.reactionBar(article, v, c.ID)
	}
	if v.ViewerPermissions.Comment {
		input := style(view.Field(p.drafts["comment"], "Leave a comment", func(text string) { p.drafts["comment"] = text }, nil), "width:100%;min-height:65.625px;border:0")
		input.Tag = "textarea"
		send := style(button("", func() {
			if text := strings.TrimSpace(p.drafts["comment"]); text != "" {
				s.PostComment(text)
				delete(p.drafts, "comment")
			}
		}), "background:var(--primary);color:white;padding:0 8.5px;gap:3.75px;line-height:15px")
		send.Kids = nil
		send.Add(a.Icon("Send", 13.125, ""), ui.Text("Comment"))
		conversation.Add(box("margin-top:11.25px", asSpan(box("display:flex;width:100%;border-radius:13.5px;border:1px solid var(--line)", input)), style(row(fill(), send), "margin-top:7.5px")))
	}
	section("Comments", conversation)
}
func (p *Viewer) reactionBar(parent *ui.Node, v state.PRView, subject string) {
	key := "reactions:" + subject
	bar := style(row(), "gap:3.75px;margin-top:7.5px")
	reactions := v.Reactions[subject]
	active := map[string]bool{}
	act := func(content string) { p.Page.React(subject, content, !active[content]); p.folded[key] = false }
	for _, r := range reactions {
		active[r.Content] = r.ViewerHasReacted
		b := style(button("", func() { act(r.Content) }), "padding:0 7.5px;border:1px solid color-mix(in oklab, var(--line) 70%, transparent);gap:3.75px;font-weight:400;line-height:15px;color:var(--muted);background:color-mix(in oklab, var(--well) 40%, transparent)")
		if r.ViewerHasReacted {
			style(b, "color:var(--primary);border-color:var(--primary)")
		}
		b.Attr = map[string]string{"title": r.Tooltip}
		b.Kids = nil
		b.Add(label(r.Emoji), style(label(fmt.Sprint(r.Count)), "font-variant-numeric:tabular-nums"))
		bar.Add(b)
	}
	if v.ViewerPermissions.Comment {
		b := style(button("", func() { p.folded[key] = !p.folded[key] }), "width:26.375px;padding:0;border:1px solid color-mix(in oklab, var(--line) 70%, transparent);color:var(--muted)")
		b.Kids = nil
		bar.Add(b.Add(a.Icon("SmilePlus", 13.125, "")))
	}
	if len(bar.Kids) > 0 {
		parent.Add(bar)
	}
	if p.folded[key] {
		picker := row()
		for _, e := range [][2]string{{"thumbs-up", "👍"}, {"thumbs-down", "👎"}, {"laugh", "😄"}, {"hooray", "🎉"}, {"confused", "😕"}, {"heart", "❤️"}, {"rocket", "🚀"}, {"eyes", "👀"}} {
			picker.Add(button(e[1], func() { act(e[0]) }))
		}
		parent.Add(picker)
	}
}
func avatar(name string, size float64) *ui.Node {
	initial := ""
	for _, r := range name {
		initial = strings.ToUpper(string(r))
		break
	}
	n := style(label(initial), fmt.Sprintf("display:flex;align-items:center;justify-content:center;background:var(--well);color:var(--muted);border-radius:50%%;width:%gpx;height:%gpx;font-size:%gpx;font-weight:500;flex:none", size, size, max(8, size*.5)))
	n.Attr = map[string]string{"title": name}
	return n
}
func (p *Viewer) timeline(n *ui.Node, v state.PRView) {
	list := box("position:relative;max-width:720px;margin:0 auto;font-size:11.25px;line-height:1.3333333334")
	n.Add(box("padding:18.75px 0", list))
	if len(v.Rows) > 1 {
		list.Add(asSpan(box("position:absolute;left:15px;top:3.75px;bottom:18.75px;width:1px;background:color-mix(in oklab, var(--line) 45%, transparent)")))
	}
	for gi, g := range v.Rows {
		if len(g.Events) == 0 {
			continue
		}
		e := g.Events[0]
		key := "group:" + e.ID
		item := box("position:relative;margin-bottom:18.75px;padding-left:45px")
		if gi == len(v.Rows)-1 {
			style(item, "margin-bottom:0")
		}
		item.Key = key
		list.Add(item)
		glyph := style(avatar(actor(e.Actor), 26.25), "font-size:9px")
		body := style(row(), "height:45px;width:100%;cursor:pointer")
		mark := asSpan(style(row(glyph), "position:absolute;left:0;top:7.5px;width:30px;height:30px;justify-content:center;background:var(--bg)"))
		item.Add(mark)
		if g.Kind == "comments" {
			item.Add(box("", body))
		} else {
			item.Add(body)
		}
		style(body, "gap:9.375px")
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
			style(body, "gap:11.25px")
			if !p.folded[key] {
				style(glyph, "opacity:0.45")
				style(body, "color:var(--muted);opacity:0.55")
				body.BeforeScroll = func(n *ui.Node) {
					if n.Hover || n.FocusVisible {
						n.S.Opacity = 1
					} else {
						n.S.Opacity = 0.55
					}
				}
			}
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
			item.Tag = "button"
			style(item, "display:block;width:100%;text-align:left")
			item.Handler = func(ev *ui.Event) {
				if ev.Type == "click" {
					p.Page.SelectCommit(e.ID)
				}
			}
		case e.Kind == "opened":
			title = actor(e.Actor) + "    Pull request opened"
		}
		switch {
		case e.Kind == "opened":
			mark.Kids = nil
			mark.Add(asSpan(style(row(a.Icon("GitPullRequest", 13.125, "")), "width:26.25px;height:26.25px;justify-content:center;color:var(--muted);background:var(--bg)")))
			style(mark, "top:6.39px")
			style(body, "display:block;height:auto;padding:5.625px 0")
			body.Add(style(row(label(actor(e.Actor)), label("Pull request opened")), "gap:5.625px;font-weight:600"), box("margin-top:1.875px;font-size:11px;color:var(--muted)", ui.Text(meta)))
		case e.Kind == "commit":
			detail := style(row(ui.El("code", "font-mono", ui.Text(strings.TrimPrefix(e.Title, "Commit "))), label(p.age(e.At))), "font-size:10px;line-height:15px;color:var(--muted);margin-top:3.75px")
			body.Add(box("flex:1;min-width:0", box("font-weight:600;white-space:nowrap;overflow:hidden", ui.Text(title)), detail))
			if e.Additions != nil && e.Deletions != nil {
				body.Add(style(stats(*e.Additions, *e.Deletions), "font-size:10px;line-height:15px"))
			}
		default:
			body.Add(asSpan(box("display:block;flex:1;text-align:left", style(label(title), "display:block;font-weight:600"), style(dim(meta), "display:block;font-size:10px;line-height:1.5"))))
			if g.Kind == "comments" {
				arrow := "ChevronDown"
				if p.folded[key] {
					arrow = "ChevronUp"
				}
				body.Add(style(a.Icon(arrow, 13.125, ""), "color:var(--muted)"))
			}
		}
	}
}
