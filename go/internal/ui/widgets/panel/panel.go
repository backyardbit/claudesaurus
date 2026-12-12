//go:build darwin && skia

// Package panel builds the chat side panel. Attach Capture to the shell
// so a drag continues when the pointer leaves the resize handle.
package panel

import (
	"cmp"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	a "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/subagents"
	"math"
	"strconv"
	"strings"
)

type Panel struct {
	Chat *state.Chat
	Jump func(string)
	PR   func(key string) *ui.Node
}

var el = ui.El
var icon = a.Icon

func span(c, s string) *ui.Node {
	n := el("span", c)
	if s != "" {
		n.Add(ui.Text(s))
	}
	return n
}
func btn(c string, f func(), kids ...*ui.Node) *ui.Node {
	n := el("button", c, kids...)
	n.Attr = map[string]string{}
	n.Handler = func(e *ui.Event) {
		if e.Type == "click" {
			f()
		}
	}
	return n
}
func mark(n *ui.Node, key string, on bool) {
	if on {
		if n.Attr == nil {
			n.Attr = map[string]string{}
		}
		n.Attr[key] = ""
	}
}
func (p Panel) Toggle(v state.PanelView) *ui.Node {
	if !v.CanOpen || v.SidePanelOpen {
		return nil
	}
	n := btn("icon-button side-panel-toggle", p.Chat.ToggleSidePanel)
	n.Attr["data-mode"] = v.ToggleMode
	if v.IndicatorStatus != "" {
		n.Attr["data-status"] = v.IndicatorStatus
	}
	title := "Open side panel"
	if v.ToggleDetail != "" {
		title += " · " + v.ToggleDetail
	}
	title += " (⌘.)"
	n.Attr["title"], n.Attr["aria-label"] = title, title
	if v.ToggleMode == "urgent" {
		n.Cls = "chip side-panel-toggle"
		n.Content = paint.Layer(func(*ui.Node) bool { return true })
		return n.Add(span("status-dot", ""), span("", v.ToggleLabel), icon("PanelRightOpen", 13, "dim"))
	}
	n.Add(icon("PanelRightOpen", 15, ""))
	if v.ToggleMode == "active" {
		n.Add(span("status-dot", ""))
	}
	return n
}

// PRViewportWidth returns the iframe content width in CSS pixels.
// A docked panel has a one-pixel left border. An overlay fills the viewport.
func PRViewportWidth(width, viewport int) int {
	w, overlay := state.PanelWidth("pr", width, viewport)
	if overlay {
		return viewport
	}
	return w - 1
}

func cssX(x int) int { return int(float64(x) / layout.Zoom) }
func (p Panel) Capture(e *ui.Event) {
	l := &p.Chat.Layout
	if !l.Dragging {
		return
	}
	if m, ok := e.Input.(term.MouseEvent); ok {
		switch m.Kind {
		case term.MouseMove:
			l.Drag(cssX(m.X))
		case term.MouseUp:
			l.Dragging = false
		}
		e.PreventDefault = true
	}
}
func (p Panel) Nodes(v state.PanelView) []*ui.Node {
	if !v.CanOpen {
		return nil
	}
	c := p.Chat
	t := v.EffectiveTab
	var nodes []*ui.Node
	if v.SidePanelOpen {
		s := btn("side-panel-scrim", c.CloseSidePanel)
		s.Attr["data-tab"] = t
		s.Content = paint.Layer(func(*ui.Node) bool { return v.Overlay })
		s.Inline = map[string]string{"overflow": "hidden"}
		nodes = append(nodes, s)
	}
	handle := el("hr", "side-panel-resizer")
	handle.Attr = map[string]string{"tabindex": "0", "aria-valuenow": strconv.Itoa(v.Width)}
	handle.Handler = func(e *ui.Event) {
		switch m := e.Input.(type) {
		case term.MouseEvent:
			if m.Kind == term.MouseDown && m.Button == term.ButtonLeft {
				c.Layout.StartResize(t, cssX(m.X))
				e.PreventDefault = true
			}
		case term.KeyEvent:
			if m.Kind != term.KeyRelease {
				e.PreventDefault = c.Layout.ResizeKey(t, state.Key{Key: map[string]string{"left": "ArrowLeft", "right": "ArrowRight"}[m.Key], Shift: m.Mods.Shift})
			}
		}
	}
	tabs := el("div", "side-panel-tabs")
	tabs.Attr = map[string]string{"role": "tablist"}
	for _, id := range v.Tabs {
		if id == "pr" {
			continue
		}
		n := btn("side-panel-tab", func() { c.SetSidePanelTab(id) })
		n.Key = id
		mark(n, "data-active", id == t)
		status, label, count := v.IndicatorStatus, "Activity", v.ActiveCount
		if len(v.PRs) == 0 {
			count = 0
		}
		if id == "swarms" {
			status, label, count = v.SwarmIndicator, "Swarms", len(v.Swarms)
			if count == 1 {
				count = 0
			}
		}
		if status != "" {
			n.Attr["data-status"] = status
			n.Add(span("status-dot", ""))
		}
		n.Add(span("", label))
		if count > 0 {
			n.Add(span("side-panel-badge", strconv.Itoa(count)))
		}
		tabs.Add(n)
	}
	for _, r := range v.PRs {
		glyph := icon(cmp.Or(map[string]string{"merged": "GitMerge", "closed": "GitPullRequestClosed", "draft": "GitPullRequestDraft"}[r.Status], "GitPullRequest"), 13, "side-panel-pr-icon")
		if r.Status != "" {
			glyph.Attr = map[string]string{"data-pr-state": r.Status}
		}
		n := btn("side-panel-tab", func() { c.SelectPR(r.Key) }, glyph, span("", r.Label))
		n.Attr["title"] = r.Key
		g := el("div", "side-panel-tab-group", n, btn("side-panel-tab-close", func() { c.ClosePR(r.Key) }, icon("X", 12, "")))
		g.Key = r.Key
		mark(g, "data-active", r.Active)
		mark(n, "data-active", r.Active)
		tabs.Add(g)
	}
	head := el("div", "side-panel-header", tabs, el("div", "side-panel-actions", btn("icon-button", c.CloseSidePanel, icon("PanelRightClose", 15, ""))))
	body := el("div", "side-panel-body")
	if len(v.Urgent)+len(v.Running)+len(v.Finished)+len(v.LiveBackground) > 0 {
		act := p.activity(v)
		mark(act, "hidden", t != "activity")
		body.Add(act)
	}
	if t == "swarms" {
		body.Add(p.swarms(v))
	}
	if v.OpenPR != nil {
		n := el("div", "side-panel-pr")
		mark(n, "hidden", t != "pr")
		if p.PR != nil {
			key := state.PRKey(*v.OpenPR)
			frame := el("iframe", "side-panel-pr-frame", p.PR(key))
			frame.Key = key
			// Keep intrinsic sizes inside the embedded document out of the stage’s flex sizing.
			frame.Inline = map[string]string{"position": "absolute", "inset": "0", "min-width": "0"}
			// The embedded document rasterizes relative to the snapped iframe origin.
			frame.BeforeScroll = func(n *ui.Node) {
				if len(n.Kids) > 0 {
					k := n.Kids[0]
					k.S.TranslateX = layout.P((math.Round(n.X) - n.X) / layout.Zoom)
					k.S.TranslateY = layout.P((math.Round(n.Y) - n.Y) / layout.Zoom)
				}
			}
			frame.Attr = map[string]string{"data-ready": ""}
			n.Add(el("div", "side-panel-pr-stage", frame))
		}
		body.Add(n)
	}
	aside := el("aside", "side-panel", handle, head, body)
	aside.Content = paint.Layer(func(*ui.Node) bool { return v.Overlay })
	aside.Attr = map[string]string{"data-tab": t}
	mark(aside, "hidden", !v.SidePanelOpen)
	mark(aside, "data-dragging", v.Dragging)
	aside.Inline = map[string]string{"--panel-width": strconv.Itoa(v.Width) + "px"}
	return append(nodes, aside)
}
func val(s *string) string {
	if s != nil {
		return *s
	}
	return ""
}
func (p Panel) jump(id string, overlay bool) {
	if p.Jump != nil {
		p.Jump(id)
	}
	if overlay {
		p.Chat.CloseSidePanel()
	}
}
func (p Panel) activity(v state.PanelView) *ui.Node {
	root := el("div", "side-panel-activity")
	section := func(title string, count int) *ui.Node {
		n := el("section", "panel-section", el("div", "panel-section-title", span("", title), span("panel-section-count", strconv.Itoa(count))))
		if count > 0 {
			root.Add(n)
		}
		return n
	}
	arrow := func() *ui.Node { return icon("ArrowUpRight", 12, "panel-item-action") }
	urgent := section("Needs attention", len(v.Urgent))
	for _, s := range v.Urgent {
		n := btn("panel-card-urgent", func() { p.Chat.FocusSubagent(s.ID) }, el("div", "panel-row-head", a.AgentMark(s.AgentID, s.AgentName), span("panel-item-title", s.Title), span("panel-urgent-label", state.StatusLabel(string(s.Status))), arrow()))
		n.Key = s.ID
		n.Attr["data-status"] = string(s.Status)
		if val(s.Activity) != "" {
			n.Add(el("div", "panel-urgent-detail", ui.Text(*s.Activity)))
		}
		if val(s.Branch) != "" {
			n.Add(a.Branch("div", "panel-branch mono", *s.Branch, 10))
		}
		urgent.Add(n)
	}
	running := section("Running", len(v.Running)+len(v.LiveBackground))
	now := p.Chat.Now()
	duration := func(ms int64) *ui.Node { return span("panel-row-time", state.FormatCompactDuration(max(0, ms))) }
	row := func(id, status, title, detail, branch string, start int64, logo, action *ui.Node, f func()) {
		sub := el("div", "panel-row-sub", span("panel-row-detail mono", detail))
		if branch != "" {
			sub.Add(a.Branch("span", "panel-branch mono", branch, 10))
		}
		n := btn("panel-row-running", f, el("div", "panel-row-head", el("span", "agent-mark-wrap", logo, span("status-dot", "")), span("panel-item-title", title), duration(now-start), action), sub)
		n.Key = id
		n.Attr["data-status"] = status
		running.Add(n)
	}
	for _, s := range v.Running {
		row(s.ID, string(s.Status), s.Title, cmp.Or(val(s.Activity), state.StatusLabel(string(s.Status))+"…"), val(s.Branch), s.StartedAt, a.AgentMark(s.AgentID, s.AgentName), arrow(), func() { p.Chat.FocusSubagent(s.ID) })
	}
	for _, s := range v.LiveBackground {
		cmd, _, _ := strings.Cut(val(s.Command), "\n")
		detail := "Running in background"
		if s.Awaited {
			detail = "Waiting on it"
		}
		if val(s.Description) != "" && cmd != "" {
			detail = cmd
		}
		row(s.ID, "working", cmp.Or(val(s.Description), cmd, "Command"), detail, "", s.StartedAt, el("span", "agent-mark", icon("SquareTerminal", 13, "")), icon("CornerDownRight", 12, "panel-item-action"), func() { p.jump(s.ID, v.Overlay) })
	}
	finished := section("Finished", len(v.Finished))
	for _, s := range v.Finished {
		n := btn("panel-row-finished", func() { p.Chat.FocusSubagent(s.ID) }, a.AgentMark(s.AgentID, s.AgentName), span("panel-finished-title", s.Title))
		n.Key = s.ID
		n.Attr["data-status"] = string(s.Status)
		if s.EndedAt != nil {
			n.Add(duration(*s.EndedAt - s.StartedAt))
		}
		switch s.Status {
		case "done":
			n.Add(icon("Check", 13, "panel-finished-glyph"))
		case "failed":
			n.Add(icon("X", 13, "panel-finished-glyph"))
		default:
			n.Add(span("panel-finished-state", state.StatusLabel(string(s.Status))))
		}
		if s.Status == "closed" {
			n.Content = paint.Layer(func(*ui.Node) bool { return !v.Overlay })
			mark(n, "disabled", true)
			n.Handler = nil
		} else {
			n.Add(arrow())
		}
		finished.Add(n)
	}
	return root
}
