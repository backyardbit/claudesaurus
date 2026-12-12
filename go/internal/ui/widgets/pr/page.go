//go:build darwin && skia

package pr

import (
	"cmp"
	"fmt"
	api "github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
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

func class(n *ui.Node, name string) *ui.Node {
	n.Cls = name
	return n
}

const (
	controlBase  = "relative inline-flex shrink-0 cursor-pointer items-center justify-center "
	controlFocus = "outline-none transition-shadow focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:ring-offset-background disabled:pointer-events-none disabled:opacity-64 [&_svg]:pointer-events-none [&_svg]:shrink-0 "
	smallControl = controlBase + "whitespace-nowrap rounded-[var(--control-radius)] border font-medium " + controlFocus + "h-6 gap-1 px-2 text-xs [&_svg:not([class*='size-'])]:size-3.5 "
	warningClass = "inline-flex shrink-0 cursor-help items-center rounded-sm text-amber-600 outline-none focus-visible:ring-2 focus-visible:ring-ring"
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

func (p *Viewer) Tree() *ui.Node {
	portal := box("height:0;--muted:var(--muted-foreground);color:var(--fg)")
	content := p.content(false, portal)
	root := view.Document("pr", content)
	toasts := class(box("position:absolute;top:60px;right:15px;width:337.5px;max-width:95%;display:flex;flex-direction:column;gap:7.5px;z-index:100"), "fixed top-16 right-4 z-100 flex w-[calc(100%-2rem)] max-w-90 flex-col gap-2")
	if msg := p.Page.Toast; msg != "" {
		toasts.Add(box("background:var(--bg);padding:11.25px;border:1px solid var(--line);border-radius:13.5px", ui.Text(msg)))
	}
	root.Kids[0].Add(box("height:0", toasts))
	if len(portal.Kids) > 0 {
		root.Kids[0].Add(portal)
		root.Capture, content.Capture = content.Capture, nil
	}
	return root
}
func (p *Viewer) Content() *ui.Node {
	n := p.content(true, nil)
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
		n.Cls = "chat-markdown w-full min-w-0 text-sm leading-relaxed text-foreground/80 [overflow-wrap:anywhere] [word-break:break-word]"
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
					if k.Tag == "ul" && li.Tag == "li" && li.Content != nil && !strings.Contains(k.Cls, "contains-task-list") {
						li.Content = disc{}
					}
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
func (p *Viewer) content(embedded bool, portal *ui.Node) *ui.Node {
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
	style(n, "--positive:oklch(59.6% 0.145 163.225);--pending:oklch(66.6% 0.179 58.318)")
	if p.Dark {
		style(n, "--positive:color-mix(in srgb, oklch(84.5% 0.143 164.978) 90%, transparent);--pending:color-mix(in srgb, oklch(82.8% 0.189 84.429) 90%, transparent)")
	}
	if v.Loading {
		return n.Add(dim("Loading pull request…"))
	}
	for _, msg := range []string{v.Target.Problem, v.DetailLoad.Problem, v.ActivityLoad.Problem, v.Problem} {
		if msg != "" {
			n.Add(label(msg))
		}
	}
	if embedded && v.Toast != "" {
		n.Add(label(v.Toast))
	}
	if !v.DetailLoad.Loaded {
		return n
	}
	more := style(button("", func() { p.toggle("actions") }).Add(a.Icon("Ellipsis", 15, "lucide-more-horizontal size-4")), "width:22.5px;padding:0;color:var(--muted)")
	more.Cls = controlBase + "gap-1.5 whitespace-nowrap rounded-[var(--control-radius)] border font-medium text-sm " + controlFocus + "[&_svg:not([class*='size-'])]:size-3.5 border-transparent text-muted-foreground [:hover,[data-pressed]]:bg-accent [:hover,[data-pressed]]:text-foreground size-6"
	if p.Menu == "actions" {
		style(more, "background:var(--hover);border-radius:999px")
	}
	checkout := button("", func() { p.toggle("checkout") })
	checkout.Cls = smallControl + "border-input bg-popover text-foreground shadow-xs/5 [:hover,[data-pressed]]:bg-accent/50 dark:bg-input/32 dark:[:hover,[data-pressed]]:bg-input/64"
	checkout.Kids = nil
	checkout.Add(a.Icon("GitBranch", 11.25, "size-3"), ui.Text("Check out"), style(a.Icon("ChevronDown", 11.25, "size-3 text-muted-foreground"), "color:var(--muted)"))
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
		tone := map[string]string{"merged": "text-violet-600 dark:text-violet-300/90", "closed": "text-red-600 dark:text-red-300/90", "draft": "text-zinc-500 dark:text-zinc-400/80"}
		badge.Cls = "shrink-0 font-medium underline-offset-2 hover:underline " + cmp.Or(tone[v.StateLabel], "text-emerald-600 dark:text-emerald-300/90")
		badge.Attr = map[string]string{"title": v.StateLabel}
		return badge
	}
	repo := style(dim(v.Repository), "white-space:nowrap;min-width:0;overflow:hidden;text-overflow:ellipsis")
	repo.Cls = "min-w-0 truncate"
	identity := style(row(repo, prNumber()), "gap:3.75px")
	short := style(row(prNumber(), style(label(v.Title), "font-weight:500;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;min-width:0")), "position:absolute;top:13.125px;left:0;right:0;gap:5.625px")
	short.Kids[1].Cls = "min-w-0 truncate font-medium text-foreground"
	const identityBase = "col-start-1 row-start-1 flex min-w-0 items-center text-xs transition-opacity motion-reduce:transition-none "
	visible, hidden := "opacity-100 delay-75 duration-150", "pointer-events-none opacity-0 duration-100"
	if v.Condensed {
		visible, hidden = hidden, visible
	}
	identity.Cls = identityBase + "gap-1 text-muted-foreground " + visible
	short.Cls = identityBase + "gap-1.5 " + hidden
	checkIcon := func() *ui.Node {
		return class(asSpan(row(style(a.Icon("CircleDot", 13.125, "size-3.5 text-amber-600 dark:text-amber-400/90"), "color:var(--pending)"))), "inline-flex shrink-0 cursor-pointer items-center")
	}
	if v.ChecksSummary != "" {
		short.Add(asSpan(style(row(checkIcon(), ui.Text(v.ChecksSummary)), "gap:3.75px;font-size:10px;flex:none;color:var(--muted)")))
		short.Kids[2].Cls = "flex shrink-0 items-center gap-1 text-[10px] text-muted-foreground"
	}
	if embedded {
		style(short, "top:9.375px")
	}
	if v.Condensed {
		style(identity, "visibility:hidden;pointer-events:none")
	} else {
		style(short, "visibility:hidden;pointer-events:none")
	}
	titleArea := box("flex:1;min-width:0;position:relative;display:flex;flex-direction:column;align-items:stretch;justify-content:center;height:100%", identity, short)
	actions := style(row(more, style(checkout, "background:var(--well);border:1px solid var(--line);gap:3.75px;padding:0 7.5px;box-shadow:0 1px 2px color-mix(in srgb, black 5%, transparent)")), "flex:none;height:41.25px;gap:3.75px")
	if p.Dark {
		style(checkout, "background:color-mix(in oklab, var(--line) 32%, transparent)")
	}

	if v.Primary != "" {
		actions.Add(style(button(map[string]string{"merge": "Merge", "ready": "Ready", "resolve": "Resolve"}[v.Primary], func() {
			if v.Primary == "resolve" {
				s.Handoff("conflicts")
			} else {
				s.Action(v.Primary, "")
			}
		}), "background:var(--claude);color:white;padding:0 7.5px;border:1px solid var(--claude);box-shadow:0 1px 2px color-mix(in srgb, black 5%, transparent)"))
		actions.Kids[len(actions.Kids)-1].Cls = smallControl + "border-primary bg-primary text-primary-foreground shadow-xs [:hover,[data-pressed]]:bg-primary/90"
	}
	if p.Menu == "actions" {
		rest := actions.Kids[1:]
		actions.Kids = nil
		actions.Add(focusGuard(), more, focusGuard(), focusGuard(), asSpan(box("display:none")), focusGuard())
		actions.Add(rest...)
	}
	h := "h-11"
	style(titleArea, "height:41.25px;margin-left:15px")
	style(actions, "margin-right:15px")
	if embedded {
		h = "h-9"
		style(titleArea, "height:33.75px")
		style(actions, "height:33.75px")
	}
	titleArea.Cls = "ml-4 grid min-w-0 items-center " + h
	actions.Cls = "mr-4 flex min-w-0 flex-nowrap items-center justify-end gap-1 " + h
	// Flex wrapping implements the two-column grid with full-width detail rows.
	head := box("display:flex;flex-wrap:wrap;align-items:flex-start;column-gap:7.5px;row-gap:0;flex:none;border-bottom:1px solid color-mix(in oklab, var(--line) 60%, transparent)", titleArea, actions)
	head.Cls = "grid shrink-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 border-b border-border/60"
	title := ui.El("h1", "min-w-0 flex-1 text-base font-semibold leading-snug", ui.Text(v.Title))
	style(title, "font-size:15px;font-weight:600;line-height:1.375;flex:1")
	titleRow := style(row(title), "min-height:22.5px;align-items:flex-start;gap:3.75px")
	titleRow.Cls = "group flex min-w-0 items-start gap-1"
	if v.CanEdit {
		p.edit(titleRow, "title", v.Title, s.UpdateTitle)
	}
	author := asSpan(style(row(avatar(actor(v.Author), 15), label(actor(v.Author))), "gap:5.625px;font-weight:500"))
	info := asSpan(style(row(author, dim("·"), ui.El("span", "", ui.Text("updated "), ui.Text(p.age(v.UpdatedAt)))), "margin-top:7.5px;height:15px;gap:5.625px;color:var(--muted)"))
	author.Cls = "flex min-w-0 items-center gap-1.5 font-medium"
	author.Kids[0].Cls = "flex size-4 shrink-0 items-center justify-center rounded-full bg-muted text-[8px] font-medium text-muted-foreground"
	author.Kids[1].Cls = "truncate"
	info.Cls = "flex min-w-0 items-center gap-1.5 mt-2 text-xs text-muted-foreground"
	info.Kids[1].Cls = "shrink-0 text-muted-foreground/50"
	style(info.Kids[1], "color:color-mix(in oklab,var(--muted-foreground) 50%,transparent)")
	branch := func(name string) *ui.Node {
		b := style(button("", func() { s.Copy(name) }), "font-family:var(--mono);background:var(--well);padding:3.75px 7.5px;max-width:240px;border-radius:11.5px;min-width:0;flex-shrink:1;overflow:hidden;text-overflow:ellipsis;font-weight:400")
		b.Kids = nil
		b.Add(style(ui.El("code", "truncate", ui.Text(name)), "text-align:left;min-width:0;overflow:hidden;text-overflow:ellipsis"))
		return b
	}
	base := branch(v.BaseBranch)
	base.Cls = "min-w-0 max-w-48 shrink truncate rounded-md bg-muted px-2 py-1 font-mono text-xs text-foreground"
	base.Tag = "code"
	base.Kids = nil
	base.Add(ui.Text(v.BaseBranch))
	style(base, "max-width:180px;display:block")
	fileLabel := "files"
	if v.ChangedFiles == 1 {
		fileLabel = "file"
	}
	files := asSpan(style(row(a.Icon("FileDiff", 13.125, "size-3.5"), ui.El("span", "", ui.Text(fmt.Sprint(v.ChangedFiles)), ui.Text(" "), ui.Text(fileLabel))), "gap:5.625px;white-space:nowrap;color:var(--muted);font-variant-numeric:tabular-nums"))
	counts := asSpan(style(row(files, stats(v.Additions, v.Deletions)), "flex:none;margin-left:auto"))
	branches := style(row(base), "margin-top:15px")
	files.Cls = "inline-flex items-center gap-1.5 tabular-nums"
	counts.Cls = "ml-auto inline-flex shrink-0 items-center justify-end gap-2"
	branches.Cls = "mt-4 flex min-w-0 items-center gap-2 text-xs text-muted-foreground"
	if v.Freshness != "" {
		warning := style(button("", func() { p.toggle("freshness") }), "padding:0;width:13.125px;height:13.125px;color:#e17100")
		warning.Kids = nil
		warning.Cls = warningClass
		warning.Attr = map[string]string{"title": v.Freshness}
		branches.Add(warning.Add(a.Icon("TriangleAlert", 13.125, "size-3.5")))
	}
	headBranch := branch(v.HeadBranch)
	headBranch.Cls = "grid min-w-0 max-w-64 shrink cursor-pointer rounded-md bg-muted px-2 py-1 font-mono text-xs text-foreground outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring"
	style(headBranch, "display:flex;position:relative")
	headBranch.Kids[0].Cls = "col-start-1 row-start-1 min-w-0 truncate transition-opacity duration-150 opacity-100"
	headBranch.Add(style(ui.El("span", "col-start-1 row-start-1 truncate text-center transition-opacity duration-150 opacity-0", ui.Text("Copied")), "position:absolute;inset:3.75px 7.5px;text-align:center;opacity:0"))
	headBranch.BeforeScroll = func(n *ui.Node) {
		if n.Hover {
			n.S.Background = css.Color(n.Vars["--hover"])
		} else {
			n.S.Background = css.Color(n.Vars["--well"])
		}
	}
	branches.Add(style(a.Icon("ArrowLeft", 15, "size-4 shrink-0"), "color:var(--muted)"), headBranch, counts)
	compact := asSpan(style(row(label(v.BaseBranch)), "font-family:var(--font-mono);gap:3.75px;color:var(--muted);min-width:0"))
	if v.Freshness != "" {
		warning := style(button("", func() { p.toggle("freshness") }), "width:11.25px;height:11.25px;padding:0;color:var(--pending)")
		warning.Kids = nil
		warning.Cls = warningClass
		compact.Add(warning.Add(a.Icon("TriangleAlert", 11.25, "size-3")))
	}
	compact.Add(a.Icon("ArrowLeft", 11.25, "size-3 shrink-0"), style(label(v.HeadBranch), "white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0"))
	compactCounts := asSpan(style(row(asSpan(style(row(a.Icon("FileDiff", 11.25, "size-3"), ui.Text(fmt.Sprint(v.ChangedFiles))), "gap:3.75px;font-variant-numeric:tabular-nums")), stats(v.Additions, v.Deletions)), "margin-left:auto;flex:none;color:var(--muted)"))
	summaryLine := style(row(compact, compactCounts), "padding:0 15px 7.5px;font-size:11px;line-height:1.5;gap:3.75px")
	compact.Cls = "inline-flex min-w-0 shrink items-center gap-1 font-mono text-[11px] text-muted-foreground"
	compact.Kids[0].Cls = "truncate"
	compact.Kids[len(compact.Kids)-1].Cls = "truncate"
	compactCounts.Cls = "ml-auto inline-flex shrink-0 items-center gap-2 text-[11px] text-muted-foreground"
	compactCounts.Kids[0].Cls = "inline-flex items-center gap-1 tabular-nums"
	compactCounts.Kids[1].Cls = strings.TrimSuffix(compactCounts.Kids[1].Cls, "text-xs") + "text-[11px]"
	summaryLine.Cls = "flex min-w-0 items-center gap-1 px-4 pb-2"
	full := box("display:flex;flex-direction:column", box("margin-top:11.25px;padding:0 15px 15px", titleRow, info, branches))
	full.Kids[0].Cls = "col-span-2 mt-3 min-w-0 px-4 pb-4"
	fold := func(content *ui.Node, open bool) *ui.Node {
		wrapper := box("display:block;flex:none;width:100%;overflow:hidden", content)
		wrapper.Cls = "col-span-2 grid grid-rows-[1fr]"
		content.Cls = "min-h-0 overflow-hidden opacity-100 transition-opacity duration-200 ease-out motion-reduce:transition-none"
		if !open {
			wrapper.Cls = "col-span-2 grid grid-rows-[0fr] transition-[grid-template-rows] duration-200 ease-out motion-reduce:transition-none"
			content.Cls = "min-h-0 overflow-hidden opacity-0"
			style(wrapper, "height:0;visibility:hidden;pointer-events:none")
		}
		return wrapper
	}
	head.Add(fold(box("height:100%;min-height:0;overflow:hidden", summaryLine), v.Condensed), fold(full, !v.Condensed))
	body := box("position:relative;flex:1;min-height:0;overflow:hidden")

	body.Cls = "relative min-h-0 flex-1 overflow-hidden"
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
		page.Cls = map[string]string{"summary": "h-full overflow-y-auto", "timeline": "h-full overflow-y-auto px-4 py-5", "code": "flex h-full min-h-0 flex-col"}[tab]
		style(page, "display:block;padding:0")
		layer.Cls = "absolute inset-0"
		layer.Key = tab
		if tab == "summary" {
			style(layer, "overflow:hidden;z-index:1")
			layer.Content = paint.Layer(func(n *ui.Node) bool { return n.S.Visibility != "hidden" })
		}
		if v.Tab != tab {
			layer.Cls += " invisible"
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
	nav := style(row(), "flex:none;margin:7.5px 11.25px 11.25px;height:41.25px;background:var(--well);border-radius:999px;border:1px solid var(--line);padding:5.625px 15px 5.625px 5.625px;gap:1.875px")
	nav.Tag = "nav"
	nav.Cls = "mx-3 mt-2 mb-3 flex h-11 shrink-0 items-center gap-0.5 rounded-full border bg-card pr-4 pl-1.5"
	if embedded {
		nav = style(row(), "flex:none;gap:1.875px;height:36px;padding:0 11.25px;border-top:1px solid color-mix(in oklab, var(--line) 60%, transparent);background:var(--bg)")
		// Chromium rounds the iframe viewport height independently of its origin.
		nav.BeforeScroll = func(n *ui.Node) {
			f := n.Parent
			dh := math.Round(f.H) - f.H
			n.S.TranslateY = layout.P(dh / layout.Zoom)
		}
		nav.Tag = "nav"
		nav.Cls = "flex h-[2.4rem] shrink-0 items-center gap-0.5 border-t border-border/60 bg-background px-3"
	}
	for _, name := range []string{"Summary", "Timeline", "Code"} {
		id := strings.ToLower(name)
		b := style(button(name, func() { s.ShowTab(id); p.Menu = "" }), "height:26.25px;padding:0 11.25px;border-radius:999px;color:var(--muted);font-weight:400")
		if embedded {
			style(b, "height:22.5px;padding:0 9.375px;border-radius:11.5px")
		}
		if v.Tab == id {
			style(b, "background:color-mix(in oklab, var(--fg) 12%, transparent);color:var(--fg)")
		}
		b.Cls = "inline-flex items-center gap-1.5 text-xs transition-colors "
		if embedded {
			b.Cls += "rounded-md px-2.5 py-1 "
		} else {
			b.Cls += "rounded-full px-3 py-1.5 "
		}
		if v.Tab == id {
			b.Cls += "bg-foreground/12 text-foreground"
		} else {
			b.Cls += "text-muted-foreground hover:text-foreground"
		}
		nav.Add(b)
	}
	if v.Tab == "timeline" {
		counter := func(glyph *ui.Node, count int) *ui.Node {
			return class(asSpan(style(row(glyph, ui.Text(fmt.Sprint(count))), "gap:3.75px")), "inline-flex items-center gap-1")
		}
		info := class(asSpan(style(row(counter(a.Icon("MessageSquare", 11.25, "size-3"), v.Activity.CommentCount), class(style(dim("·"), "opacity:0.5"), "shrink-0 text-muted-foreground/50"), counter(a.Icon("GitCommitHorizontal", 11.25, "lucide-git-commit size-3"), len(v.Commits))), "gap:5.625px;font-size:11px;line-height:1.3333333334;color:var(--muted)")), "flex min-w-0 items-center gap-1.5 whitespace-nowrap text-[11px] transition-opacity max-[440px]:hidden")
		if p.Width > 0 && p.Width <= 440 {
			style(info, "display:none")
		}
		controls := style(row(info, orderToggle(&s.Oldest)), "margin-left:auto;flex:none;line-height:1.3333333334;color:var(--muted)")
		nav.Add(class(controls, "ml-auto flex shrink-0 items-center gap-2 text-xs text-muted-foreground"))
	} else if v.Tab != "code" {
		nav.Add(class(asSpan(style(row(checkIcon(), ui.Text(v.ChecksSummary)), "margin-left:auto;gap:5.625px;color:var(--muted);line-height:1.3333333334")), "ml-auto inline-flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground"))
	}
	for _, control := range []*ui.Node{identity, short, more, checkout, info, branches, base, headBranch, counts.Kids[1]} {
		style(control, "line-height:1.3333333334")
	}
	for _, tab := range nav.Kids {
		if tab.Tag == "button" {
			style(tab, "line-height:1.3333333334")
		}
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
		if portal == nil {
			portal = n
		}
		portal.Add(cover, p.menu(v))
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
	b := style(button("", func() { p.drafts[key] = text }).Add(a.Icon("Pencil", 11.25, "size-3")), "width:22.5px;padding:0;opacity:0")
	b.Cls = "relative inline-flex cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-[var(--control-radius)] border font-medium text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:ring-offset-background disabled:pointer-events-none disabled:opacity-64 [&_svg]:pointer-events-none [&_svg]:shrink-0 size-6 [&_svg:not([class*='size-'])]:size-3.5 border-transparent [:hover,[data-pressed]]:bg-accent shrink-0 text-muted-foreground opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 focus-visible:opacity-100"
	b.Attr = map[string]string{"title": "Edit " + id}
	b.BeforeScroll = func(n *ui.Node) {
		n.S.Opacity = 0
		if n.FocusVisible || n.Hover || container.Hover {
			n.S.Opacity = 1
		}
	}
	container.Add(b)
}
func orderToggle(oldest *bool) *ui.Node {
	label := "Newest first"
	if *oldest {
		label = "Oldest first"
	}
	b := style(button("", func() { *oldest = !*oldest }), "height:26.25px;padding:0 7.5px;gap:3.75px;color:var(--muted);font-size:10px;line-height:1.3333333334")
	b.Cls = "relative inline-flex cursor-pointer items-center justify-center whitespace-nowrap rounded-[var(--control-radius)] border font-medium " + controlFocus + "gap-1 [&_svg:not([class*='size-'])]:size-3.5 border-transparent [:hover,[data-pressed]]:bg-accent h-7 shrink-0 px-2 text-[10px] text-muted-foreground"
	b.Kids = nil
	return b.Add(a.Icon("ArrowDownUp", 11.25, "size-3"), ui.Text(label))
}

func stats(add, del int) *ui.Node {
	n := asSpan(style(row(style(ui.El("span", "", ui.Text("+"), ui.Text(fmt.Sprint(add))), "color:var(--positive)"), style(ui.El("span", "", ui.Text("-"), ui.Text(fmt.Sprint(del))), "color:var(--destructive)")), "font-family:var(--mono);gap:3.75px;flex:none"))
	n.Cls = "inline-flex items-baseline gap-1 tabular-nums shrink-0 font-mono text-xs"
	n.Kids[0].Cls = "text-emerald-600 dark:text-emerald-300/90"
	n.Kids[1].Cls = "text-destructive"
	return n
}

// Base UI inserts focus guards on both sides of the trigger and popup.
func focusGuard() *ui.Node {
	return asSpan(box("position:absolute;left:0;top:0;width:1px;height:1px;pointer-events:none"))
}

const menuItem = "flex min-h-7 cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1 text-sm text-foreground outline-none data-disabled:pointer-events-none data-disabled:opacity-64 data-highlighted:bg-accent data-highlighted:text-accent-foreground data-[variant=destructive]:text-destructive-foreground [&>svg]:shrink-0 [&>svg:not([class*='size-'])]:size-4"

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
			b.Cls = menuItem
			icon := cmp.Or(map[string]string{"Refresh": "RefreshCw", "Fix findings in a chat": "Hammer", "Convert to draft": "GitPullRequestDraft", "Copy link": "Link", "Close pull request": "GitPullRequestClosed"}[text], "GitMerge")
			b.Add(a.Icon(icon, 13.125, "size-3.5"))
			if text == "Close pull request" {
				style(b, "color:var(--error-foreground)")
			}
			if strings.HasPrefix(text, "✓ ") {
				b.Cls += " bg-foreground/[0.08]"
				style(b, "background:color-mix(in oklab, var(--fg) 8%, transparent);border-radius:9.5px")
				text = strings.TrimPrefix(text, "✓ ")
			}
			if slices.Contains(v.MergeMethods, text) {
				m.Add(b.Add(class(label(strings.ToUpper(text[:1])+text[1:]), "capitalize")))
				return
			}
		}
		m.Add(b.Add(ui.Text(text)))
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
		separator := func() {
			m.Add(class(box("height:1px;margin:3.75px 7.5px;background:var(--line)"), "mx-2 my-1 h-px bg-border"))
		}
		add("Refresh", s.Refresh)
		handoff := func(kind, title, detail, icon string) {
			b := button("", func() { p.Menu = ""; s.Handoff(kind) })
			b.Kids = nil
			b.Tag = "div"
			b.Attr = map[string]string{"role": "menuitem", "tabindex": "0"}
			b.Add(asSpan(style(row(a.Icon(icon, 13.125, "size-3.5")), "align-self:flex-start;margin-top:1.875px;flex:none")), asSpan(box("display:flex;flex-direction:column;text-align:left;line-height:18.75px;min-width:0;white-space:normal", label(title), style(dim(detail), "font-size:11.25px;line-height:15px;white-space:normal"))))
			b.Cls = menuItem
			b.Kids[0].Cls = "mt-0.5 shrink-0 self-start"
			if icon == "MessageCircleQuestion" {
				b.Kids[0].Kids[0].Cls = "lucide lucide-message-circle-question-mark lucide-message-circle-question size-3.5"
			}
			b.Kids[1].Cls = "flex min-w-0 flex-col"
			b.Kids[1].Kids[1].Cls = "text-xs text-muted-foreground"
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
		list := class(box("padding:3.75px;overflow:auto;width:100%", m.Kids...), "max-h-(--available-height) w-full overflow-y-auto p-1")
		m.Kids = nil
		panel := class(box("border:1px solid var(--line);border-radius:13.5px", list), "floating rounded-lg shadow-lg outline-none min-w-72")
		m.Cls = "z-[130]"
		style(m, "padding:0;border:0;overflow:hidden;z-index:130")
		m.Add(focusGuard(), panel, focusGuard())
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
	meta := ui.El("section", "px-4 py-3")
	style(meta, "font-size:11.25px;line-height:1.3333333334")
	field := func(name, icon string) *ui.Node {
		heading := asSpan(style(row(a.Icon(icon, 13.125, "size-3.5"), ui.Text(name)), "gap:5.625px;width:90px;flex:none;color:var(--muted)"))
		value := asSpan(style(row(), "gap:5.625px"))
		heading.Cls = "flex w-24 shrink-0 items-center gap-1.5 text-muted-foreground"
		value.Cls = "flex min-w-0 flex-wrap items-center gap-1.5"
		content := class(asSpan(box("flex:1;min-width:0")), "min-w-0 flex-1 text-foreground")
		if name == "Comments" {
			value = content
		} else {
			content.Add(value)
		}
		meta.Add(class(style(row(heading, content), "padding:5.625px 0;line-height:1.3333333334"), "flex items-center gap-2 py-1.5 text-xs"))
		return value
	}
	reviewers := field("Reviewers", "Users")
	people := class(asSpan(style(row(), "gap:0")), "flex items-center -space-x-1")
	for _, r := range v.Reviewers {
		mark := class(avatar(r.Login, 15), "flex size-4 shrink-0 items-center justify-center rounded-full bg-muted text-[8px] font-medium text-muted-foreground")
		style(mark, "box-shadow:0 0 0 2px var(--bg)")
		name := style(ui.El("span", "truncate", ui.Text(r.Login)), "position:absolute;left:-1px;top:7px;width:1px;height:1px;overflow:hidden;visibility:hidden")
		person := class(asSpan(style(row(mark, name), "gap:0")), "flex min-w-0 items-center gap-0 [&>img]:ring-2 [&>img]:ring-background [&>span:first-child]:ring-2 [&>span:first-child]:ring-background [&>span:last-child]:sr-only")
		people.Add(class(asSpan(box("position:relative", person)), "relative rounded-full hover:z-10"))
	}
	reviewers.Add(people)
	if v.ViewerPermissions.RequestReviewers {
		add := style(button("", func() { s.Reviewers(); p.toggle("reviewers") }), "width:22.5px;padding:0")
		add.Kids = nil
		add.Cls = controlBase + "gap-1.5 whitespace-nowrap rounded-[var(--control-radius)] border font-medium text-sm " + controlFocus + "size-6 [&_svg:not([class*='size-'])]:size-3.5 border-transparent text-foreground [:hover,[data-pressed]]:bg-accent"
		reviewers.Add(add.Add(a.Icon("UserPlus", 13.125, "size-3.5")))
	}
	labels := field("Labels", "Tag")
	labels.Cls = "flex min-w-0 flex-wrap items-center gap-1"
	style(labels, "gap:3.75px")
	for _, l := range v.Labels {
		color := "var(--blue)"
		if l.Color != nil {
			color = "#" + strings.TrimPrefix(*l.Color, "#")
		}
		dot := asSpan(box("width:7.5px;height:7.5px;border-radius:4px;background:" + color))
		dot.Cls = "size-2 shrink-0 rounded-full bg-muted-foreground"
		chip := asSpan(style(row(dot, class(label(l.Name), "truncate")), "line-height:1.3333333334;border:1px solid color-mix(in oklab, var(--line) 70%, transparent);background:color-mix(in oklab, var(--well) 40%, transparent);border-radius:12px;padding:1.875px 7.5px 1.875px 5.625px;gap:5.625px"))
		tintPill(chip)
		labels.Add(class(chip, "inline-flex max-w-48 items-center gap-1.5 rounded-full border border-border/70 bg-muted/40 py-0.5 pr-2 pl-1.5 text-xs"))
	}
	comments := field("Comments", "MessageSquare")
	word := "comments"
	if v.Activity.CommentCount == 1 {
		word = "comment"
	}
	comments.Add(ui.Text(fmt.Sprint(v.Activity.CommentCount)), ui.Text(" "), ui.Text(word))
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
		heading.Cls = "cursor-pointer flex min-w-0 flex-1 items-center gap-1.5 px-4 py-3 text-left text-sm font-medium"
		chevron := style(a.Icon(arrow, 13.125, "size-3.5 shrink-0 text-muted-foreground transition-transform"), "color:var(--muted)")
		chevron.Cls = "lucide lucide-chevron-right size-3.5 text-muted-foreground transition-transform"
		if !p.folded[name] {
			chevron.Cls += " rotate-90"
		}
		heading.Add(label(name), chevron)
		bar := style(row(heading), "border-top:1px solid color-mix(in oklab, var(--line) 60%, transparent);padding-right:15px;gap:0")
		bar.Cls = "sticky top-0 z-10 flex w-full items-center border-t border-border/60 bg-background pr-4"
		if name == "Checks" || name == "Comments" {
			count := len(v.Checks)
			if name == "Comments" {
				count = v.Activity.CommentCount
			}
			heading.Add(style(class(dim(fmt.Sprint(count)), "text-xs tabular-nums text-muted-foreground"), "font-size:11.25px;line-height:15px;font-weight:500;font-variant-numeric:tabular-nums"))
		}
		if name == "Comments" && len(v.Comments) > 0 {
			bar.Add(orderToggle(&s.OldestComments))
		}
		group.Add(bar)
		if !p.folded[name] {
			pad := class(box("padding:0 15px 15px", content), "px-4 pb-4")
			group.Add(ui.El("div", "h-(--collapsible-panel-height) overflow-hidden transition-[height] duration-200 data-ending-style:h-0 data-starting-style:h-0", pad))
		}
	}
	text := box("flex:1;min-width:0", p.md("body", v.Body))
	description := style(row(text), "align-items:flex-start;gap:3.75px")
	text.Cls = "space-y-3 min-w-0 flex-1"
	description.Cls = "flex items-start gap-1"
	if v.CanEdit {
		p.edit(description, "body", v.Body, s.UpdateBody)
	}
	desc := ui.El("div", "group", description)
	p.reactionBar(desc, v, "", false)
	section("Description", desc)
	checks := ui.El("div", "space-y-0.5")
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
		b.Add(style(a.Icon(icon, 13.125, "size-3.5"), "color:"+color), style(label(k.Name), "flex:1;text-align:left"), dim(title))
		b.Cls = "flex min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs"
		if k.URL == nil {
			b.Cls += " cursor-default"
		}
		b.Kids[0].Cls += " shrink-0"
		switch k.Status {
		case "success":
			b.Kids[0].Cls = "lucide lucide-circle-check lucide-check-circle-2 size-3.5 shrink-0 text-emerald-600 dark:text-emerald-300/90"
		case "pending":
			b.Kids[0].Cls += " animate-spin text-amber-500"
			style(b.Kids[0], "color:#fe9a00")
		}
		b.Kids[1].Cls = "min-w-0 flex-1 truncate"
		b.Kids[2].Cls = "shrink-0 text-muted-foreground"
		krow := style(row(b), "padding-right:3.75px")
		krow.Cls = "group flex items-center gap-1 rounded-md pr-1 hover:bg-accent/60"
		if i > 0 {
			style(krow, "margin-top:1.875px")
		}
		checks.Add(krow)
	}
	section("Checks", checks)
	commentList := ui.El("div", "space-y-3")
	conversation := layout.Fragment(commentList)
	if v.HiddenComments > 0 {
		commentList.Add(button("Show earlier", func() { s.ShownComments += 30 }))
	}
	if len(v.Comments) == 0 {
		commentList.Add(dim("No comments yet."))
	}
	for i, c := range v.Comments {
		article := box("padding:11.25px;border:1px solid color-mix(in oklab, var(--line) 60%, transparent);border-radius:13.5px;background:var(--well);min-height:144.5px")
		article.Tag = "article"
		article.Cls = "group rounded-lg border border-border/60 bg-card p-3 [contain-intrinsic-block-size:120px] [content-visibility:auto]"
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
		who.Cls = "flex min-w-0 flex-1 items-center gap-2 text-xs text-muted-foreground"
		who.Kids[0].Cls = "shrink-0 rounded-full"
		who.Kids[0].Kids[0].Cls = "flex size-4 shrink-0 items-center justify-center rounded-full bg-muted text-[8px] font-medium text-muted-foreground"
		top := class(row(who), "flex items-start gap-2")
		if c.Finding != "" {
			top.Add(button("Fix", func() { s.Handoff(c.Finding) }))
		}
		article.Add(top)
		if c.Path != nil {
			article.Add(dim(*c.Path))
		}
		body := style(row(box("flex:1;min-width:0", p.md(c.ID, c.Body))), "margin-top:7.5px;align-items:flex-start;gap:3.75px")
		body.Cls = "flex items-start gap-1 mt-2"
		body.Kids[0].Cls = "space-y-3 min-w-0 flex-1"
		if c.Editable {
			p.edit(body, c.ID, c.Body, func(text string) { s.EditComment(c.ID, c.Kind, text) })
		}
		article.Add(body)
		p.reactionBar(article, v, c.ID, false)
	}
	if v.ViewerPermissions.Comment {
		input := style(view.Field(p.drafts["comment"], "Leave a comment", func(text string) { p.drafts["comment"] = text }, nil), "width:100%;min-height:65.625px;border:0")
		input.Tag = "textarea"
		send := style(button("", func() {
			if text := strings.TrimSpace(p.drafts["comment"]); text != "" {
				s.PostComment(text)
				delete(p.drafts, "comment")
			}
		}), "background:var(--primary);color:white;padding:0 7.5px;gap:3.75px;line-height:15px")
		send.Kids = nil
		send.Add(a.Icon("Send", 13.125, "size-3.5"), ui.Text("Comment"))
		send.Cls = smallControl + "border-primary bg-primary text-primary-foreground shadow-xs [:hover,[data-pressed]]:bg-primary/90"
		input.Cls = "field-sizing-content w-full rounded-[inherit] outline-none min-h-17.5 px-3 py-1.5"
		field := class(asSpan(box("display:flex;width:100%;border-radius:13.5px;border:1px solid var(--line)", input)), "relative inline-flex w-full rounded-lg border border-input bg-card text-sm text-foreground shadow-xs/5 ring-ring/24 transition-shadow has-focus-visible:border-ring has-focus-visible:ring-[3px] has-disabled:opacity-64")
		conversation.Add(class(box("margin-top:11.25px", field, class(style(row(send), "justify-content:flex-end;margin-top:7.5px"), "flex justify-end")), "mt-3 space-y-2"))
	}
	section("Comments", conversation)
}
func (p *Viewer) reactionBar(parent *ui.Node, v state.PRView, subject string, thread bool) {
	key := "reactions:" + subject
	bar := style(row(), "gap:3.75px;margin-top:7.5px")
	bar.Cls = "flex flex-wrap items-center gap-1 mt-2"
	if thread {
		bar.Cls = "flex flex-wrap items-center gap-1 mt-1.5"
		style(bar, "margin-top:5.625px")
	}
	const pill = "inline-flex h-6 shrink-0 items-center gap-1 rounded-full border "
	reactions := v.Reactions[subject]
	active := map[string]bool{}
	act := func(content string) { p.Page.React(subject, content, !active[content]); p.folded[key] = false }
	for _, r := range reactions {
		active[r.Content] = r.ViewerHasReacted
		b := style(button("", func() { act(r.Content) }), "padding:0 7.5px;border:1px solid color-mix(in oklab, var(--line) 70%, transparent);gap:3.75px;font-weight:400;line-height:15px;color:var(--muted);background:color-mix(in oklab, var(--well) 40%, transparent)")
		b.Cls = pill + "px-2 text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring hover:border-primary/60 "
		if !r.ViewerHasReacted {
			b.Cls += "border-border/70 bg-muted/40 text-muted-foreground"
		}
		if r.ViewerHasReacted {
			style(b, "color:var(--primary);border-color:var(--primary)")
		}
		b.Attr = map[string]string{"title": r.Tooltip}
		b.Kids = nil
		b.Add(label(r.Emoji), style(class(label(fmt.Sprint(r.Count)), "tabular-nums"), "font-variant-numeric:tabular-nums"))
		if !r.ViewerHasReacted {
			tintPill(b)
		}
		bar.Add(b)
	}
	if v.ViewerPermissions.Comment {
		b := style(button("", func() { p.folded[key] = !p.folded[key] }), "width:26.375px;padding:0;border:1px solid color-mix(in oklab, var(--line) 70%, transparent);color:var(--muted)")
		b.Kids = nil
		b.Cls = pill + "text-xs outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring border-border/70 px-1.5 text-muted-foreground hover:border-primary/60 hover:text-foreground"
		if len(reactions) == 0 {
			b.Cls += " opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 focus-visible:opacity-100"
			b.BeforeScroll = func(n *ui.Node) {
				n.S.Opacity = 0
				if parent.Hover || n.FocusVisible {
					n.S.Opacity = 1
				}
			}
		}
		bar.Add(b.Add(class(a.Icon("SmilePlus", 13.125, ""), "lucide lucide-face-slightly-smiling-plus lucide-smile-plus size-3.5")))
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

// The event's content-visibility boundary snaps its paint origin first.
// Keep the logical SVG bounds unchanged for layout and hit testing.
func eventIcon(name, classes string) *ui.Node {
	icon := a.Icon(name, 13.125, classes)
	icon.BeforeScroll = func(n *ui.Node) {
		if n.H <= 0 {
			return
		}
		svg := n.Content.(*paint.SVG)
		item := n.Parent
		for item != nil && !strings.HasPrefix(item.Key, "group:") {
			item = item.Parent
		}
		if item == nil {
			return
		}
		dy := math.Round(item.Y) + math.Round(n.Y-item.Y) - math.Round(n.Y)
		svg.ViewBox[1] = -dy * svg.ViewBox[3] / n.H
	}
	return icon
}

func (p *Viewer) timeline(n *ui.Node, v state.PRView) {
	list := box("position:relative;max-width:720px;margin:0 auto;font-size:11.25px;line-height:1.3333333334")
	style(n, "padding:18.75px 15px")
	n.Add(class(list, "relative mx-auto max-w-3xl"))
	if len(v.Rows) > 1 {
		list.Add(asSpan(box("position:absolute;left:15px;top:3.75px;bottom:18.75px;width:1px;background:color-mix(in oklab, var(--line) 45%, transparent)")))
		list.Kids[0].Cls = "absolute top-1 bottom-5 left-[15px] w-px bg-border/45"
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
		item.Cls = "relative mb-5 pl-12 [contain-intrinsic-block-size:48px] [content-visibility:auto]"
		item.Key = key
		list.Add(item)
		glyph := style(avatar(actor(e.Actor), 26.25), "font-size:9px;line-height:1.5")
		glyph.Cls = "flex shrink-0 items-center justify-center rounded-full font-medium text-muted-foreground size-7 bg-muted text-[9px] transition-opacity"
		body := style(row(), "height:45px;width:100%;cursor:pointer")
		mark := asSpan(style(row(glyph), "position:absolute;left:0;top:7.5px;width:30px;height:30px;justify-content:center;background:var(--bg)"))
		mark.Cls = "absolute top-1/2 left-0 z-10 flex size-8 -translate-y-1/2 items-center justify-center bg-background"
		style(mark, "z-index:0;transform:none")
		item.Add(mark)
		if g.Kind == "comments" {
			item.Add(box("", body))
		} else {
			item.Add(body)
		}
		style(body, "gap:9.375px")
		title, meta := e.Title, p.age(e.At)
		var authors int
		switch {
		case g.Kind == "comments":
			seen := map[string]bool{}
			for _, x := range g.Events {
				if x.Actor != nil {
					seen[actor(x.Actor)] = true
				}
			}
			authors = len(seen)
			body.Tag = "button"
			mark.Cls = "absolute left-0 z-10 flex size-8 -translate-y-1/2 items-center justify-center bg-background top-6"
			body.Cls = "cursor-pointer flex w-full min-w-0 items-center gap-3 py-2 text-left transition-opacity hover:opacity-100"
			style(body, "gap:11.25px;padding:7.5px 0")
			if !p.folded[key] {
				glyph.Cls += " opacity-45 grayscale"
				body.Cls += " text-muted-foreground opacity-55"
				style(glyph, "opacity:0.45")
				glyph.BeforeScroll = func(n *ui.Node) {
					col := n.S.Color
					gray := .2126*col.R + .7152*col.G + .0722*col.B
					col.R, col.G, col.B = gray, gray, gray
					n.S.Color = col
					n.Kids[0].S.Color = col
				}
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
			item.Cls = "group block w-full rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-ring " + item.Cls
			body.Cls = "flex min-w-0 items-center gap-2.5 py-1.5"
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
			mark.Add(asSpan(style(row(eventIcon("GitPullRequest", "size-3.5")), "width:26.25px;height:26.25px;justify-content:center;color:var(--muted);background:var(--bg)")))
			mark.Kids[0].Cls = "flex size-7 items-center justify-center bg-background text-muted-foreground"
			body.Cls = "py-1.5 text-xs"
			style(mark, "top:50%;transform:translateY(-50%)")
			style(body, "display:block;height:auto;padding:5.625px 0;line-height:1.3333333334")
			body.Add(style(row(label(actor(e.Actor)), label("Pull request opened")), "gap:5.625px;font-weight:600"), box("margin-top:1.875px;font-size:11px;color:var(--muted)", ui.Text(meta)))
			body.Kids[0].Cls = "flex flex-wrap items-center gap-1.5 font-semibold text-foreground"
			body.Kids[1].Cls = "mt-0.5 text-[11px] text-muted-foreground"
		case e.Kind == "commit":
			detail := style(row(ui.El("code", "font-mono", ui.Text(strings.TrimPrefix(e.Title, "Commit "))), label(p.age(e.At))), "font-size:10px;line-height:15px;color:var(--muted);margin-top:3.75px")
			body.Add(box("flex:1;min-width:0", box("font-weight:600;white-space:nowrap;overflow:hidden", ui.Text(title)), detail))
			body.Kids[0].Cls = "min-w-0 flex-1"
			body.Kids[0].Kids[0].Cls = "truncate text-xs font-semibold text-foreground transition-colors group-hover:text-primary"
			style(body.Kids[0].Kids[0], "line-height:1.3333333334")
			detail.Cls = "mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] text-muted-foreground"
			if e.Additions != nil && e.Deletions != nil {
				body.Add(class(style(stats(*e.Additions, *e.Deletions), "font-size:10px;line-height:15px"), "inline-flex items-baseline gap-1 tabular-nums ml-auto shrink-0 font-mono text-[10px]"))
			}
		default:
			body.Add(asSpan(box("display:block;flex:1;text-align:left", style(label(title), "display:block;font-weight:600"), style(dim(meta), "display:block;font-size:10px;line-height:1.5"))))
			if g.Kind == "comments" {
				group := body.Kids[0]
				group.Cls = "min-w-0 flex-1"
				count := func(n int, noun string) *ui.Node {
					if n != 1 {
						noun += "s"
					}
					return ui.El("span", "", ui.Text(fmt.Sprint(n)), ui.Text(" "), ui.Text(noun))
				}
				group.Kids = nil
				group.Add(style(class(count(len(g.Events), "comment"), "block text-xs font-semibold"), "display:block;font-weight:600;line-height:1.3333333334"),
					style(class(count(authors, "author").Add(ui.Text(" ·"), ui.Text(" "), ui.Text(meta)), "block truncate text-[10px] text-muted-foreground"), "display:block;color:var(--muted);font-size:10px;line-height:1.5"))
				arrow := "ChevronDown"
				if p.folded[key] {
					arrow = "ChevronUp"
				}
				body.Add(style(eventIcon(arrow, "size-3.5 shrink-0 text-muted-foreground transition-transform"), "color:var(--muted)"))
			}
		}
	}
}

// Chromium clips the translucent pill once, after compositing the fill and border.
type pillPaint struct{ bg, stroke gfx.Color }

func tintPill(n *ui.Node) {
	t := new(pillPaint)
	n.Content = t
	n.BeforeScroll = func(n *ui.Node) {
		if n.S.BorderColor.A > 0 {
			t.bg = gfx.Color(n.S.Background.Float32())
			t.stroke = gfx.Color(n.S.BorderColor.Float32())
			n.S.Background.A = 0
			n.S.BorderColor.A = 0
		}
	}
}
func (t *pillPaint) Paint(c paint.Canvas, n *ui.Node) {
	x, y, w, h := paint.SnapRect(n.X, n.Y, n.W, n.H)
	r := gfx.Rect{float32(x), float32(y), float32(w), float32(h)}
	rad := gfx.Uniform(float32(min(w, h) / 2))
	z := layout.Zoom
	inner := gfx.Rect{float32(x + z), float32(y + z), float32(w - 2*z), float32(h - 2*z)}
	c.ClipRRect(r, rad, true, false)
	c.SaveLayerAlpha(1)
	c.FillRRect(r, gfx.Radii{}, t.bg, false)
	c.FillDRRect(r, gfx.Radii{}, inner, gfx.Uniform(float32(min(w, h)/2-z)), t.stroke, true)
	c.Restore()
}

// PR prose uses Chromium's outside disc marker at the smaller text-sm size.
type disc struct{}

func (disc) Paint(c paint.Canvas, n *ui.Node) {
	a, d := n.S.FontMetrics()
	h := layout.LU(n.S.FontSize * layout.Zoom * n.S.LineHeight)
	radius := math.Floor(a / 6)
	x := math.Round(n.X - n.S.FontSize*layout.Zoom*.7)
	y := math.Round(n.Y) + math.Floor((h-a-d)/2) + math.Round(a*2/3)
	col := gfx.Color(n.S.Color.Float32())
	c.Oval(float32(x), float32(y), float32(radius), float32(radius), &col, nil)
}
