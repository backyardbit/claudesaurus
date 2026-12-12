//go:build darwin && skia

package pr

import (
	"strconv"
	"strings"

	api "github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	a "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
)

const ghost = smallControl + "border-transparent text-foreground [:hover,[data-pressed]]:bg-accent"

func (p *Viewer) thread(n *ui.Node, th api.ReviewThread, v state.PRView) {
	key := "thread:" + th.ID
	reply := "reply:" + th.ID
	g := class(box("margin:7.5px 11.25px;padding:11.25px;border:1px solid color-mix(in oklab,var(--line) 70%,transparent);border-radius:17.5px;background:var(--bg);font-size:13.125px;line-height:18.75px"), "mx-3 my-2 rounded-xl border border-border/70 bg-background p-3 text-sm shadow-sm")
	g.Key = key
	n.Add(class(box("padding:3.75px 0;font-family:var(--font-sans);color:var(--fg)", g), "py-1 font-sans text-foreground"))
	status, resolve := "Open", "Resolve"
	icon := a.Icon("Circle", 13.125, "size-3.5")
	if th.IsResolved {
		status, resolve = "Resolved", "Unresolve"
		icon = style(a.Icon("CheckCircle2", 13.125, "size-3.5"), "color:var(--positive)")
	}
	noun := "comments"
	if len(th.Comments) == 1 {
		noun = "comment"
	}
	collapsed, known := p.folded[key]
	if !known {
		collapsed = th.IsResolved
	}
	expanded := !collapsed
	toggle := style(button("", func() { p.folded[key] = expanded }), "height:auto;display:block;padding:0;font-weight:400;line-height:15px;color:var(--muted)")
	toggle.Kids = nil
	toggle.Attr = map[string]string{"aria-expanded": strconv.FormatBool(expanded), "title": th.Path}
	toggle.Cls = "hover:text-foreground"
	toggle.Add(ui.Text(status), ui.Text(" · "), ui.Text(strconv.Itoa(len(th.Comments))), ui.Text(" "), ui.Text(noun))
	header := func(kids ...*ui.Node) *ui.Node {
		return class(style(row(kids...), "font-size:11.25px;line-height:15px;color:var(--muted)"), "flex items-center gap-2 text-xs text-muted-foreground")
	}
	top := header(icon, toggle)
	if th.IsOutdated {
		top.Add(label("outdated"))
	}
	fix := style(button("", func() { p.Page.Handoff("finding:" + key) }), "margin-left:auto;color:var(--fg)")
	fix.Kids = nil
	fix.Cls = ghost + " ml-auto"
	action := "Fix in a chat"
	if p.Page.OpenedFromChat {
		action = "Fix in this chat"
	}
	top.Add(fix.Add(a.Icon("Hammer", 11.25, "size-3"), ui.Text(action)))
	if v.ViewerPermissions.Resolve {
		top.Add(class(style(button(resolve, func() { p.Page.Resolve(th.ID, !th.IsResolved) }), "color:var(--fg)"), ghost))
	}
	g.Add(top)
	if !expanded {
		return
	}
	comments := class(box("margin-top:7.5px"), "mt-2 space-y-3")
	g.Add(comments)
	for i, c := range th.Comments {
		name := actor(c.Author)
		mark := class(avatar(name, 15), "flex size-4 shrink-0 items-center justify-center rounded-full bg-muted text-[8px] font-medium text-muted-foreground")
		author := class(asSpan(style(row(mark, class(label(name), "truncate")), "gap:5.625px;color:var(--fg)")), "flex min-w-0 items-center gap-1.5 text-foreground")
		body := class(style(row(class(box("flex:1;min-width:0", p.md(c.ID, c.Body)), "space-y-3 min-w-0 flex-1 text-sm")), "margin-top:3.75px;align-items:flex-start;gap:3.75px"), "mt-1 flex items-start gap-1")
		if state.CanEditComment(p.Page.Detail, api.Comment{ThreadComment: c, Kind: "review-comment"}) {
			p.edit(body, c.ID, c.Body, func(text string) { p.Page.EditComment(c.ID, "review-comment", text) })
		}
		article := ui.El("article", "group min-w-0", header(author, label(p.age(c.CreatedAt))), body)
		if i > 0 {
			style(article, "margin-top:11.25px")
		}
		p.reactionBar(article, v, c.ID, true)
		comments.Add(article)
	}
	if !v.ViewerPermissions.Comment {
		return
	}
	if p.folded[reply] {
		editor := p.editor(reply, "Reply", "Reply", func(text string) { p.Page.Reply(th.ID, text); delete(p.folded, reply) })
		editor.Add(button("Cancel", func() { delete(p.folded, reply) }))
		g.Add(editor)
	} else {
		g.Add(class(style(button("Reply", func() { p.folded[reply] = true }), "margin-top:7.5px;padding:0 3.75px"), strings.Replace(ghost, "px-2 ", "", 1)+" mt-2 px-1"))
	}
}
