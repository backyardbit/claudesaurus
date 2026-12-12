//go:build skia && darwin

// Package parity contains small native widget fixtures independent of the layout oracle.
package parity

import (
	"fmt"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"math"
)

type node = layout.Node

func el(p *node, tag, cls string) *node { n := layout.El(tag, cls); p.Add(n); return n }
func Build(env style.Env, open bool) *node {
	html := layout.El("html", "")
	body := el(html, "body", "")
	root := el(body, "div", "")
	root.Attr = map[string]string{"id": "root"}
	chat := el(el(root, "div", "app"), "div", "chat-main")
	col := el(el(chat, "div", "scroller"), "div", "column")
	w := el(col, "div", "welcome")
	dino := el(w, "svg", "dino standing-dino")
	dino.Replaced = true
	dino.Aspect = 59. / 39
	text := layout.Text
	el(w, "h1", "").Add(text("Claudesaurus"))
	el(w, "p", "mono dim").Add(text("~/work/my-app"))
	el(w, "p", "dim").Add(text("Claude Max"))
	hints := el(w, "p", "dim hints")
	key := func(s string) *node { return layout.El("kbd", "", text(s)) }
	hints.Add(key("/"), text(" commands · "), key("enter"), text(" send · "), key("shift"), text("+"), key("enter"), text(" "), text("new line · "), key("esc"), text(" stop · "), key("ctrl"), text("+"), key("q"), text(" quit"))
	el(col, "div", "")
	wrap := el(el(chat, "div", "dock"), "div", "composer-wrap")
	input := el(el(wrap, "div", "composer"), "div", "composer-input")
	ta := el(input, "textarea", "")
	send := el(input, "button", "send")
	send.Attr = map[string]string{"disabled": ""}
	icon(send, 16, "arrow-up", lucideArrowUp)
	status := el(wrap, "div", "composer-status")
	logo := el(el(el(status, "button", "status-button"), "span", "agent-mark"), "span", "agent-logo")
	logo.Content = &paint.Background{SVG: claudeLogo()}
	anchor := func() *node { return el(status, "div", "popover-anchor") }
	model := anchor()
	chip := el(model, "button", "status-button strong").Add(text("Opus 5.5"))
	chip.Hover = open
	effort, hue := "Medium", "183"
	if open {
		effort, hue = "High", "130"
		pop := el(model, "div", "popover left")
		el(pop, "div", "menu-title").Add(text("Model"))
		menu := el(pop, "div", "menu")
		for i, m := range [][2]string{{"Opus 5.5", "For complex work and everyday tasks"}, {"Fable 5.2", "For your toughest challenges"}, {"Sonnet 5.5", "Most efficient for simpler tasks"}, {"Haiku 5.5", "Fastest for quick answers"}} {
			item := el(menu, "button", "menu-item")
			check := el(item, "span", "menu-check")
			if i == 0 {
				icon(check, 13, "check", lucideCheck)
			}
			label := el(item, "span", "")
			el(label, "span", "menu-name").Add(text(m[0]))
			el(label, "span", "menu-description").Add(text(m[1]))
		}
	}
	el(anchor(), "button", "status-button effort").Add(text(effort)).Inline = map[string]string{"--effort-color": "oklch(0.66 0.17 " + hue + ")"}
	el(anchor(), "button", "status-button").Add(text("Manual"))
	icon(el(anchor(), "button", "status-button"), 13, "sliders-horizontal", lucideSlidersHorizontal)
	el(status, "span", "status-cwd mono").Add(text("~/work/my-app"))
	ctx := el(anchor(), "button", "status-button context")
	ring := el(ctx, "svg", "context-ring")
	ring.Replaced, ring.IW, ring.IH, ring.Aspect = true, 15, 15, 1
	track := el(ring, "circle", "context-ring-track")
	var fill *node
	if open {
		ctx.Inline = map[string]string{"--context-color": "var(--yellow)"}
		fill = el(ring, "circle", "context-ring-fill")
		el(ctx, "span", "context-percent").Add(text("76"), text("%"))
	}
	env.Apply(html)
	// Composer sizes the textarea from its scrollHeight.
	height := math.Round(ta.S.FontSize*ta.S.LineHeight + ta.S.Padding[0] + ta.S.Padding[2])
	ta.Inline = map[string]string{"height": fmt.Sprintf("%gpx", height)}
	ta.Content = &paint.Placeholder{Text: "Ask Claude anything", Color: ta.S.Placeholder}
	dino.Content = standingDino(dino)
	line := style.Color(track.Computed["stroke"])
	g := &paint.Shape{Kind: "g", Kids: []*paint.Shape{{Kind: "circle", Cx: 8, Cy: 8, R: 6.25, Stroke: &line, StrokeWidth: 2.25}}}
	if fill != nil {
		c := style.Color(fill.Computed["stroke"])
		g.Kids = append(g.Kids, &paint.Shape{Kind: "circle", Cx: 8, Cy: 8, R: 6.25, Stroke: &c, StrokeWidth: 2.25, Cap: 1, PathLength: 100, Dash: []float64{76, 100}})
	}
	ring.Content = &paint.SVG{ViewBox: [4]float64{0, 0, 16, 16}, Root: g}
	return html
}
