//go:build darwin && skia

package composer

import (
	"cmp"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

func (w *Widget) status(v state.ConfigView) *node {
	c := w.chat
	row := div("composer-status")
	row.Key = "status"
	if a := c.Agent; a != nil {
		b := button("status-button", a.Name+": switch agent (/agent)", func() { c.Composer.Edit(c.State, "/agent "); w.Focus() }, mark(a.ID, a.Name))
		b.Attr["aria-label"] = "Switch agent"
		row.Add(b)
	}
	for _, group := range [][]state.Chip{v.Models, v.Primary} {
		for _, chip := range group {
			if chip.Category == "thought_level" {
				w.effort(row, chip)
				continue
			}
			w.popover(row, chip.ID, "status-button"+flag(chip.Category == "model", "strong"), chip.Name, nil, func(pop *node) {
				list := div("menu")
				pop.Add(div("menu-title", text(chip.Name)), list)
				for _, o := range chip.Options {
					check := el("span", "menu-check")
					if o.Selected {
						check.Add(icon("check", 13))
					}
					label := el("span", "", span("menu-name", o.Label))
					if o.Description != "" {
						label.Add(span("menu-description", o.Description))
					}
					list.Add(button("menu-item", "", func() { c.SetConfig(chip.ID, o.Value); c.Popover = ""; w.Focus() }, check, label))
				}
			}, text(chip.Label))
		}
	}
	if len(v.Rest) > 0 {
		w.popover(row, "@settings", "status-button", "More settings", nil, func(pop *node) {
			settings := div("settings")
			pop.Add(settings)
			for _, chip := range v.Rest {
				seg := div("segmented" + flag(len(chip.Options) == 0 || !chip.Options[0].Value.IsBool, "wrap"))
				// The block title is followed by an inline formatting context.
				options := el("anon", "", seg)
				options.Key = "options"
				settings.Add(div("setting", div("setting-name", text(chip.Name)), options))
				for _, o := range chip.Options {
					cls := ""
					if o.Selected {
						cls = "active"
					}
					seg.Add(button(cls, "", func() { c.SetConfig(chip.ID, o.Value) }, text(o.Label)))
				}
			}
		}, icon("sliders-horizontal", 13))
	}
	cwd := el("span", "status-cwd mono")
	if c.Session != nil {
		cwd.Add(text(state.ShortPath(c.Session.Cwd)))
		cwd.Attr = attrs{"title": c.Session.Cwd}
	}
	row.Add(cwd)
	w.context(row, v.Context)
	return row
}

func (w *Widget) popover(row *node, id, cls, title string, vars attrs, build func(*node), kids ...*node) {
	c := w.chat
	b := el("button", cls, kids...)
	b.Attr = attrs{"title": title, "type": "button"}
	b.Handler = func(e *ui.Event) {
		if e.Type != "click" {
			return
		}
		if c.Popover == id {
			c.Popover = ""
		} else {
			c.Popover = id
			w.sliderFocus = cls == "status-button effort"
			_, w.sliderPointer = e.Input.(term.MouseEvent)
		}
	}
	b.Inline = vars
	anchor := div("popover-anchor", b)
	anchor.Key = "popover-" + id
	row.Add(anchor)
	if c.Popover == id {
		align := "left"
		if id == "@context" {
			align = "right"
		}
		pop := div("popover " + align)
		anchor.Add(pop)
		build(pop)
	}
}

func (w *Widget) context(row *node, v state.Context) {
	vars := attrs{"--context-color": "var(--" + v.Tone + ")", "--context-fraction": fmt.Sprint(v.Fraction)}
	svg := el("svg", "context-ring")
	svg.Replaced, svg.IW, svg.IH, svg.Aspect = true, 15, 15, 1
	group := &paint.Shape{Kind: "g"}
	circle := func(cls string) *node {
		n := el("circle", "context-ring-"+cls)
		svg.Add(n)
		group.Kids = append(group.Kids, &paint.Shape{Kind: "circle", Cx: 8, Cy: 8, R: 6.25, UseStyle: true, PathLength: 100})
		return n
	}
	circle("track")
	if v.Ring > 0 {
		circle("fill").Inline = attrs{"stroke-dasharray": fmt.Sprint(v.Ring) + " 100"}
	}
	svg.Content = &paint.SVG{ViewBox: [4]float64{0, 0, 16, 16}, Root: group}
	kids := []*node{svg}
	pct := strconv.Itoa(v.Percent)
	if v.Known {
		kids = append(kids, el("span", "context-percent", text(pct), text("%")))
	}
	w.popover(row, "@context", "status-button context", "", vars, func(pop *node) {
		heading := div("context-heading", span("", "Context window"))
		figures := div("context-figures")
		if v.Known {
			heading.Add(el("span", "context-percent-strong", text(pct), text("% full")))
			figures.Add(el("span", "", el("strong", "", text(v.Used)), text(" used")), el("span", "", text(v.Left), text(" left of"), text(" "), text(v.Size)))
		} else {
			figures.Add(text(v.Hint))
		}
		panel := div("context-panel", heading, div("context-meter", div("context-meter-fill")), figures)
		panel.Inline = vars
		pop.Add(panel)
	}, kids...)
}

func (w *Widget) effort(row *node, v state.Chip) {
	if v.Index < 0 || v.Index >= len(v.Options) {
		return
	}
	f := v.Options[v.Index].Fraction
	vars := attrs{"--effort-color": cmp.Or(v.Color, "var(--faint)"), "--effort-fraction": fmt.Sprint(f)}
	w.popover(row, v.ID, "status-button effort", v.Name, vars, func(pop *node) {
		slider := div("effort-slider", div("effort-rail", div("effort-fill")))
		panel := div("effort-panel", div("effort-heading", span("", v.Name), span("effort-name", v.Label)), slider)
		panel.Inline = vars
		pop.Add(panel)
		for i, o := range v.Options {
			dot := el("span", "effort-dot"+flag(i < v.Index, "passed"))
			dot.Inline = attrs{"--stop": fmt.Sprint(o.Fraction)}
			slider.Add(dot)
		}
		input := el("input", "")
		slider.Add(input)
		last := len(v.Options) - 1
		input.Attr = attrs{"type": "range", "min": "0", "max": strconv.Itoa(last), "step": "1", "value": strconv.Itoa(v.Index), "aria-label": v.Name, "aria-valuetext": v.Label}
		if w.sliderFocus {
			input.Attr["autofocus"] = ""
			w.sliderFocus = false
		}
		input.Content = thumb(f)
		input.Handler = func(e *ui.Event) {
			// Programmatic focus from a pointer-opened popover keeps
			// the range active without a keyboard focus indicator.
			if e.Type == "focus" && w.sliderPointer {
				e.Current.FocusVisible = false
				w.sliderPointer = false
			}
			next := v.Index
			switch k := e.Input.(type) {
			case term.MouseEvent:
				if e.Type == "mousedown" {
					w.sliding = true
				}
				if e.Type == "mouseup" {
					w.sliding = false
				}
				if !w.sliding {
					return
				}
				pad := 10 * layout.Zoom
				next = int(math.Round((float64(k.X) - e.Current.X - pad) / max(1, e.Current.W-2*pad) * float64(last)))
			case term.KeyEvent:
				if k.Kind == term.KeyRelease {
					return
				}
				switch k.Key {
				case "left", "down":
					next--
				case "right", "up":
					next++
				case "home":
					next = 0
				case "end":
					next = last
				default:
					return
				}
				e.PreventDefault = true
			}
			next = min(last, max(0, next))
			if next != v.Index {
				w.chat.Effort.Move(w.chat.State, v.ID, next)
				w.scheduleEffort(250 * time.Millisecond)
			}
		}
	}, text(v.Label))
}

// Tick even when a stationary UI would otherwise have no frames. State
// owns the debounce and the deadline for an unacknowledged change.
func (w *Widget) scheduleEffort(delay time.Duration) {
	if w.schedule == nil || w.closed {
		return
	}
	if w.commit != nil {
		w.commit.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		w.schedule(func() {
			if w.closed || timer != w.commit {
				return
			}
			w.chat.Effort.Tick(w.chat.State)
			if w.chat.Effort.ID != "" {
				w.scheduleEffort(3 * time.Second)
			}
		})
	})
	w.commit = timer
}

type thumb float64

func (t thumb) Paint(c paint.Canvas, n *node) {
	z := layout.Zoom
	x := n.X + 10*z + (n.W-20*z)*float64(t)
	y := n.Y + n.H/2
	x, y = math.Round(x), math.Round(y)
	color := style.Color(n.Vars["--effort-color"])
	if color.A == 0 {
		color = n.S.Color
	}
	ring := color
	r := 11.
	if n.FocusVisible {
		ring.A *= 0.4
		r = 13
	}
	circle := func(radius float64) (gfx.Rect, gfx.Radii) {
		d := float32(radius * z)
		return gfx.Rect{float32(x) - d, float32(y) - d, 2 * d, 2 * d}, gfx.Uniform(d)
	}
	outer, outerRadius := circle(10)
	inner, innerRadius := circle(7)
	shadow, shadowRadius := circle(r)
	c.Save()
	clip, clipRadius := circle(10 - 1/z)
	c.ClipRRect(clip, clipRadius, true, true)
	c.FillRRect(shadow, shadowRadius, gfx.Color(ring.Float32()), true)
	c.Restore()
	bg, bgRadius := circle(8.5)
	c.FillRRect(bg, bgRadius, gfx.Color(color.Float32()), true)
	c.FillDRRect(outer, outerRadius, inner, innerRadius, gfx.Color(style.Color(n.Vars["--well"]).Float32()), true)
}
