//go:build darwin && skia

// Package shell composes the chat page. All calls, including callbacks,
// belong to the page goroutine. Keep one App for the lifetime of the view.
package shell

import (
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code/icons"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/timeline"
)

type Child func(state.ChatView) *ui.Node
type TimelineSlots = timeline.Slots
type MediaSlots = markdown.Media

// Slots receive the current view. Bind intents to the same Chat passed to New.
// Supply native.Bridge.Schedule for timer wakes and capture handlers in order.
type Slots struct {
	LoadImage                                                ImageLoader
	Toast                                                    func(string) *ui.Node
	UpdateToast                                              func(*state.Chat, string) *ui.Node
	Composer, Panel, PanelToggle, Celebration, Working, Plan Child
	Capture                                                  []func(*ui.Event)
	Schedule                                                 func(func())
	Question                                                 func(*state.Form) *ui.Node
	Timeline                                                 timeline.Slots
	Media                                                    markdown.Media
	Preview                                                  func(key, language, source string) *ui.Node
}
type App struct {
	images                         images
	Chat                           *state.Chat
	Slots                          Slots
	controls                       code.Controls
	timer, panelTimer              *time.Timer
	closed                         bool
	lastEnd, lastHeight, lastCount int
	lastRange                      float64
	jump                           bool
}

func New(c *state.Chat, slots Slots) *App {
	return &App{Chat: c, Slots: slots, controls: code.Controls{Chat: c, Preview: slots.Preview}}
}

// Close cancels a pending clock wake. Call on the page loop at teardown.
func (a *App) Close() {
	a.closed = true
	if a.images.cancel != nil {
		a.images.cancel()
	}
	if a.panelTimer != nil {
		a.panelTimer.Stop()
	}
	if a.timer != nil {
		a.timer.Stop()
	}
}

func (a *App) tick(v state.ChatView) {
	schedule := a.Slots.Schedule
	if schedule == nil || a.closed {
		return
	}
	// SidePanel.useNow runs independently of the chat's working animation.
	// An idle main agent can still have live background commands or a swarm.
	p := v.Panel
	live := p.SidePanelOpen && ((p.EffectiveTab == "activity" && len(p.Running)+len(p.LiveBackground) > 0) ||
		(p.EffectiveTab == "swarms" && p.LiveSwarmCount > 0))
	if live && a.panelTimer == nil {
		a.panelTimer = time.AfterFunc(time.Second, func() { schedule(func() { a.panelTimer = nil }) })
	} else if !live && a.panelTimer != nil && a.panelTimer.Stop() {
		a.panelTimer = nil
	}
	if a.timer != nil || v.Toast == "" && v.Celebration == nil && v.Working == "" {
		return
	}
	a.timer = time.AfterFunc(time.Second/12, func() { schedule(func() { a.timer = nil }) })
}

func (a *App) Post(channel string, value json.RawMessage) {
	if channel == page.ChannelMain {
		if msg, err := protocol.DecodeMainMessage(value); err == nil {
			a.Chat.Apply(msg)
		}
	}
}

var el = ui.El
var t = ui.Text

func div(cls string, kids ...*ui.Node) *ui.Node { return el("div", cls, kids...) }
func kbd(k string) *ui.Node                     { return el("kbd", "", t(k)) }
func button(cls string, click func(), kids ...*ui.Node) *ui.Node {
	b := el("button", cls, kids...)
	b.Attr = map[string]string{"type": "button"}
	b.Handler = func(e *ui.Event) {
		if e.Type == "click" {
			click()
		}
	}
	return b
}

func welcome(v state.ChatView) *ui.Node {
	d := el("svg", "dino standing-dino")
	d.Replaced = true
	d.Aspect = 59. / 39
	d.BeforeScroll = func(n *ui.Node) { n.Content = standingDino(n) }
	w := div("welcome", d, el("h1", "", t("Claudesaurus")))
	if v.Folder != "" {
		w.Add(el("p", "mono dim", t(v.Folder)))
	}
	if v.Account != "" {
		w.Add(el("p", "dim", t(v.Account)))
	}
	if v.Detail != "" {
		w.Add(el("p", "dim", t(v.Detail)))
	}
	return w.Add(el("p", "dim hints", kbd("/"), t(" commands · "), kbd("enter"), t(" send · "), kbd("shift"), t("+"), kbd("enter"), t(" "), t("new line · "), kbd("esc"), t(" stop · "), kbd("ctrl"), t("+"), kbd("q"), t(" quit")))
}

func (a *App) auth(v state.ChatView) *ui.Node {
	n := div("permission auth", div("permission-title", icons.New("key-round", 15, ""), el("span", "", t("Sign in to "), t(v.Agent))), div("dim auth-status", t(v.AuthStatus)))
	if p := v.Auth.Command; p != nil && *p != "" {
		n.Add(div("auth-command", el("code", "", t(*p)), a.controls.CopyButton("auth", *p, "Command copied")))
	}
	options := div("permission-options")
	for i, m := range v.Auth.Methods {
		cls := "button"
		if i == 0 {
			cls += " primary"
		}
		b := button(cls, func() { a.Chat.Authenticate(m.ID) }, kbd(strconv.Itoa(i+1)), t(m.Name))
		if m.Description != nil {
			b.Attr["title"] = *m.Description
		}
		options.Add(b)
	}
	options.Add(button("button", a.Chat.RetryAuth, icons.New("rotate-cw", 13, ""), t(" Try again")))
	return n.Add(options)
}

func (a *App) update(v state.ChatView) *ui.Node {
	restart := button("chip update-toast-action", a.Chat.Restart, t("/restart"))
	restart.Attr["title"] = "Restart Claudesaurus to apply update and resume this chat (/restart)"
	dismiss := button("icon-button", a.Chat.DismissUpdate, icons.New("x", 13, ""))
	dismiss.Attr["title"] = "Dismiss"
	dismiss.Attr["aria-label"] = "Dismiss update notification"
	return el("output", "update-toast", icons.New("refresh-cw", 14, "update-toast-icon"), el("span", "update-toast-label", t("v"), t(a.Chat.UpdateVersion), t(" ready")), restart, dismiss)
}

func (a *App) plan(v state.ChatView) *ui.Node {
	icon := func(status string) *ui.Node {
		switch status {
		case "completed":
			return icons.New("circle-check", 14, "plan-done")
		case "in_progress":
			return icons.New("circle-dashed", 14, "plan-active")
		}
		return icons.New("circle", 14, "dim")
	}
	status := "pending"
	list := div("plan-list")
	for _, e := range v.Plan {
		if e.Content == v.CurrentPlan {
			status = e.Status
		}
		list.Add(div("plan-entry "+e.Status, icon(e.Status), el("span", "", t(e.Content))))
	}
	anchor := div("popover-anchor", button("chip plan", func() { a.Chat.TogglePopover("plan") }, icon(status), el("span", "plan-current", t(v.CurrentPlan)), el("span", "dim", t(v.PlanCount))))
	anchor.Key = "popover-plan"
	if v.Popover == "plan" {
		anchor.Add(div("popover right", div("menu-title", t("Todo")), list))
	}
	return div("plan-pill", anchor)
}

func (a *App) Tree() *ui.Node {
	v := a.Chat.View()
	a.tick(v)
	slot := func(n *ui.Node, child Child) {
		if child != nil {
			if k := child(v); k != nil {
				n.Add(k)
			}
		}
	}
	col := div("column")
	if v.Reserve {
		col.Cls += " reserve"
	}
	if v.Welcome {
		col.Add(welcome(v))
	}
	rows := timeline.Renderer{Renderer: markdown.Renderer{Controls: &a.controls, Media: a.media()}, Slots: a.Slots.Timeline}
	col.Add(rows.Rows(v.Rows)...)
	if a.Slots.Question != nil {
		for _, q := range v.Questions {
			if n := a.Slots.Question(q); n != nil {
				col.Add(n)
			}
		}
	}
	if v.Working != "" {
		if a.Slots.Working != nil {
			slot(col, a.Slots.Working)
		} else {
			d := el("svg", "dino working-dino")
			d.Replaced = true
			d.Aspect = 59. / 39
			d.BeforeScroll = func(n *ui.Node) { n.Content = standingDino(n) }
			col.Add(div("working", d, t(v.Working), t(" "), el("span", "dim", t(v.Elapsed))))
		}
	}
	if v.Auth != nil {
		col.Add(a.auth(v))
	}
	if v.Phase == "failed" {
		strong := el("strong", "", t(v.Agent), t(" stopped"))
		strong.Inline = map[string]string{"font-weight": "700"}
		col.Add(div("notice error fatal", div("", el("anon", "", strong), el("pre", "", t(v.Failure)), div("dim", t("Type "), kbd("/agent"), t(" to switch to another agent, or press "), kbd("ctrl"), t("+"), kbd("q"), t(" to quit and start claudesaurus again.")))))
	}
	col.Add(div(""))
	scroller := div("scroller", col)
	a.follow(scroller)
	dock := div("dock")
	if v.Latest {
		jump := button("chip jump", func() { a.Chat.Scroll.Away = false; a.jump = true }, icons.New("arrow-down", 13, ""), t(" Latest"))
		jump.Content = paint.Layer(func(*ui.Node) bool { return true })
		dock.Add(jump)
	}
	if len(v.Plan) > 0 {
		if a.Slots.Plan != nil {
			slot(dock, a.Slots.Plan)
		} else {
			dock.Add(a.plan(v))
		}
	}
	slot(dock, a.Slots.Composer)
	chat := div("chat-main", scroller, dock)
	if v.Toast != "" {
		if a.Slots.Toast != nil {
			chat.Add(a.Slots.Toast(v.Toast))
		} else {
			chat.Add(div("toast", t(v.Toast)))
		}
	}
	if v.TopCorner {
		chat.Attr = map[string]string{"data-has-top-corner": ""}
		corner := div("top-corner")
		if v.Update != "" {
			if a.Slots.UpdateToast != nil {
				corner.Add(a.Slots.UpdateToast(a.Chat, v.Update))
			} else {
				corner.Add(a.update(v))
			}
		}
		slot(corner, a.Slots.PanelToggle)
		chat.Add(corner)
	}
	app := div("app", chat)
	slot(app, a.Slots.Panel)
	if v.Celebration != nil {
		slot(app, a.Slots.Celebration)
	}
	root := div("", app)
	root.Attr = map[string]string{"id": "root"}
	html := el("html", "", el("body", "", root))
	html.Capture = func(e *ui.Event) {
		for _, capture := range a.Slots.Capture {
			if capture != nil {
				capture(e)
			}
			if e.Stopped {
				return
			}
		}
	}
	html.Handler = func(e *ui.Event) {
		if k, ok := e.Input.(term.KeyEvent); ok && e.Type == "keypress" && !e.PreventDefault {
			if k.Key == "escape" && a.Chat.Popover != "" {
				a.Chat.Popover = ""
				e.PreventDefault = true
			}
			if v.Auth != nil && len(k.Key) == 1 && k.Key[0] >= '1' && k.Key[0] <= '9' && !k.Mods.Ctrl && !k.Mods.Super && !k.Mods.Alt {
				e.PreventDefault = a.Chat.Handle(state.Key{Key: k.Key})
			}
		}
	}
	return html
}

func (a *App) follow(scroller *ui.Node) {
	// Scroll events arrive after ScrollBy but before descendants are offset
	// again. Save the marker in document coordinates during layout.
	var end, height int
	var zoom float64
	css := func(px float64) int { return int(math.Round(px / zoom)) }
	scroller.BeforeScroll = func(n *ui.Node) {
		zoom = layout.Zoom
		col := n.Kids[0]
		end = css(col.Kids[len(col.Kids)-1].Y - n.Y)
		height = css(n.H)
		// A scroll event can leave the user near the bottom without being
		// exactly at it. Follow on content or viewport changes, not on every
		// paint (which would undo small wheel movements).
		if !a.jump && a.lastRange == n.MaxScrollY && a.lastEnd == end && a.lastHeight == height && a.lastCount == len(a.Chat.Items) {
			return
		}
		a.lastEnd, a.lastHeight, a.jump = end, height, false
		a.lastCount = len(a.Chat.Items)
		a.lastRange = n.MaxScrollY
		user := -1
		for _, k := range col.Kids {
			if k.Cls == "user" {
				user = css(k.Y - n.Y)
			}
		}
		top := a.Chat.Scroll.Follow(a.Chat.State, css(n.ScrollY), height, end, user)
		if !a.Chat.Scroll.Away && top != css(n.ScrollY) {
			n.ScrollBy(0, float64(top)*zoom-n.ScrollY)
		}
	}
	scroller.Handler = func(e *ui.Event) {
		if e.Type == "scroll" && e.Target == e.Current && zoom > 0 {
			a.Chat.Scroll.Scrolled(css(e.Current.ScrollY), height, end)
		}
	}
}
