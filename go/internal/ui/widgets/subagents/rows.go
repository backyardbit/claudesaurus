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
	for _, sh := range svg.Root.Kids {
		k := el(sh.Kind, "")
		k.Inline = map[string]string{"stroke": "currentColor", "fill": "none"}
		n.Add(k)
	}
	return n
}

//go:generate bash -c "cp ../../../../../src/ui/agents/{antigravity,muse,codex,kiro,grok,pi,cursor,opencode}.svg logos/"
//go:embed logos/*.svg
var multicolor embed.FS

type emblem struct {
	doc  string
	mask bool
}

func (doc emblem) Paint(c paint.Canvas, n *ui.Node) {
	if surface, ok := c.(interface{ SVG(string, gfx.Rect) bool }); ok {
		if doc.mask {
			c.SaveLayerAlpha(1)
			defer c.Restore()
		}
		x0, y0, w0, h0 := paint.SnapRect(n.X, n.Y, n.W, n.H)
		c.ClipRRect(gfx.Rect{float32(x0), float32(y0), float32(w0), float32(h0)}, gfx.Radii{}, false, false)
		color := css.Color(n.Vars["--fg"])
		data := strings.ReplaceAll(doc.doc, "currentColor", fmt.Sprintf("#%02x%02x%02x", int(color.R*255), int(color.G*255), int(color.B*255)))
		x, y, w, h := paint.BackgroundRect(n)
		surface.SVG(data, gfx.Rect{float32(x), float32(y), float32(w), float32(h)})
	}
}

func AgentMark(id, name string) *ui.Node {
	info := state.AgentLogo(id, name)
	id = info.Asset
	logo := el("span", "agent-logo")
	if paths := icons[id]; id == "claude" && len(paths) > 0 {
		color := css.Color("#D97757")
		root := &paint.Shape{Kind: "g"}
		for _, path := range paths {
			shape := &paint.Shape{Kind: "path", D: path.D, Fill: &color}
			root.Kids = append(root.Kids, shape)
		}
		logo.Content = &paint.Background{SVG: &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: root}}
	} else if data, err := multicolor.ReadFile("logos/" + id + ".svg"); err == nil {
		doc := strings.ReplaceAll(string(data), "1em", "100%")
		if id == "antigravity" {
			// Let the Gaussian filters sample the full viewBox before masking.
			doc = strings.Replace(doc, `<mask height="23"`, `<mask height="24"`, 1)
			doc = strings.Replace(doc, `x="0" y="1"><path`, `x="0" y="0"><path`, 1)
		}
		logo.Content = emblem{doc, info.Mask}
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
		k.Inline["flex-basis"] = "0"
		if s.State == "working" {
			k.Inline["background"] = "linear-gradient(to right, var(--blue) var(--at), var(--line) var(--at))"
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
