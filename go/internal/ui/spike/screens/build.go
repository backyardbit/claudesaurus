//go:build skia && darwin

package screens

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/paint"
)

type L = layout.Len

var (
	auto = layout.Len{}
	px   = layout.P
	pct  = layout.Pc
)

const rem = 15.0 // :root { font-size: 15px }

// el appends an element whose style starts inherited from its parent; rules then apply in
// cascade order.
func el(parent *layout.Node, tag, cls string, rules ...func(*layout.Style)) *layout.Node {
	n := &layout.Node{Tag: tag, Cls: cls, S: parent.S.Inherit()}
	if tag == "span" || tag == "kbd" || tag == "svg" || tag == "button" {
		n.S.Display = layout.Inline
	}
	if tag == "button" {
		// UA: button { display: inline-block; text-align: center }, then styles.css's reset.
		n.S.Display = layout.InlineBlock
		n.S.TextAlign = layout.TextCenter
	}
	for _, r := range rules {
		r(&n.S)
	}
	parent.Add(n)
	return n
}

func text(parent *layout.Node, t string) *layout.Node {
	n := &layout.Node{Tag: "#text", IsText: true, Text: t, S: parent.S.Inherit()}
	parent.Add(n)
	return n
}

type builder struct {
	th Theme
	f  Fonts
}

// page is html > body > #root > .app > .chat-main, with the scroller and the dock.
func (b *builder) page() (root, scroller, dock *layout.Node) {
	th := b.th
	root = &layout.Node{Tag: "body", S: layout.Style{
		Display: layout.Block, Opacity: 1, Shrink: 1, Margin: [4]layout.Len{px(0), px(0), px(0), px(0)},
		// :root { font-size: 15px } body { font-family: var(--sans); line-height: 1.55; color: var(--fg) }
		Face: b.f.Sans, FontSize: 15, Weight: 400, LineHeight: 1.55, Color: th.Fg,
	}}
	// :is(html, body, #root) { height: 100%; margin: 0 }  body { background: var(--bg) }
	root.S.Height = pct(100)
	root.S.Background = th.Bg
	app := el(el(root, "div", "", func(s *layout.Style) { s.Height = pct(100) }), "div", "app", func(s *layout.Style) {
		// .app
		s.Position = layout.Relative
		s.Display = layout.Flex
		s.Height = pct(100)
		s.Overflow = true
	})
	chat := el(app, "div", "chat-main", func(s *layout.Style) {
		// :is(.chat-main, …) { display: flex; flex-direction: column }  .chat-main
		s.Display, s.Column = layout.Flex, true
		s.Position = layout.Relative
		s.Grow, s.Shrink, s.Basis = 1, 1, pct(0)
		s.MinWidth, s.MinHeight = px(0), px(0)
	})
	scroller = el(chat, "div", "scroller", func(s *layout.Style) {
		// .scroller
		s.Position = layout.Relative
		s.Grow, s.Shrink, s.Basis = 1, 1, pct(0)
		s.MinHeight = px(0)
		s.Overflow = true
		s.Background = th.Bg
	})
	dock = el(chat, "div", "dock", func(s *layout.Style) {
		// .dock
		s.Position = layout.Relative
		s.MaxWidth = px(54 * rem)
		s.Width = pct(100)
		s.SetMargin(px(0), auto, px(0), auto)
		s.SetPadding(0, 1.5*rem, 0.9*rem, 1.5*rem)
	})
	return
}

func (b *builder) column(scroller *layout.Node) *layout.Node {
	return el(scroller, "div", "column", func(s *layout.Style) {
		// :is(.chat-main, .column, …) { display: flex; flex-direction: column }  .column
		s.Display, s.Column = layout.Flex, true
		s.MaxWidth = px(54 * rem)
		s.SetMargin(px(0), auto, px(0), auto)
		s.SetPadding(1*rem, 1.5*rem, 2*rem, 1.5*rem)
		s.Gap = 0.9 * rem
		s.MinHeight = pct(100)
	})
}

// welcome is App.tsx's empty-chat welcome.
func (b *builder) welcome(col *layout.Node) {
	th := b.th
	w := el(col, "div", "welcome", func(s *layout.Style) {
		// .welcome { margin: auto; text-align: center; padding-bottom: 4rem }
		s.SetMargin(auto, auto, auto, auto)
		s.TextAlign = layout.TextCenter
		s.Padding[2] = 4 * rem
	})
	dino := el(w, "svg", "dino standing-dino", func(s *layout.Style) {
		// .standing-dino { display: block; width: 6rem; margin: 0 auto }
		s.Display = layout.Block
		s.Width = px(6 * rem)
		s.SetMargin(px(0), auto, px(0), auto)
	})
	dino.Replaced, dino.Aspect, dino.Content = true, 59.0/39.0, standingDino(th)
	h1 := el(w, "h1", "", func(s *layout.Style) {
		// .welcome h1 { margin: 0.6rem 0 0.3rem; font-size: 1.5rem; font-weight: 650; letter-spacing: -0.01em }
		s.SetMargin(px(0.6*rem), px(0), px(0.3*rem), px(0))
		s.FontSize = 1.5 * rem
		s.Weight = 650
		s.LetterSpacing = -0.01 * 1.5 * rem
	})
	text(h1, "Claudesaurus")
	dim := func(s *layout.Style) { s.Color = th.Faint }                                     // .dim
	para := func(s *layout.Style) { s.SetMargin(px(0.15*rem), px(0), px(0.15*rem), px(0)) } // .welcome p
	mono := func(s *layout.Style) { s.Face = b.f.Mono }
	text(el(w, "p", "mono dim", para, mono, dim), "~/work/my-app")
	text(el(w, "p", "dim", para, dim), "Claude Max")
	hints := el(w, "p", "dim hints", para, dim, func(s *layout.Style) {
		// .welcome .hints { margin-top: 1.4rem; font-size: 0.85rem }
		s.Margin[0] = px(1.4 * rem)
		s.FontSize = 0.85 * rem
	})
	kbd := func(label string) {
		k := el(hints, "kbd", "", mono, func(s *layout.Style) {
			// kbd { font-size: 0.78em; padding: 0.05em 0.4em; border: 1px solid var(--line);
			//       border-bottom-width: 2px; border-radius: 5px; background: var(--well) }
			s.FontSize = s.FontSize * 0.78
			s.SetPadding(0.05*s.FontSize, 0.4*s.FontSize, 0.05*s.FontSize, 0.4*s.FontSize)
			s.SetBorder(1, th.Line)
			s.Border[2] = 2
			s.Radius = 5
			s.Background = th.Well
		})
		text(k, label)
	}
	kbd("/")
	text(hints, " commands · ")
	kbd("enter")
	text(hints, " send · ")
	kbd("shift")
	text(hints, "+")
	kbd("enter")
	text(hints, " ")
	text(hints, "new line · ")
	kbd("esc")
	text(hints, " stop · ")
	kbd("ctrl")
	text(hints, "+")
	kbd("q")
	text(hints, " quit")
	el(col, "div", "") // the scroll anchor after the turns
}

// State is what differs between the two golden states.
type State struct {
	Effort      string
	EffortHue   float64 // oklch hue of --effort-color
	ContextFrac float64 // 0 = unknown
	ModelOpen   bool    // the model chip's popover is open (and the chip hovered)
}

func (b *builder) composer(dock *layout.Node, st State) {
	th := b.th
	wrap := el(dock, "div", "composer-wrap", func(s *layout.Style) { s.Position = layout.Relative })
	comp := el(wrap, "div", "composer", func(s *layout.Style) {
		// .composer { border: 1px solid var(--line); border-radius: 1.5rem; background: var(--well);
		//             padding: 0.4rem 0.4rem 0.4rem 1.1rem }
		s.SetBorder(1, th.Line)
		s.Radius = 1.5 * rem
		s.Background = th.Well
		s.SetPadding(0.4*rem, 0.4*rem, 0.4*rem, 1.1*rem)
	})
	input := el(comp, "div", "composer-input", func(s *layout.Style) {
		// .composer-input { display: flex; align-items: flex-end; gap: 0.6rem }
		s.Display = layout.Flex
		s.AlignItems = layout.AlignEnd
		s.Gap = 0.6 * rem
	})
	ta := el(input, "textarea", "", func(s *layout.Style) {
		// .composer textarea { flex: 1; min-width: 0; padding: 0.25rem 0; line-height: 1.5 }
		// and Composer.tsx sizes it to its scrollHeight: one line.
		s.Display = layout.InlineBlock
		s.Grow, s.Shrink, s.Basis = 1, 1, pct(0)
		s.MinWidth = px(0)
		s.SetPadding(0.25*rem, 0, 0.25*rem, 0)
		s.LineHeight = 1.5
		s.Height = px(1.5*rem + 0.5*rem)
	})
	ta.Content = &paint.Placeholder{Text: "Ask Claude anything", Color: th.Faint}
	send := el(input, "button", "send", func(s *layout.Style) {
		// :is(…, .send) { display: inline-flex; align-items: center; flex-shrink: 0 }
		// .send { justify-content: center; width: 2rem; height: 2rem; border-radius: 50% }
		// .send:disabled { background: var(--mine); color: var(--mine-fg) }
		s.Display = layout.InlineFlex
		s.AlignItems = layout.AlignCenter
		s.Shrink = 0
		s.Justify = layout.JustifyCenter
		s.Width, s.Height = px(2*rem), px(2*rem)
		s.Radius, s.RadiusPct = 50, true
		s.Background = th.Mine
		s.Color = th.MineFg
	})
	icon(send, 16, lucideArrowUp)

	status := el(wrap, "div", "composer-status", func(s *layout.Style) {
		// .composer-status { display: flex; flex-wrap: wrap; align-items: center;
		//                    padding: 0.35rem 0.65rem 0; min-width: 0 }
		s.Display = layout.Flex
		s.Wrap = true
		s.AlignItems = layout.AlignCenter
		s.SetPadding(0.35*rem, 0.65*rem, 0, 0.65*rem)
		s.MinWidth = px(0)
	})
	statusButton := func(parent *layout.Node, cls string, rules ...func(*layout.Style)) *layout.Node {
		base := func(s *layout.Style) {
			// :is(.status-button, …) { display: inline-flex; align-items: center }
			// .status-button { gap: 0.3rem; height: 1.5rem; padding: 0 0.45rem; border-radius: 999px;
			//                  color: var(--muted); font-size: 0.8rem; white-space: nowrap }
			s.Display = layout.InlineFlex
			s.AlignItems = layout.AlignCenter
			s.Gap = 0.3 * rem
			s.Height = px(1.5 * rem)
			s.SetPadding(0, 0.45*rem, 0, 0.45*rem)
			s.Radius = 999
			s.Color = th.Muted
			s.FontSize = 0.8 * rem
			s.NoWrap = true
		}
		return el(parent, "button", cls, append([]func(*layout.Style){base}, rules...)...)
	}
	anchor := func() *layout.Node {
		return el(status, "div", "popover-anchor", func(s *layout.Style) {
			// .popover-anchor { position: relative; display: inline-flex; flex-shrink: 0 }
			// .composer-status .popover-anchor { position: static }
			s.Display = layout.InlineFlex
			s.Shrink = 0
		})
	}

	agent := statusButton(status, "status-button")
	mark := el(agent, "span", "agent-mark", func(s *layout.Style) {
		// .agent-mark { display: inline-grid; place-items: center; border-radius: 6px; color: var(--fg);
		//               font-size: 0.72rem; font-weight: 650; flex-shrink: 0 }
		// .status-button .agent-mark { width: auto; height: auto; background: none }
		s.Display = layout.InlineGrid
		s.Radius = 6
		s.Color = th.Fg
		s.FontSize = 0.72 * rem
		s.Weight = 650
		s.Shrink = 0
	})
	logo := el(mark, "span", "agent-logo", func(s *layout.Style) {
		// .agent-logo { display: block; width: 0.95rem; height: 0.95rem;
		//               background: var(--logo) center / contain no-repeat }
		s.Display = layout.Block
		s.Width, s.Height = px(0.95*rem), px(0.95*rem)
	})
	logo.Content = &paint.Background{SVG: claudeLogo()}

	model := anchor()
	chip := statusButton(model, "status-button strong", func(s *layout.Style) {
		s.Color = th.Fg // .status-button.strong
		if st.ModelOpen {
			s.Background = th.Hover // .status-button:hover
		}
	})
	text(chip, "Opus 5.5")
	if st.ModelOpen {
		b.modelPopover(model)
	}

	effort := css.OKLCH(0.66, 0.17, st.EffortHue, 1)
	text(statusButton(anchor(), "status-button effort", func(s *layout.Style) {
		s.Color = css.Mix(effort, 0.8, th.Fg) // .status-button.effort
	}), st.Effort)
	text(statusButton(anchor(), "status-button"), "Manual")
	icon(statusButton(anchor(), "status-button"), 13, lucideSlidersHorizontal)

	text(el(status, "span", "status-cwd mono", func(s *layout.Style) {
		// .status-cwd { flex: 1 1 0; min-width: 0; padding: 0 0.45rem; color: var(--faint);
		//               font-size: 0.76rem; text-align: right; overflow: hidden; white-space: nowrap }
		s.Face = b.f.Mono
		s.Grow, s.Shrink, s.Basis = 1, 1, px(0)
		s.MinWidth = px(0)
		s.SetPadding(0, 0.45*rem, 0, 0.45*rem)
		s.Color = th.Faint
		s.FontSize = 0.76 * rem
		s.TextAlign = layout.TextRight
		s.Overflow = true
		s.NoWrap = true
	}), "~/work/my-app")

	ctxColor := th.Muted
	if st.ContextFrac >= 0.9 {
		ctxColor = th.Red
	} else if st.ContextFrac >= 0.75 {
		ctxColor = th.Yellow
	}
	ctx := statusButton(anchor(), "status-button context", func(s *layout.Style) { s.Features = "tnum" })
	ring := el(ctx, "svg", "context-ring", func(s *layout.Style) {
		// .context-ring { transform: rotate(-90deg); fill: none; stroke-width: 2.25; flex-shrink: 0 }
		s.RotateDeg = -90
		s.Shrink = 0
	})
	ring.Replaced, ring.IW, ring.IH, ring.Aspect = true, 15, 15, 1
	track := &paint.Shape{Kind: "circle", Cx: 8, Cy: 8, R: 6.25, Stroke: &th.Line, StrokeWidth: 2.25}
	svg := &paint.SVG{ViewBox: [4]float64{0, 0, 16, 16}, Root: &paint.Shape{Kind: "g", Kids: []*paint.Shape{track}}}
	if st.ContextFrac > 0 {
		c := ctxColor
		svg.Root.Kids = append(svg.Root.Kids, &paint.Shape{Kind: "circle", Cx: 8, Cy: 8, R: 6.25, Stroke: &c,
			StrokeWidth: 2.25, Cap: 1, PathLength: 100, Dash: []float64{max(st.ContextFrac*100, 2), 100}})
		pc := el(ctx, "span", "context-percent", func(s *layout.Style) {
			// .context-percent { color: color-mix(in oklab, var(--context-color) 70%, var(--fg)); font-size: 0.8rem }
			s.Color = css.Mix(ctxColor, 0.7, th.Fg)
			s.FontSize = 0.8 * rem
		})
		text(pc, itoa(int(st.ContextFrac*100+0.5)))
		text(pc, "%")
	}
	ring.Content = svg
}

func (b *builder) modelPopover(anchor *layout.Node) {
	th := b.th
	pop := el(anchor, "div", "popover left", func(s *layout.Style) {
		// :is(.popover, .command-menu) { position: absolute; bottom: calc(100% + 0.45rem); z-index: 20;
		//   min-width: 15rem; max-width: min(26rem, 80vw); max-height: min(24rem, 60vh); overflow-y: auto;
		//   border: 1px solid var(--line); border-radius: 12px; background: var(--well);
		//   box-shadow: 0 8px 28px color-mix(in oklab, black 16%, transparent); padding: 0.3rem }
		// .popover.left { left: 0 }
		s.Position = layout.Absolute
		s.Bottom, s.BottomPlus = pct(100), 0.45*rem
		s.ZIndex = 20
		s.MinWidth = px(15 * rem)
		s.MaxWidth = px(min(26*rem, 0.8*800))
		s.MaxHeight = px(min(24*rem, 0.6*600))
		s.Overflow = true
		s.SetBorder(1, th.Line)
		s.Radius = 12
		s.Background = th.Well
		s.Shadows = []layout.Shadow{{X: 0, Y: 8, Blur: 28, Color: css.Mix(css.Black, 0.16, css.Transparent)}}
		s.SetPadding(0.3*rem, 0.3*rem, 0.3*rem, 0.3*rem)
		s.Left = px(0)
	})
	text(el(pop, "div", "menu-title", func(s *layout.Style) {
		// .menu-title { padding: 0.3rem 0.6rem 0.2rem; font-size: 0.75rem; color: var(--faint) }
		s.SetPadding(0.3*rem, 0.6*rem, 0.2*rem, 0.6*rem)
		s.FontSize = 0.75 * rem
		s.Color = th.Faint
	}), "Model")
	menu := el(pop, "div", "menu")
	for i, m := range [][2]string{
		{"Opus 5.5", "For complex work and everyday tasks"},
		{"Fable 5.2", "For your toughest challenges"},
		{"Sonnet 5.5", "Most efficient for simpler tasks"},
		{"Haiku 5.5", "Fastest for quick answers"},
	} {
		item := el(menu, "button", "menu-item", func(s *layout.Style) {
			// .menu-item { display: flex; align-items: baseline; gap: 0.5rem; width: 100%;
			//              padding: 0.35rem 0.6rem; border-radius: 8px; text-align: left; font-size: 0.88rem }
			s.Display = layout.Flex
			s.AlignItems = layout.AlignBaseline
			s.Gap = 0.5 * rem
			s.Width = pct(100)
			s.SetPadding(0.35*rem, 0.6*rem, 0.35*rem, 0.6*rem)
			s.Radius = 8
			s.TextAlign = layout.TextStart
			s.FontSize = 0.88 * rem
		})
		check := el(item, "span", "menu-check", func(s *layout.Style) {
			// .menu-check { width: 0.9rem; align-self: center; display: inline-flex; flex-shrink: 0 }
			s.Width = px(0.9 * rem)
			s.AlignSelf = layout.AlignCenter
			s.Display = layout.InlineFlex
			s.Shrink = 0
		})
		if i == 0 {
			icon(check, 13, lucideCheck)
		}
		body := el(item, "span", "")
		text(el(body, "span", "menu-name", func(s *layout.Style) {
			s.Display = layout.Block // .menu-name { display: block; white-space: nowrap }
			s.NoWrap = true
		}), m[0])
		text(el(body, "span", "menu-description", func(s *layout.Style) {
			// .menu-description { display: block; color: var(--muted); font-size: 0.8rem }
			s.Display = layout.Block
			s.Color = th.Muted
			s.FontSize = 0.8 * rem
		}), m[1])
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	s := ""
	for v > 0 {
		s = string(rune('0'+v%10)) + s
		v /= 10
	}
	return s
}

// Build makes a state's tree.
func Build(th Theme, f Fonts, st State) *layout.Node {
	b := &builder{th, f}
	root, scroller, dock := b.page()
	b.welcome(b.column(scroller))
	b.composer(dock, st)
	return root
}

// WelcomeLight is the welcome-light golden: the dev mock's empty chat.
var WelcomeLight = State{Effort: "Medium", EffortHue: 183}

// ChipModel is the chip-model golden: the agents fixture, with the model chip's popover open.
var ChipModel = State{Effort: "High", EffortHue: 130, ContextFrac: 0.76, ModelOpen: true}
