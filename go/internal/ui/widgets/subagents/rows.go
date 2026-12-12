//go:build darwin && skia

package subagents

import (
	"cmp"
	"embed"
	"fmt"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	css "github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"slices"
	"strconv"
	"strings"
)

var el = ui.El
var text = ui.Text

func span(c, s string) *ui.Node {
	n := el("span", c)
	if s != "" {
		n.Add(text(s))
	}
	return n
}
func Icon(name string, size float64, class string) *ui.Node {
	var slug strings.Builder
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			slug.WriteByte('-')
		}
		slug.WriteRune(r)
	}
	classes := "lucide lucide-" + strings.ToLower(slug.String())
	switch name {
	case "CircleHelp":
		classes = "lucide lucide-circle-question-mark lucide-help-circle lucide-circle-help"
	case "TriangleAlert":
		classes = "lucide lucide-triangle-exclamation-point lucide-alert-triangle lucide-triangle-alert"
	case "SquareTerminal":
		classes += " lucide-terminal-square"
	}
	if class != "" {
		classes += " " + class
	}
	n := el("svg", classes)
	n.Replaced, n.IW, n.IH, n.Aspect = true, size, size, 1
	svg := &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: &paint.Shape{Kind: "g", Kids: slices.Clone(icons[name])}}
	n.Content = svg
	for i, sh := range svg.Root.Kids {
		// The core rect primitive is fill only. Lucide frames are stroked paths.
		if sh.Kind == "rect" {
			x, y, w, h, r := sh.X, sh.Y, sh.W, sh.H, sh.Rx
			path := *sh
			path.Kind = "path"
			path.D = fmt.Sprintf("M%g %g h%g q%g 0 %g %g v%g q0 %g -%g %g h-%g q-%g 0 -%g -%g v-%g q0 -%g %g -%g Z", x+r, y, w-2*r, r, r, r, h-2*r, r, r, r, w-2*r, r, r, r, h-2*r, r, r, r)
			svg.Root.Kids[i] = &path
		}

		k := el(sh.Kind, "")
		k.Inline = map[string]string{"stroke": "currentColor", "fill": "none"}
		n.Add(k)
	}
	return n
}

//go:generate bash -c "cp ../../../../../src/ui/agents/{antigravity,muse,codex,kiro}.svg logos/"
//go:embed logos/*.svg
var multicolor embed.FS

type emblem string

func (doc emblem) Paint(c paint.Canvas, n *ui.Node) {
	if surface, ok := c.(interface{ SVG(string, gfx.Rect) bool }); ok {
		x, y, w, h := paint.BackgroundRect(n)
		surface.SVG(string(doc), gfx.Rect{float32(x), float32(y), float32(w), float32(h)})
	}
}

func AgentMark(id, name string) *ui.Node {
	info := state.AgentLogo(id, name)
	id = info.Asset
	logo := el("span", "agent-logo")
	if paths := icons[id]; len(paths) > 0 {
		color := css.Color("#D97757")
		root := &paint.Shape{Kind: "g"}
		for _, path := range paths {
			shape := &paint.Shape{Kind: "path", D: path.D, Fill: &color}
			root.Kids = append(root.Kids, shape)
		}
		logo.Content = &paint.Background{SVG: &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: root}}
		if info.Mask {
			logo.BeforeScroll = func(n *ui.Node) { color = n.S.Color }
		}
	} else if data, err := multicolor.ReadFile("logos/" + id + ".svg"); err == nil {
		logo.Content = emblem(strings.ReplaceAll(string(data), "1em", "100%"))
	} else {
		return span("agent-mark", info.Initial)
	}
	mark := el("span", "agent-mark", logo)
	mark.Attr = map[string]string{"title": name}
	return mark
}
func Branch(tag, class, b string, size float64) *ui.Node {
	n := el(tag, class, Icon("GitBranch", size, ""), span("", strings.TrimPrefix(b, "claudesaurus/")))
	n.Attr = map[string]string{"title": "Works on branch " + b}
	return n
}
func button(a state.AgentRow, class string, focus func(string)) *ui.Node {
	n := el("button", class)
	n.Key = a.ID
	n.Attr = map[string]string{"data-status": a.Status, "title": a.Tooltip}
	if a.Disabled {
		n.Attr["disabled"] = ""
	} else {
		n.Handler = func(e *ui.Event) {
			if e.Type == "click" {
				focus(a.ID)
			}
		}
	}
	return n
}
func Card(a state.AgentRow, focus func(string)) *ui.Node {
	d := el("span", "subagent-details", span("subagent-agent dim", a.AgentName))
	if a.Branch != "" {
		d.Add(Branch("span", "subagent-branch mono", a.Branch, 11))
	}
	d.Add(span("subagent-activity mono", a.Activity))
	n := button(a, "subagent-card", focus).Add(AgentMark(a.AgentID, a.AgentName), span("subagent-title", a.Title), d, el("span", "subagent-status", span("status-dot", ""), text(a.Label)))
	if !a.Disabled {
		n.Add(Icon("ArrowUpRight", 13, "subagent-open"))
	}
	return n
}

// Row consumes the timeline's spawn, message, workflow and update slots.
func Row(c *state.Chat, r state.Row) *ui.Node {
	if r.Kind == "workflow" && r.Swarm != nil {
		v := r.Swarm.View(c.Now(), false, nil)
		d := el("span", "subagent-details", span("subagent-agent dim", "Workflow"), span("workflow-card-fill", ""))
		label := v.Progress
		if state.Live(v.Status) {
			d.Add(Track(v))
		} else {
			label = cmp.Or(map[string]string{"failed": "Failed"}[v.Status], "Done") + " · "
			if v.EndedAt != nil {
				label += v.Elapsed
			}
		}
		Flag(d, v.Flag)
		return button(state.AgentRow{ID: v.ID, Status: v.Status}, "subagent-card workflow-card", c.SelectSwarm).Add(Icon("Workflow", 14, "workflow-card-glyph"), span("subagent-title", v.Title), d, span("workflow-card-state", label), Icon("ArrowUpRight", 13, "subagent-open"))
	}
	if len(r.Agents) == 0 {
		return nil
	}
	wrap := el("div", "subagent-update")
	for _, a := range r.Agents {
		if r.Kind == "spawn" {
			return Card(a, c.FocusSubagent)
		}
		n := button(a, "subagent-update-row", c.FocusSubagent)
		glyph := cmp.Or(map[string]string{"blocked": "Hand", "asking": "CircleHelp"}[a.Status], "CornerDownLeft")
		label := a.AgentName + " · " + a.Label
		if r.Kind == "background-update" {
			n.Tag = "div"
			n.Handler = nil
			glyph = "SquareTerminal"
			label = a.Label
		}
		if r.Kind == "message" {
			glyph = "CornerUpRight"
			n.Cls += " subagent-message"
		}
		verb := el("span", "", text(a.Verb), text(" "), el("strong", "", text(a.Title)))
		if r.Kind == "background-update" {
			verb = el("span", "", text(a.Verb+" "), el("strong", "", text(a.Title)))
		}
		n.Add(Icon(glyph, 13, ""), verb)
		if a.Question != "" || r.Kind == "message" {
			n.Add(span("subagent-question", a.Question))
		} else if label != "" {
			if r.Kind == "background-update" {
				if code, ok := strings.CutPrefix(label, "exit "); ok {
					n.Add(el("span", "dim", text("exit "), text(code)))
				} else {
					n.Add(span("dim", label))
				}
			} else {
				n.Add(el("span", "dim", text(a.AgentName), text(" · "), text(a.Label)))
			}
		}
		if r.Kind == "message" {
			return n
		}
		wrap.Add(n)
	}
	return wrap
}
func Track(v state.RunView) *ui.Node {
	n := el("span", "swarm-track")
	for _, s := range v.Track {
		k := span("", "")
		k.Attr = map[string]string{"data-state": s.State}
		k.Inline = map[string]string{"--at": s.At, "flex": strconv.Itoa(s.Grow)}
		// Represent the hard stop in the progress gradient as a filled child.
		k.Inline["flex-basis"] = "0"
		k.Inline["background"] = "var(--line)"
		k.Inline["border-radius"] = "1px"
		if s.State == "done" {
			k.Inline["background"] = "color-mix(in oklab, var(--fg) 42%, var(--bg))"
		}
		if s.State == "working" {
			bar := span("", "")
			bar.Inline = map[string]string{"display": "block", "width": s.At, "height": "100%", "background": "var(--blue)"}
			k.Add(bar)
		}
		n.Add(k)
	}
	return n
}
func Flag(parent *ui.Node, label string) {
	if label == "" {
		return
	}
	n := span("swarm-flag", label)
	n.Attr = map[string]string{"data-status": cmp.Or(map[string]string{"Asking": "asking", "Needs you": "blocked"}[label], "failed")}
	parent.Add(n)
}
