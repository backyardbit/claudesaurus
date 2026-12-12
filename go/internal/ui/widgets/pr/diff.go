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
	"strconv"
	"strings"
)

type fileView struct {
	source                        string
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
	mode := "Split"
	if v.Mode == "split" {
		mode = "Stacked"
	}
	fold := "Collapse all"
	if v.AllFolded {
		fold = "Expand all"
	}
	controls := style(row(button(cmp.Or(v.Commit, "All commits"), func() { p.toggle("commits") }), fill(), button(fold, s.ToggleFiles), button(mode, func() { s.Mode = strings.ToLower(mode) }), button("Review", func() { s.ReviewOpen = !s.ReviewOpen })), "height:37.5px;padding:0 8px")
	n.Add(controls)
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
		section := box("border-bottom:1px solid var(--line)")
		section.Key = f.Key
		n.Add(section)
		arrow := "⌄"
		if f.Folded {
			arrow = "›"
		}
		h := style(button(arrow+"  "+f.Name, func() { s.ToggleFile(f.Key) }), "height:31px;width:100%;justify-content:flex-start;font-family:var(--mono);background:var(--well);border-radius:0")
		section.Add(h.Add(fill(), stats(f.Added, f.Removed)))
		if f.Folded || len(f.Rows) == 0 {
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
		}
		section.Add(p.window(x, v))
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
		bg = "color-mix(in oklab, var(--red) 13%, var(--bg))"
		sign = "-"
	case "add":
		bg = "color-mix(in oklab, var(--green) 13%, var(--bg))"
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
	if !x.split || side == "left" {
		k.Add(gutter(r.OldLine, "left"))
	}
	if !x.split || side == "right" {
		k.Add(gutter(r.NewLine, "right"))
	}
	k.Add(dim(sign + " "))
	code := box("white-space:pre;overflow:visible")
	for _, t := range tokens(f.Name, r.Text) {
		color := ""
		for _, scope := range t.Scopes {
			if pair, ok := pierre[strings.Split(scope, ".")[0]]; ok {
				color = pair[0]
				if p.Dark {
					color = pair[1]
				}
			}
		}
		if color == "" {
			code.Add(ui.Text(t.Text))
		} else {
			code.Add(style(label(t.Text), "color:"+color))
		}
	}
	return k.Add(code)
}

// Pierre light and dark tokenColors for the closest highlight.js scopes.
var pierre = map[string][2]string{
	"keyword": {"#d32a61", "#ff678d"}, "string": {"#199f43", "#5ecc71"}, "comment": {"#737373", "#737373"}, "number": {"#1ca1c7", "#68cdf2"}, "literal": {"#1ca1c7", "#68cdf2"}, "variable": {"#d47628", "#ffa359"}, "title": {"#693acf", "#9d6afb"}, "type": {"#a631be", "#d568ea"}, "params": {"#636363", "#a3a3a3"}, "built_in": {"#693acf", "#9d6afb"}}
