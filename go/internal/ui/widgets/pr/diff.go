//go:build darwin && skia

package pr

import (
	"cmp"
	"fmt"
	api "github.com/backyardbit/claudesaurus/go/internal/pr"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/pr/view"
	a "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
	"strconv"
)

type fileView struct {
	source                        string
	dark                          bool
	spans                         map[int][]ink
	loaded, loading, split, dirty bool
	problem                       string
	reveal                        map[int]int
	first                         *state.DiffRow
	model                         Model
	scroll                        int
	anchor                        state.LineRange
}

func (p *Viewer) diff(n *ui.Node, v state.PRView) {
	s := p.Page

	fold := "Collapse all"
	if v.AllFolded {
		fold = "Expand all"
	}
	control := func(title, icon string, fn func()) *ui.Node {
		b := style(button("", fn), "width:26.25px;height:26.25px;padding:0")
		b.Attr = map[string]string{"title": title}
		return b.Add(a.Icon(icon, 13, ""))
	}
	added, removed := 0, 0
	for _, f := range v.Files {
		added += f.Added
		removed += f.Removed
	}
	mode := func(id, icon string) *ui.Node {
		b := control(id, icon, func() { s.Mode = id })
		if id == v.Mode {
			style(b, "background:var(--hover)")
		}
		return b
	}
	commit := style(button(cmp.Or(v.Commit, "All commits"), func() { p.toggle("commits") }), "background:var(--hover);max-width:240px;overflow:hidden").Add(a.Icon("ChevronDown", 12, ""))
	controls := style(row(commit, dim(fmt.Sprintf("%d files", len(v.Files))), fill(), stats(added, removed), control(fold, "ChevronsUpDown", s.ToggleFiles), mode("stacked", "Rows2"), mode("split", "Columns2")), "height:37.5px;padding:0 15px;gap:3.75px;font-size:11.25px;border-bottom:1px solid color-mix(in oklab, var(--fg) 10%, var(--bg))")
	n.Add(controls)
	review := style(button("Review", func() { s.ReviewOpen = !s.ReviewOpen }), "position:absolute;bottom:71px;right:15px;background:var(--well);border:1px solid var(--line);height:26.25px;z-index:5").Add(a.Icon("MessageSquare", 13, ""))
	n.Add(review)
	if v.ReviewOpen {
		n.Add(view.Field(s.ReviewSummary, "Review summary", func(t string) { s.ReviewSummary = t }, nil))
		choices := row()
		n.Add(choices)
		for _, x := range v.Verdicts {
			b := button(x.Label, func() {
				if !x.Disabled {
					s.SubmitReview(x.Verdict)
				}
			})
			if x.Disabled {
				b.Attr = map[string]string{"disabled": ""}
			}
			choices.Add(b)
		}
	}
	if v.DiffLoad.Problem != "" {
		n.Add(dim(v.DiffLoad.Problem))
	}
	for _, f := range v.Files {
		section := box("")
		section.Key = f.Key
		n.Add(section)
		arrow := "ChevronDown"
		if f.Folded {
			arrow = "ChevronRight"
		}
		h := style(button("", func() { s.ToggleFile(f.Key) }), "height:32px;width:100%;justify-content:flex-start;font-family:var(--sans);border-radius:0;gap:10px;padding:0 18px 0 11px")
		section.Add(h.Add(a.Icon(arrow, 13, ""), style(a.Icon("File", 14, ""), "color:var(--blue)"), label(f.Name), fill(), stats(f.Added, f.Removed)))
		if f.Folded || len(f.Rows) == 0 {
			if cached := p.files[f.Key]; cached != nil {
				cached.scroll = 0
			}
			continue
		}
		x := p.files[f.Key]
		if x == nil || x.first != &f.Rows[0] {
			x = &fileView{first: &f.Rows[0], dirty: true, reveal: map[int]int{}}
			p.files[f.Key] = x
		}
		if x.dirty || x.split != (s.Mode == "split") {
			x.split = s.Mode == "split"
			x.model = Build(f, x.split, x.source, x.reveal)
			x.dirty = false
			x.spans = nil
		}
		if x.dark != p.Dark || x.spans == nil {
			x.dark = p.Dark
			x.spans = map[int][]ink{}
		}
		section.Add(p.window(x, v))
		if !x.loaded && f.Kind != "new" && f.Kind != "deleted" {
			last := 1
			for j := len(f.Rows) - 1; j >= 0; j-- {
				if f.Rows[j].NewLine > 0 {
					last = f.Rows[j].NewLine + 1
					break
				}
			}
			section.Add(style(button("More unchanged context may be available", func() { p.expand(x, last) }), "width:100%;color:var(--muted)"))
		}
		if x.problem != "" {
			section.Add(dim(x.problem))
		}
		if v.Selection != nil && v.Selection.FileKey == f.Key {
			sel := v.Selection.Range
			id := "line:" + f.Key
			section.Add(row(dim(fmt.Sprintf("Lines %d–%d", sel.Start, sel.End)), button("Cancel", func() { s.Selection = nil }), button("Ask in chat", func() { s.AskLines(x.model.File, sel, p.drafts[id]); s.Selection = nil })), p.editor(id, "Write a review comment", "Add comment", func(body string) {
				if s.AddComment(x.model.File, sel, body) {
					s.Selection = nil
				}
			}))
		}
		for _, d := range f.Pending {
			section.Add(row(label(d.Body), button("Remove", func() { s.RemoveComment(d.ID) })))
		}
		for _, th := range f.Threads {
			p.thread(section, th)
		}
	}
	for _, th := range v.Orphans {
		p.thread(n, th)
	}
	for _, o := range v.Omitted {
		n.Add(row(label(o.Path), stats(o.Additions, o.Deletions)))
	}
	for _, raw := range v.Raw {
		n.Add(ui.El("pre", "", ui.Text(raw)))
	}
	if v.MoreDiff {
		n.Add(button("Load more", s.MoreDiff))
	}
}
func (p *Viewer) thread(n *ui.Node, th api.ReviewThread) {
	g := box("padding:10px;border:1px solid var(--line)")
	n.Add(g)
	location := th.Path
	if th.Line != nil {
		location += fmt.Sprintf(":%d", *th.Line)
	}
	g.Add(dim(location))
	for _, c := range th.Comments {
		g.Add(row(label(actor(c.Author)), dim(p.age(c.CreatedAt))), p.md(c.ID, c.Body))
	}
	if p.Page.Detail.ViewerPermissions.Resolve {
		title := "Resolve"
		if th.IsResolved {
			title = "Unresolve"
		}
		g.Add(button(title, func() { p.Page.Resolve(th.ID, !th.IsResolved) }))
	}
	if p.Page.Detail.ViewerPermissions.Comment {
		g.Add(p.editor(th.ID, "Reply", "Reply", func(s string) { p.Page.Reply(th.ID, s) }))
	}
}
func (p *Viewer) expand(x *fileView, start int) {
	if x.loading {
		return
	}
	if x.loaded {
		x.reveal[start] = 20
		x.dirty = true
		return
	}
	x.loading = true
	p.Page.FileContents(x.model.File, func(data api.FileContents, err error) {
		x.loading = false
		if err != nil {
			x.problem = err.Error()
			return
		}
		x.loaded = true
		x.problem = ""
		x.source = data.NewContents
		p.expand(x, start)
	})
}

const lineHeight = 20

func px(n int) string { return strconv.Itoa(n) + "px" }
func (p *Viewer) window(x *fileView, v state.PRView) *ui.Node {
	m := x.model
	height := min(520, len(m.Rows)*lineHeight)
	n := box("height:" + px(height) + ";overflow:auto;font-size:12px;font-family:var(--mono);line-height:20px")
	n.Handler = func(e *ui.Event) {
		if e.Type == "scroll" {
			x.scroll = int(e.Current.ScrollY / layout.Zoom)
		}
	}
	lo, hi := m.Window(x.scroll, height, lineHeight)
	n.Add(box("height:" + px(lo*lineHeight)))
	for i := lo; i < hi; i++ {
		r := m.Rows[i]
		var k *ui.Node
		if r.Hidden > 0 {
			start := 1
			for j := i - 1; j >= 0; j-- {
				if index := m.Rows[j].Right; index >= 0 {
					start = m.File.Rows[index].NewLine + 1
					break
				}
			}
			k = style(button(fmt.Sprintf("↕  %d unchanged lines", r.Hidden), func() { p.expand(x, start) }), "height:20px;width:100%;background:var(--well);border-radius:0")
		} else if x.split {
			k = style(row(p.cell(x, r.Left, "left", v), p.cell(x, r.Right, "right", v)), "gap:0;height:20px")
		} else if r.Right >= 0 {
			k = p.cell(x, r.Right, "right", v)
		} else {
			k = p.cell(x, r.Left, "left", v)
		}
		k.Key = strconv.Itoa(i)
		n.Add(k)
	}
	n.Add(box("height:" + px((len(m.Rows)-hi)*lineHeight)))
	return n
}
func number(i int) string {
	if i == 0 {
		return ""
	}
	return strconv.Itoa(i)
}
func (p *Viewer) cell(x *fileView, index int, side string, v state.PRView) *ui.Node {
	k := style(row(), "height:20px;flex:1;gap:0;white-space:pre;min-width:0")
	if index < 0 {
		return k
	}
	f := x.model.File
	r := f.Rows[index]
	num := r.NewLine
	if side == "left" {
		num = r.OldLine
	}
	bg, sign := "transparent", " "
	switch r.Kind {
	case "remove":
		bg = "color-mix(in oklab, var(--red) 5%, var(--bg))"
		if !p.Dark {
			bg = "#f9eded"
		}
		sign = "-"
	case "add":
		bg = "color-mix(in oklab, var(--green) 5%, var(--bg))"
		if !p.Dark {
			bg = "#ecf3ee"
		}
		sign = "+"
	}
	if v.Selection != nil && v.Selection.FileKey == f.Key {
		sel := v.Selection.Range
		if num >= min(sel.Start, sel.End) && num <= max(sel.Start, sel.End) && (sel.Side != sel.EndSide || sel.Side == side) {
			bg = "color-mix(in oklab, var(--blue) 20%, var(--bg))"
		}
	}
	style(k, "background:"+bg)
	gutter := func(i int, which string) *ui.Node {
		b := style(button(number(i), nil), "width:36px;height:20px;padding:0 5px;justify-content:flex-end;color:var(--muted);font-family:var(--mono)")
		b.Handler = func(e *ui.Event) {
			if !v.CanCommentOnLines || i == 0 {
				return
			}
			if m, ok := e.Input.(term.MouseEvent); ok {
				if m.Button != term.ButtonLeft || m.Kind == term.MouseUp {
					return
				}
				if m.Kind == term.MouseDown && !m.Mods.Shift {
					x.anchor = state.LineRange{Start: i, Side: which}
				}
			} else if e.Type == "click" {
				x.anchor = state.LineRange{Start: i, Side: which}
			} else {
				return
			}
			if x.anchor.Start == 0 {
				return
			}
			x.anchor.End, x.anchor.EndSide = i, which
			p.Page.BeginComment(f, x.anchor)
			e.PreventDefault = true
		}
		return b
	}
	if !x.split && r.Kind == "remove" || x.split && side == "left" {
		k.Add(gutter(r.OldLine, "left"))
	}
	if !x.split && r.Kind != "remove" || x.split && side == "right" {
		k.Add(gutter(r.NewLine, "right"))
	}
	if sign != " " {
		color := "var(--red)"
		if sign == "+" {
			color = "var(--green)"
		}
		style(k, "border-left:4px solid "+color)
	}
	k.Add(box("width:9px;flex:none"))
	code := box("white-space:pre;overflow:visible;font-size:13px")
	spans, ok := x.spans[index]
	if !ok {
		if len(x.spans) > 256 {
			clear(x.spans)
		}
		spans = highlight(f.Name, r.Text, p.Dark)
		x.spans[index] = spans
	}
	var changed []bool
	if other, ok := x.model.partners[index]; ok {
		changed = changes(r.Text, f.Rows[other].Text)
	}
	tint := "#cce7db"
	if sign == "-" {
		tint = "#f4d0d2"
	}
	if p.Dark {
		tint = "color-mix(in oklab, var(--green) 24%, var(--bg))"
		if sign == "-" {
			tint = "color-mix(in oklab, var(--red) 24%, var(--bg))"
		}
	}
	offset := 0
	for _, t := range spans {
		for start := 0; start < len(t.Text); {
			end := len(t.Text)
			css := "color:" + t.Color
			if changed != nil {
				if changed[offset+start] {
					css += ";background:" + tint
				}
				end = start + 1
				for end < len(t.Text) && changed[offset+end] == changed[offset+start] {
					end++
				}
			}
			code.Add(style(label(t.Text[start:end]), css))
			start = end
		}
		offset += len(t.Text)
	}
	return k.Add(code)
}
