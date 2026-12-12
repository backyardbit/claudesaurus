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
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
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
	offsets                       []int
	columns                       int
	digits                        int
}

func (p *Viewer) diff(n *ui.Node, v state.PRView) {
	s := p.Page

	const iconControl = controlBase + "gap-1.5 whitespace-nowrap rounded-[var(--control-radius)] border font-medium text-sm " + controlFocus + "[&_svg:not([class*='size-'])]:size-4 size-7 border-transparent "
	const selectedControl = iconControl + "[:hover,[data-pressed]]:bg-accent bg-accent text-accent-foreground"
	foldIcon := "ChevronsDownUp"
	fold := "Collapse all"
	if v.AllFolded {
		fold = "Expand all"
		foldIcon = "ChevronsUpDown"
	}
	control := func(title, icon string, fn func()) *ui.Node {
		b := style(button("", fn), "width:26.25px;height:26.25px;padding:0;border-radius:999px")
		b.Attr = map[string]string{"title": title}
		b.Kids = nil
		b.Cls = iconControl + "text-foreground [:hover,[data-pressed]]:bg-accent"
		glyph := a.Icon(icon, 13.125, "size-3.5")
		switch icon {
		case "Rows3":
			glyph.Cls = "lucide lucide-rows-3 lucide-panels-top-bottom size-3.5"
		case "Columns2":
			glyph.Cls = "lucide lucide-columns-2 lucide-columns size-3.5"
		case "WrapText":
			glyph.Cls = "lucide lucide-text-wrap lucide-wrap-text size-3.5"
		}
		return b.Add(glyph)
	}
	added, removed := 0, 0
	for _, f := range v.Files {
		added += f.Added
		removed += f.Removed
	}
	mode := func(id, icon string) *ui.Node {
		b := control(id, icon, func() { s.Mode = id })
		if id == v.Mode {
			b.Cls = selectedControl
			style(b, "background:var(--hover)")
		}
		return b
	}
	commit := style(button("", func() { p.toggle("commits") }), "background:var(--hover);max-width:240px;overflow:hidden;gap:3.75px;padding:0 7.5px;font-weight:500;border-radius:11.5px")
	commit.Kids = nil
	commit.Cls = "inline-flex h-6 max-w-64 items-center gap-1 rounded-md bg-accent px-2 text-xs font-medium text-accent-foreground outline-none hover:bg-accent/80 focus-visible:ring-2 focus-visible:ring-ring"
	style(commit, "line-height:15px")
	commit.Add(class(label(cmp.Or(v.Commit, "All commits")), "truncate"), style(a.Icon("ChevronDown", 13.125, "size-3.5 shrink-0 opacity-70"), "opacity:0.7"))
	fileWord := "files"
	if len(v.Files) == 1 {
		fileWord = "file"
	}
	count := style(ui.El("span", "", ui.Text(fmt.Sprint(len(v.Files))), ui.Text(" "), ui.Text(fileWord)), "color:var(--muted);font-variant-numeric:tabular-nums;white-space:nowrap")
	filter := style(row(commit, asSpan(row(count))), "flex:1;gap:11.25px")
	wrap := control("Wrap lines", "WrapText", func() { s.Wrap = !s.Wrap })
	if v.Wrap {
		wrap.Cls = selectedControl
		style(wrap, "background:var(--hover)")
	}
	totals := style(stats(added, removed), "font-family:var(--font-sans);font-variant-numeric:tabular-nums;margin-right:3.75px")
	buttons := style(row(totals, control(fold, foldIcon, s.ToggleFiles), mode("stacked", "Rows3"), mode("split", "Columns2"), wrap), "gap:3.75px;flex:none")
	controls := style(row(filter, buttons), "height:37.5px;padding:0 15px;font-size:11.25px;line-height:15px;border-bottom:1px solid color-mix(in oklab, var(--line) 60%, transparent)")
	count.Cls = "shrink-0 tabular-nums"
	filter.Cls = "flex min-w-0 flex-1 items-center gap-3"
	filter.Kids[1].Cls = "flex min-w-0 items-center gap-1.5"
	totals.Cls = "inline-flex items-baseline gap-1 tabular-nums mr-1"
	buttons.Cls = "flex shrink-0 items-center gap-1"
	controls.Cls = "flex h-10 min-h-10 shrink-0 items-center justify-between gap-2 border-b border-border/60 bg-background px-4 text-xs text-muted-foreground"
	style(controls, "color:var(--fg)")
	n.Add(controls)
	review := style(button("", func() { s.ReviewOpen = !s.ReviewOpen }), "position:absolute;bottom:11.25px;right:15px;background:var(--well);border:1px solid var(--line);height:26.25px;gap:3.75px;padding:0 7.5px;pointer-events:auto;line-height:15px;border-radius:999px;overflow:hidden;box-shadow:0 10px 15px -3px #0000001a, 0 4px 6px -4px #0000001a")

	review.Kids = nil
	review.Cls = "inline-flex shrink-0 cursor-pointer items-center justify-center whitespace-nowrap border font-medium " + controlFocus + "h-7 gap-1 px-2 text-xs [&_svg:not([class*='size-'])]:size-3.5 floating text-foreground [:hover,[data-pressed]]:bg-accent pointer-events-auto absolute right-4 bottom-3 rounded-full shadow-lg"
	review.Add(a.Icon("MessageSquare", 13.125, "size-3.5"), ui.Text("Review"))
	overlay := box("position:absolute;inset:0;overflow:hidden;z-index:5;pointer-events:none", review)
	overlay.Content = paint.Layer(func(*ui.Node) bool { return !v.AllFolded })
	overlay.Cls = "pointer-events-none absolute inset-x-0 bottom-0 z-10"
	surface := box("height:calc(100% - 37.5px);overflow:auto;scrollbar-width:none;padding-right:10px")
	surface.Cls = "diff-render-surface [--code-background:var(--background)] outline-none h-full overflow-auto [scrollbar-gutter:stable]"
	n.Add(class(box("height:calc(100% - 37.5px);position:relative", style(surface, "height:100%"), overlay), "relative min-h-0 flex-1"))
	n = box("")
	// The scroll surface has a leading spacer and the mounted file hosts.
	surface.Add(box("", box("height:0"), n))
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
		section := box("display:block;font-family:var(--font-sans);color:var(--fg)")
		section.Tag = "diffs-container"
		style(section, "position:relative")
		section.Key = f.Key
		n.Add(section)
		arrow := "ChevronDown"
		if f.Folded {
			arrow = "ChevronRight"
		}
		h := style(row(), "height:32px;width:100%;gap:8px;padding:0 12px 0 8px;cursor:pointer;font-weight:400")
		h.Attr = map[string]string{"data-diffs-header": ""}
		h.BeforeScroll = func(n *ui.Node) {
			if n.Hover {
				n.S.Shadows = []layout.Shadow{{Inset: true, X: 3, Color: css.Color(n.Vars["--fg"]).WithAlpha(.24)}}
			} else {
				n.S.Shadows = nil
			}
		}
		h.Handler = func(ev *ui.Event) {
			if ev.Type == "click" {
				s.ToggleFile(f.Key)
			}
		}
		toggle := style(button("", func() { s.ToggleFile(f.Key) }), "width:18.75px;height:18.75px;padding:0;color:var(--muted)")
		toggle.Kids = nil
		toggle.Add(a.Icon(arrow, 15, "size-4"))
		counts := style(stats(f.Added, f.Removed), "font-size:11px;line-height:1")
		title := style(label(f.Name), "flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap")
		title.Attr = map[string]string{"data-title": ""}
		title.BeforeScroll = func(n *ui.Node) {
			n.S.Color = n.Parent.S.Color
			n.S.Decoration = ""
			if n.Hover {
				n.S.Color = css.Color("color-mix(in srgb, " + n.Vars["--fg"] + " 84%, " + n.Vars["--primary"] + ")")
			}
			for _, k := range n.Kids {
				k.S.Color = n.S.Color
				k.S.Decoration = ""
			}
		}
		// Keep the two light DOM slots separate from the painted header.
		toggle.Cls = controlBase + "gap-1.5 whitespace-nowrap border font-medium text-sm " + controlFocus + "size-5 p-0 [&_svg:not([class*='size-'])]:size-3 border-transparent text-muted-foreground [:hover,[data-pressed]]:bg-accent [:hover,[data-pressed]]:text-foreground mr-1 rounded hover:bg-transparent"
		section.Add(box("position:absolute;top:6.5625px;left:8px;width:22.5px;height:18.875px", toggle), style(row(counts), "position:absolute;top:10px;right:12px;height:12px;align-items:flex-end"))
		counts.Cls = "inline-flex items-baseline gap-1 tabular-nums font-mono text-[11px]"
		// Reserve the slotted count width (two signs and digits at 0.6em).
		digits := 2 + len(strconv.Itoa(f.Added)) + len(strconv.Itoa(f.Removed))
		style(h, fmt.Sprintf("background:transparent;padding:0 %gpx 0 38.5px", 23.75+6.6*float64(digits)))
		h.Add(fileSymbol(f.Kind), title)
		if f.Folded {
			for _, th := range f.Threads {
				slot := box("display:none")
				p.thread(slot, th, v)
				section.Add(slot)
			}
		}
		shadow := class(box("display:block;background:transparent;font-family:var(--font-sans);color:var(--fg)", h), "pierre")
		section.Add(shadow)
		section = shadow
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
			x.digits = 2
			for _, line := range x.model.File.Rows {
				x.digits = max(x.digits, len(strconv.Itoa(max(line.NewLine, line.OldLine))))
			}
			x.dirty = false
			x.spans = nil
			x.offsets = nil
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
			more := style(button("", func() { p.expand(x, last) }), "width:100%;padding:0 12px 0 8px;height:24px;font-size:11px;line-height:20px;font-weight:400;gap:8px;color:color-mix(in srgb, var(--fg) 52%, var(--bg))")
			more.Kids = nil
			line := func() *ui.Node {
				return box("flex:1;height:1px;background:color-mix(in srgb, var(--bg) 92%, var(--fg))")
			}
			if x.split {
				// Split separators live in the left number gutter and clip at its edge.
				style(more, "width:"+x.gutter()+";border-radius:0;overflow:hidden;white-space:nowrap;justify-content:flex-start;padding:0 12px 0 8px;color:color-mix(in srgb, var(--fg) 52%, var(--bg))")
				more.Add(style(label("More unchanged context may be available"), "white-space:nowrap;overflow:hidden;min-width:0;margin-left:8px"))
			} else {
				more.Add(line(), ui.Text("More unchanged context may be available"), line())
			}
			section.Add(more, box("height:8px"))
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
			p.thread(section, th, v)
		}
	}
	for _, th := range v.Orphans {
		location := th.Path
		if th.Line != nil {
			location += fmt.Sprintf(":%d", *th.Line)
		}
		n.Add(dim(location))
		p.thread(n, th, v)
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

// The two-digit minimum, three ch padding and two pixel border come
// from Pierre's number column. CSS lengths are truncated to LayoutUnits.
const advance = 7.8

func (x *fileView) gutterWidth() float64 {
	return 2 + math.Floor(float64(max(2, x.digits))*advance*128)/128 + math.Floor(advance*128)/128 + math.Floor(2*advance*128)/128
}
func (x *fileView) gutter() string { return fmt.Sprint(x.gutterWidth()) + "px" }

// Count soft wraps at ICU line boundaries. Trailing spaces hang at a
// pre-wrap boundary and a single long token can split across lines.
func wrapCount(text string, columns int) int {
	text = expandTabs(text)
	if len(text) <= columns {
		return 1
	}
	lines, col := 1, 0
	for _, part := range gfx.Segments(text, false) {
		word := strings.TrimRight(part, " ")
		spaces := len(part) - len(word)
		size := utf8.RuneCountInString(word)
		if size > 0 && col > 0 && col+size > columns {
			lines++
			col = 0
		}
		if size > columns {
			lines += (size - 1) / columns
			size = (size-1)%columns + 1
		}
		col += size + spaces
	}
	return lines
}

func px(n int) string { return strconv.Itoa(n) + "px" }
func (p *Viewer) window(x *fileView, v state.PRView) *ui.Node {
	m := x.model
	columns := 0
	if v.Wrap {
		width := float64(max(80, p.Width-10))
		if x.split {
			width = width/2 - 1
		}
		columns = max(1, int((width-x.gutterWidth()-2*advance)/advance))
	}
	if x.offsets == nil || columns != x.columns {
		x.columns = columns
		x.offsets = make([]int, len(m.Rows)+1)
		for i, r := range m.Rows {
			lines := 1
			if columns > 0 {
				for _, idx := range []int{r.Left, r.Right} {
					if idx >= 0 {
						lines = max(lines, wrapCount(m.File.Rows[idx].Text, columns))
					}
				}
			}
			x.offsets[i+1] = x.offsets[i] + lines*lineHeight
		}
	}
	total := x.offsets[len(m.Rows)]
	height := min(520, total)
	x.scroll = min(x.scroll, total-height)
	n := box("height:" + px(height) + ";overflow:auto;font-size:13px;font-family:var(--diffs-font-family);line-height:20px")
	n.Handler = func(e *ui.Event) {
		if e.Type == "scroll" {
			x.scroll = int(e.Current.ScrollY / layout.Zoom)
		}
	}
	lo, hi := m.Window(x.scroll, height, lineHeight)
	if columns > 0 {
		lo = max(0, sort.SearchInts(x.offsets, x.scroll)-7)
		hi = min(len(m.Rows), sort.SearchInts(x.offsets, x.scroll+height)+6)
	}
	n.Add(box("height:" + px(x.offsets[lo])))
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
		if columns > 0 {
			h := px(x.offsets[i+1] - x.offsets[i])
			style(k, "height:"+h+";align-items:flex-start")
			if x.split {
				for _, cell := range k.Kids {
					style(cell, "height:"+h+";align-items:flex-start")
				}
			}
		}
		if x.split && r.Hidden == 0 {
			for _, cell := range k.Kids {
				if _, ok := cell.Content.(hatch); ok {
					start := i
					for start > lo && m.Rows[start-1].Hidden == 0 && (r.Left < 0 && m.Rows[start-1].Left < 0 || r.Right < 0 && m.Rows[start-1].Right < 0) {
						start--
					}
					cell.Content = hatch{offset: (x.offsets[i] - x.offsets[start]) % 8}
				}
			}
		}
		k.Key = strconv.Itoa(i)
		n.Add(k)
	}
	n.Add(box("height:" + px(total-x.offsets[hi])))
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
	if x.split && side == "right" {
		style(k, "border-left:1px solid var(--bg)")
	}
	if index < 0 {
		k.Content = hatch{}
		style(k, "color:color-mix(in srgb, var(--fg) 8%, var(--bg))")
		if !p.Dark {
			style(k, "color:#e8e8e8")
		}
		k.Add(box("height:100%;width:" + x.gutter() + ";border-right:2px solid var(--bg);background:color-mix(in srgb, var(--bg) 80%, white)"))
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
	if x.split && side == "left" {
		style(k, "border-right:1px solid var(--bg);overflow:hidden")
	}
	gutterBG := "transparent"
	marker := "var(--green)"
	if sign == "-" {
		marker = "var(--red)"
	}
	if !p.Dark {
		if sign == "+" {
			marker = "#18a46c"
			if bg == "#ecf3ee" {
				gutterBG = "#edf3ee"
			}
		}
		if sign == "-" {
			marker = "#d52c36"

		}
	}
	gutter := func(i int, which string) *ui.Node {
		b := style(button(number(i), nil), "width:"+fmt.Sprint(x.gutterWidth()-2)+"px;height:20px;border-radius:0;padding:0 7.796875px 0 0;justify-content:flex-end;color:color-mix(in srgb, var(--fg) 75%, var(--bg));font-family:var(--mono);font-weight:400;font-size:13px;line-height:20px")
		if sign != " " {
			style(b, "color:"+marker+";background:"+gutterBG+";border-left:4px solid "+marker)
			if sign == "-" {
				b.Content = deletionBars{light: !p.Dark && bg == "#f9eded"}
			}
			if v.Wrap {
				style(b, "height:100%;align-items:flex-start")
			}
		} else if !p.Dark {
			style(b, "color:#575757")
		}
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
	k.Add(box("width:2px;flex:none;background:var(--bg);height:100%"), box("width:7.796875px;flex:none"))
	code := box("white-space:pre;overflow:visible;font-size:13px;line-height:20px")
	if v.Wrap {
		style(code, "white-space:pre-wrap;overflow-wrap:anywhere;flex:1;min-width:0;padding-right:7.796875px")
	}
	spans, ok := x.spans[index]
	if !ok {
		if len(x.spans) > 256 {
			clear(x.spans)
		}
		spans = highlightRow(f, index, p.Dark)
		x.spans[index] = spans
	}
	var changed []bool
	if other, ok := x.model.partners[index]; ok {
		changed = changes(expandTabs(r.Text), expandTabs(f.Rows[other].Text))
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
	var emphasis *ui.Node
	offset := 0
	for _, t := range spans {
		for start := 0; start < len(t.Text); {
			end := len(t.Text)
			css := "color:" + t.Color
			if changed != nil {
				if changed[offset+start] {
					if emphasis == nil {
						emphasis = style(ui.El("span", ""), "border-radius:3px;background:"+tint)
						code.Add(emphasis)
					}
				} else {
					emphasis = nil
				}
				end = start + 1
				for end < len(t.Text) && changed[offset+end] == changed[offset+start] {
					end++
				}
			}
			parent := code
			if emphasis != nil {
				parent = emphasis
			}
			parent.Add(style(label(t.Text[start:end]), css))
			start = end
		}
		offset += len(t.Text)
	}
	return k.Add(code)
}

// Pierre paints a repeating diagonal stripe in the empty half of a split change.
type hatch struct{ offset int }

func (pattern hatch) Paint(c paint.Canvas, n *ui.Node) {
	x, y, w, h := paint.SnapRect(n.X, n.Y, n.W, n.H)
	z := layout.Zoom
	if len(n.Kids) == 0 {
		return
	}
	edge := math.Round(n.Kids[0].X + n.Kids[0].W)
	w -= edge - x
	x = edge
	if w <= 0 {
		return
	}
	// The gradient has hard stops. Sampling at pixel centers avoids the
	// translucent edge that a stroked diagonal would produce.
	width, height := int(w), int(h)
	if width <= 0 || height <= 0 || width > 16384 {
		return
	}
	// Only rasterize the intersection with this file's scrollport.
	if row := n.Parent; row != nil && row.Parent != nil {
		port := row.Parent
		bottom := min(y+h, math.Ceil(port.Y+port.H))
		top := max(y, math.Floor(port.Y))
		if top >= bottom {
			return
		}
		pattern.offset += int((top - y) / z)
		y, h = top, bottom-top
		height = int(h)
	}
	pix := make([]byte, width*height*4)
	color := n.S.Color.Float32()
	for row := 0; row < height; row++ {
		for col := 0; col < width; col++ {
			phase := math.Mod((float64(row+col)+1)/z+float64(pattern.offset), 8)
			if phase < 5.5 || phase >= 7.5 {
				continue
			}
			i := (row*width + col) * 4
			pix[i], pix[i+1], pix[i+2], pix[i+3] = byte(color[2]*255+0.5), byte(color[1]*255+0.5), byte(color[0]*255+0.5), 255
		}
	}
	c.BGRA(pix, width, height, gfx.Rect{float32(x), float32(y), float32(w), float32(h)})
}

type deletionBars struct{ light bool }

func (bars deletionBars) Paint(c paint.Canvas, n *ui.Node) {
	z := layout.Zoom
	x, y, _, h := paint.SnapRect(n.X, n.Y, n.W, n.H)
	color := gfx.Color(n.Parent.S.Background.Float32())
	if bars.light {
		// Pierre repeats a 2 CSS px gradient tile. Quantize the light Lab
		// stop in tile coordinates so scrolling never changes its dither.
		tile := max(1, int(math.Round(2*z)))
		width, height := int(math.Round(4*z)), int(h)
		if width <= 0 || height <= 0 || height > 16384 {
			return
		}
		pix := make([]byte, 4*width*height)
		for row := range height {
			if row%tile < tile/2 {
				continue
			}
			for col := range width {
				u, v := col%tile, row%tile-tile/2
				// Interleave the two low bits for ordered quantization.
				rank := (v&1)<<3 | (u&1)<<2 | (u & 2) | (v&2)>>1
				offset := (float64(rank) + 0.5) / 16
				i := (row*width + col) * 4
				pix[i], pix[i+1], pix[i+2], pix[i+3] = byte(228.5+offset), byte(231.875+offset), 255, 255
			}
		}
		c.BGRA(pix, width, height, gfx.Rect{float32(x), float32(y), float32(width), float32(height)})
		return
	}
	for i := y + z; i < y+h; i += 2 * z {
		c.FillRRect(gfx.Rect{float32(x), float32(i), float32(4 * z), float32(z)}, gfx.Radii{}, color, false)
	}
}
