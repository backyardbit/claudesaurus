//go:build darwin && skia

// Package prompts owns native controls for permissions, elicitation and plans.
package prompts

import (
	"cmp"
	"math"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/tools"
)

// Keep one View per chat to retain input caret positions across updates.
type View struct {
	Chat     *state.Chat
	Markdown func(string) *ui.Node
	Controls *code.Controls
	carets   map[[2]string]*caret
}

func (v *View) markdown(id, text string) *ui.Node {
	var root *ui.Node
	if v.Markdown != nil {
		root = v.Markdown(text)
	} else {
		if v.Controls == nil {
			v.Controls = &code.Controls{Chat: v.Chat}
		}
		renderer := markdown.Renderer{Controls: v.Controls}
		root = renderer.Render(id, text, false)
		root.Walk(replaceDisc)
	}
	// The block engine collapses sibling margins only. Move the outer
	// markdown margins through the wrapper to its padded parent.
	for i, k := range root.Kids {
		switch k.Tag {
		case "ul", "ol", "p", "blockquote", "table":
		default:
			if k.Cls != "code-block" {
				continue
			}
		}
		if root.Inline == nil {
			root.Inline = map[string]string{}
		}
		if k.Inline == nil {
			k.Inline = map[string]string{}
		}
		if i == 0 {
			root.Inline["margin-top"] = "0.75rem"
			k.Inline["margin-top"] = "0"
		}
		if i == len(root.Kids)-1 {
			root.Inline["margin-bottom"] = "0.75rem"
			k.Inline["margin-bottom"] = "0"
		}
	}
	return root
}

// Blink paints unordered list discs as geometry outside the line box.
// Replace only the Markdown renderer's generated solid bullet.
type disc struct{}

func replaceDisc(li *ui.Node) {
	if li.Tag != "li" || li.Parent == nil || li.Parent.Tag != "ul" || len(li.Kids) == 0 {
		return
	}
	i := len(li.Kids) - 1
	mark := li.Kids[i]
	if mark.Tag == "span" && mark.Inline["position"] == "absolute" && len(mark.Kids) == 1 && mark.Kids[0].Text == "•" {
		li.Kids = li.Kids[:i]
		li.Content = disc{}
	}
}

func (disc) Paint(s paint.Canvas, li *ui.Node) {
	ascent, _ := li.S.FontMetrics()
	d := max(1, math.Round(ascent/3))
	height := layout.LU(layout.LURound(li.S.FontSize*layout.Zoom) * li.S.LineHeight)
	x := math.Round(li.X - 8*layout.Zoom - d)
	y := math.Round(li.Y + (height-d)/2)
	r := float32(d / 2)
	color := gfx.Color(li.S.Color.Float32())
	s.Oval(float32(x)+r, float32(y)+r, r, r, &color, nil)
}

func span(cls, s string) *ui.Node { return ui.El("span", cls, ui.Text(s)) }
func button(class string, act func(), kids ...*ui.Node) *ui.Node {
	n := ui.El("button", class, kids...)
	n.Attr = map[string]string{"type": "button"}
	n.Handler = func(e *ui.Event) {
		if e.Type == "click" {
			act()
		}
	}
	return n
}
func title(icon, text string) *ui.Node {
	return ui.El("div", "permission-title", tools.Icon(icon, 15, ""), span("", text))
}

func (v *View) Permission(p state.PermissionView) *ui.Node {
	n := ui.El("div", "permission", title("ShieldQuestion", p.Title))
	n.Key = p.RequestID
	if p.Proposal != "" {
		n.Add(ui.El("div", "permission-plan", v.markdown("permission:"+p.RequestID, p.Proposal)))
	}
	choose := func(id string) { p.Choose(v.Chat.State, id, v.Chat.Feedback[p.RequestID]) }
	if p.FeedbackHint != "" {
		n.Add(v.input(p.RequestID, "", " permission-feedback", "text", p.FeedbackHint, p.Feedback, func(s string) { v.Chat.Feedback[p.RequestID] = s }, func() {
			v.Chat.FeedbackKey(p, state.Key{Key: "Enter"})
		}))
	}
	opts := ui.El("div", "permission-options")
	for i, o := range p.Options {
		cls := "button"
		if p.Primary[i] {
			cls += " primary"
		}
		// As a flex item, the keycap paints its background as a block.
		key := ui.El("kbd", "", ui.Text(strconv.Itoa(i+1)))
		key.Inline = map[string]string{"display": "block"}
		b := button(cls, func() { choose(o.OptionID) }, key, ui.Text(" "+o.Name))
		b.Key = o.OptionID
		opts.Add(b)
	}
	return n.Add(opts)
}

func choice(f *state.Field, c state.Choice) *ui.Node {
	cls, icon := "question-choice", "Circle"
	if f.Multiple || f.Kind == "boolean" {
		icon = "Square"
	}
	if c.Selected {
		cls += " on"
		if icon == "Square" {
			icon = "SquareCheck"
		} else {
			icon = "CircleDot"
		}
	}
	label := span("question-choice-title", c.Title)
	if f.Kind == "choice" {
		label.Inline = map[string]string{"display": "block"}
		label = ui.El("span", "", label)
		if c.Description != "" {
			desc := span("dim", c.Description)
			desc.Inline = map[string]string{"display": "block"}
			label.Add(desc)
		}
	}
	b := button(cls, func() { f.Toggle(c.Value) }, tools.Icon(icon, 15, ""), label)
	b.Key = c.Value
	b.Attr["aria-pressed"] = strconv.FormatBool(c.Selected)
	return b
}

func (v *View) field(id string, f *state.Field, submit func()) *ui.Node {
	n := ui.El("div", "question-field")
	n.Key = f.Key
	if f.Kind != "boolean" && (f.Title != "" || f.Description != "") {
		label := ui.El("div", "question-label")
		if f.Title != "" {
			label.Add(span("question-header", f.Title))
		}
		if f.Kind == "choice" && f.Description != "" {
			label.Add(span("dim", f.Description))
		}
		n.Add(label)
	}
	switch f.Kind {
	case "choice":
		choices := ui.El("div", "question-choices")
		for _, c := range f.Choices {
			choices.Add(choice(f, c))
		}
		n.Add(choices)
		if f.Preview != "" {
			n.Add(ui.El("div", "question-preview", v.markdown("choice:"+id+":"+f.Key, f.Preview)))
		}
	case "boolean":
		n.Add(choice(f, state.Choice{Title: cmp.Or(f.Title, f.Key), Selected: len(f.Values) > 0}))
	default:
		kind := "text"
		if f.Secret {
			kind = "password"
		} else if f.Kind == "number" {
			kind = "number"
		}
		value := ""
		if len(f.Values) > 0 {
			value = f.Values[0]
		}
		in := v.input(id, f.Key, "", kind, f.Description, value, func(s string) { f.Set(s) }, submit)
		if f.Integer {
			in.Attr["step"] = "1"
		}
		n.Add(in)
	}
	return n
}
func (v *View) Question(f *state.Form) *ui.Node {
	icon := "MessageCircleQuestionMark"
	if f.Link {
		icon = "ExternalLink"
	}
	n := ui.El("div", "permission question", title(icon, f.Title))
	n.Key = f.ID
	opts := ui.El("div", "permission-options")
	action := func(label, action string) *ui.Node {
		cls := "button"
		if action == "accept" {
			cls += " primary"
		}
		return button(cls, func() { f.Respond(v.Chat.State, action) }, ui.Text(label))
	}
	if f.Link {
		n.Add(ui.El("div", "question-link", ui.Text(f.URL)))
		if f.Opened {
			agent := "The agent"
			if v.Chat.Agent != nil {
				agent = cmp.Or(v.Chat.Agent.Name, agent)
			}
			n.Add(ui.El("div", "dim", ui.Text("Finish in your browser. This closes once "+agent+" sees you're done.")))
			opts.Add(action("Dismiss", "cancel"))
		} else {
			opts.Add(action("Open in browser", "accept"), action("Not now", "decline"))
		}
	} else {
		for i := range f.Fields {
			n.Add(v.field(f.ID, &f.Fields[i], func() { f.Respond(v.Chat.State, "accept") }))
		}
		submit := action("Submit", "accept")
		if f.Blocked() {
			submit.Attr["disabled"] = ""
		}
		opts.Add(submit, action("Skip", "decline"))
	}
	return n.Add(opts)
}

func planCount(text string) *ui.Node {
	done, total, _ := strings.Cut(text, "/")
	return ui.El("span", "dim", ui.Text(done), ui.Text("/"), ui.Text(total))
}
func planIcon(status string) *ui.Node {
	switch status {
	case "completed":
		return tools.Icon("CircleCheck", 14, "plan-done")
	case "in_progress":
		return tools.Icon("CircleDashed", 14, "plan-active")
	default:
		return tools.Icon("Circle", 14, "dim")
	}
}
func (v *View) Plan(chat state.ChatView) *ui.Node {
	if len(chat.Plan) == 0 {
		return nil
	}
	status := "pending"
	for _, e := range chat.Plan {
		if e.Status == "in_progress" {
			status = e.Status
			break
		}
	}
	anchor := ui.El("div", "popover-anchor", button("chip plan", func() { v.Chat.TogglePopover("plan") }, planIcon(status), span("plan-current", chat.CurrentPlan), planCount(chat.PlanCount)))
	if chat.Popover == "plan" {
		list := ui.El("div", "plan-list")
		for _, e := range chat.Plan {
			icon := planIcon(e.Status)
			icon.Inline = map[string]string{"transform": "translateY(0.15rem)"}
			item := ui.El("div", "plan-entry "+e.Status, icon, span("", e.Content))
			item.Key = e.Content
			list.Add(item)
		}
		popover := ui.El("div", "popover right", ui.El("div", "menu-title", ui.Text("Todo")), list)
		popover.Content = paint.Layer(planLayer)
		anchor.Add(popover)
	}
	pill := ui.El("div", "plan-pill", anchor)
	pill.Content = paint.Layer(planLayer)
	return pill
}

// The chip sits over the scrolling timeline. Its popover casts a shadow
// onto that chip, so both surfaces composite from transparent pixels.
func planLayer(*ui.Node) bool { return true }

// Capture belongs on the page root so outside clicks and Escape also close the plan.
func (v *View) Capture(e *ui.Event) {
	if v.Chat.Popover != "plan" {
		return
	}
	if e.Type == "mousedown" {
		for n := e.Target; n != nil; n = n.Parent {
			if n.Cls == "plan-pill" {
				return
			}
		}
		v.Chat.Popover = ""
	}
	if k, ok := e.Input.(term.KeyEvent); ok && k.Kind != term.KeyRelease && k.Key == "escape" {
		v.Chat.Popover = ""
		e.Stopped, e.PreventDefault = true, true
	}
}
