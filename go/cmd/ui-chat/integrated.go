//go:build darwin && skia && native

package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/fixture"
	"github.com/backyardbit/claudesaurus/go/internal/page/native"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

// Incoming messages from src/ui/mock.ts, timestamped in milliseconds from
// ready or prompt dispatch. Explicit golden fixtures use fixture.LoadChat.
//
//go:embed bridge.json
var recorded []byte

type scenario struct {
	PreviewClock                             bool
	Name, Page, Query, Fixture, PR, Projects string
	Viewport                                 struct{ Width, Height int }
	Steps                                    []struct {
		Run                                                 int64
		Type, Press, Click, HasText, Scroll, ScrollIntoView string
		Top                                                 any
		ScrollTop                                           *float64
		At                                                  struct{ X, Y int }
		Nth                                                 int
		Paste                                               *p.PromptImage
	}
}

func scenarios() []scenario {
	var v struct{ States []scenario }
	must(json.Unmarshal(read("../spec/golden/states.json"), &v))
	var actions map[string]scenario
	must(json.Unmarshal(read("../spec/golden/manifest.json"), &actions))
	for i, s := range v.States {
		if m, ok := actions[s.Name]; ok {
			v.States[i].Steps = m.Steps
		}
	}
	return v.States
}
func goldenNames() []string {
	var names []string
	for _, s := range scenarios() {
		names = append(names, s.Name)
	}
	return names
}
func sweep(dir string, env style.Env) {
	for _, s := range scenarios() {
		if filter := os.Getenv("UI_STATE"); filter != "" && !strings.Contains(","+filter+",", ","+s.Name+",") {
			continue
		}
		file := filepath.Join(dir, s.Name)
		var dump struct{ Root *oracle }
		path := file + ".json"
		if _, err := os.Stat(path); err != nil {
			path = file + ".png.json"
		}
		must(json.Unmarshal(read(path), &dump))
		s.run(env, func(root *ui.Node, got *image.NRGBA) { measure(file+".png", s.Name, root, dump.Root, got, nil) })
	}
}

const fixtures = "../spec/golden/fixtures"

// The fixture bridge replaces Math.random with Mulberry32. Two bootstrap
// draws and Working's word selection precede the first celebration volley.
func fixtureRandom() func() float64 {
	seed := uint32(0x5eed)
	return func() float64 {
		seed += 0x6d2b79f5
		x := seed
		x = (x ^ (x >> 15)) * (x | 1)
		x ^= x + (x^(x>>7))*(x|61)
		return float64(x^(x>>14)) / (1 << 32)
	}
}

var epoch = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func (s scenario) run(env style.Env, check func(*ui.Node, *image.NRGBA)) {
	w, h := s.Viewport.Width, s.Viewport.Height
	if w == 0 {
		w, h = 800, 600
	}
	env.Dark = strings.Contains(s.Query, "dark")
	scene := ui.Scene{Zoom: 2, Env: env}
	defer scene.Close()
	var pending []func()
	wake := make(chan struct{}, 1)
	bridge := native.Bridge{Redraw: func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}}
	if s.PR != "" {
		pr, err := fixture.LoadPR(fixtures, s.PR)
		must(err)
		bridge.Typed = func(ch string, reply func(any, error), values ...any) {
			var args []json.RawMessage
			for _, v := range values {
				raw, err := p.Marshal(v)
				must(err)
				args = append(args, raw)
			}
			res, err := pr.Answer(args, epoch)
			if err != fixture.ErrPending {
				pending = append(pending, func() { reply(res, err) })
			}
		}
	}
	if s.Projects != "" {
		var calls map[string]any
		must(json.Unmarshal(read(filepath.Join(fixtures, s.Projects+".json")), &calls))
		bridge.Typed = func(ch string, reply func(any, error), values ...any) {
			key := values[0].(string)
			if key == "call" {
				key = values[1].(string)
			}
			value, ok := calls[key]
			if ok {
				pending = append(pending, func() { reply(value, nil) })
			}
		}
	}
	d := native.Compose(page.Options{HTML: s.Page + "/index.html"}, bridge).(*native.Document)
	defer d.Close()
	d.Attach(&scene)
	var partyTick, partyMS int64
	if strings.HasPrefix(s.Name, "celebration-") {
		random := fixtureRandom()
		for range 3 {
			random()
		}
		d.ReplayAnimation(func() float64 { return float64(partyTick) / 30 }, random)
	}
	d.Viewport(w, h, env.Dark)
	now := epoch.UnixMilli()
	clock := func() int64 { return now }
	if d.PR != nil {
		d.PR.Now = clock
	}
	if d.Projects != nil {
		d.Projects.Page.Now = clock
	}
	c := d.Chat
	var data map[string][][2]json.RawMessage
	must(json.Unmarshal(recorded, &data))
	var f *fixture.Chat
	load := func(steps []fixture.Step) {
		for _, step := range steps {
			now += step.Delay.Milliseconds()
			// Resolving through a map sorts tool input keys, changing
			// JSON.stringify output. Keep untimed messages in wire order.
			msg := step.Message
			if bytes.Contains(msg, []byte(`"$now"`)) || bytes.Contains(msg, []byte(`"$iso"`)) {
				msg = fixture.Resolve(msg, epoch)
			}
			d.Post(page.ChannelMain, msg)
		}
	}
	var got *image.NRGBA
	var pointer *term.MouseEvent
	draw := func() {
		for {
			for len(pending) > 0 {
				batch := pending
				pending = nil
				for _, fn := range batch {
					fn()
				}
			}
			root := d.Tree()
			scene.Update(root)
			// Match capture.mjs caret: "hide". Keep keyboard focus on the editor.
			if n := scene.Input.Focused; n != nil && n.Tag == "textarea" {
				n.Focus = false
			}
			// Let CSS transitions settle, as capture.mjs does after each step.
			_, _, _, err := scene.Frame(w*2, h*2, time.UnixMilli(now))
			must(err)
			// A stationary pointer can change targets after a fold or scroll.
			if pointer != nil && scene.Handle(*pointer) {
				_, _, _, err = scene.Frame(w*2, h*2, time.UnixMilli(now))
				must(err)
			}
			frame, _, _, err := scene.Frame(w*2, h*2, time.UnixMilli(now+400))
			must(err)
			d.AfterFrame()
			if len(pending) > 0 {
				continue
			}
			got = image.NewNRGBA(image.Rect(0, 0, w*2, h*2))
			for i := 0; i < len(frame.Pix); i += 4 {
				got.Pix[i], got.Pix[i+1], got.Pix[i+2], got.Pix[i+3] = frame.Pix[i+2], frame.Pix[i+1], frame.Pix[i], frame.Pix[i+3]
			}
			break
		}
	}
	play := func(name string, limit int64) {
		start := now
		for _, pair := range data[name] {
			var ms int64
			must(json.Unmarshal(pair[0], &ms))
			if ms > limit {
				break
			}
			now = start + ms
			d.Post(page.ChannelMain, pair[1])
		}
		now = start + limit
	}
	if c != nil {
		c.Now = clock
		switch {
		case s.Fixture != "":
			var err error
			f, err = fixture.LoadChat(fixtures, s.Fixture)
			must(err)
			load(f.Messages)
			now = max(now, epoch.UnixMilli()+s.Steps[0].Run+800)
		case strings.Contains(s.Query, "empty"):
			play("session", 0)
			if strings.Contains(s.Query, "update") {
				c.Apply(p.MainUpdateReady{Version: "0.4.0"})
			}
		default:
			// Chromium runs a 400 ms settle on either side of run. Its
			// timer chain has not fired the 4300 ms permission close yet.
			limit := s.Steps[0].Run + 799
			if s.Name == "plan-popover" {
				limit += 800
			}
			play("script", limit)
			if s.PreviewClock {
				// In the native harness the final Markdown is available before
				// mounting. Prepend the same script the browser bridge inserts
				// in srcdoc, keeping the original fence and canvas code intact.
				clock := string(read(filepath.Join(fixtures, "preview-clock.html")))
				const fence = "```html\n"
				found := false
				for i := range c.Items {
					item := &c.Items[i]
					if strings.Contains(item.Text, fence) {
						item.Text = strings.Replace(item.Text, fence, fence+clock, 1)
						found = true
					}
				}
				if !found {
					panic("missing conversation HTML fence")
				}
			}
			if c.Running && c.TurnStartedAt != nil {
				// Working mounts on the first settle (80 ms) and samples
				// Date.now at 12 Hz. The screenshot falls between callbacks.
				d.ReplayAnimation(func() float64 {
					const hz = 12
					tick := (now - epoch.UnixMilli() - 80) * hz / 1000
					return float64(80+tick*1000/hz) / 1000
				}, nil)
			}
		}
		c.Word = 24
	}
	settle := func(limit time.Duration) {
		deadline := time.NewTimer(limit)
		defer deadline.Stop()
		quiet := time.NewTimer(1100 * time.Millisecond)
		defer quiet.Stop()
		for {
			select {
			case <-deadline.C:
				return
			case <-quiet.C:
				return
			case <-wake:
				draw()
				quiet.Reset(400 * time.Millisecond)
			}
		}
	}
	draw()
	// Chromium lets previews measure before scripted clicks and scrolling.
	// Once a preview is offscreen, the media slot suspends its height updates.
	if len(s.Steps) > 1 && target(scene.Root, ".html-frame", "", 0) != nil {
		settle(1500 * time.Millisecond)
	}
	var panelStart int64
	for i, step := range s.Steps {
		if step.ScrollTop != nil && c != nil {
			sc := find(scene.Root, "scroller")
			sc.ScrollBy(0, *step.ScrollTop*2-sc.ScrollY)
			sc.Handler(&ui.Event{Type: "scroll", Current: sc, Target: sc})
		}
		// page-demo settles once after scrolling a click target into view,
		// before dispatching the click and settling again.
		if f != nil && step.Click != "" {
			now += 400
		}
		stepStart := now
		if i > 0 && f != nil {
			now += step.Run + 400
		}
		switch {
		case step.Paste != nil:
			d.Composer.PasteImages([]p.PromptImage{*step.Paste})
		case step.Type != "":
			c.Composer.Edit(c.State, step.Type)
			if f != nil && strings.HasPrefix(step.Type, "/agent") {
				load(f.Replies["listAgents"])
			}
			if step.Type == "/resume " {
				play("resume", 0)
			}
		case step.Press != "":
			c.Handle(state.Key{Key: step.Press})
			if step.Press == "Enter" && f == nil {
				start := now
				play(s.Steps[i-1].Type, 1300)
				if c.Celebration != nil {
					// The bridge mounts the overlay on the first 100 ms settle
					// tick after the event. Enter itself settles for 400 ms.
					partyMS = start + 400 - (c.Celebration.ID + 100)
				}
			}
		case step.Click != "":
			switch {
			case s.Page == "pr":
				v := d.PR.Page
				switch {
				case step.HasText != "":
					v.ShowTab(strings.ToLower(step.HasText))
				case strings.Contains(step.Click, "actions"):
					d.PR.Menu = "actions"
				case strings.Contains(step.Click, "Split"):
					v.Mode = "split"
				default:
					for _, file := range v.View().Files {
						if file.Name == "src/parser.ts" {
							v.ToggleFile(file.Key)
						}
					}
				}
			case strings.HasPrefix(s.Name, "chip-"):
				for _, kind := range []term.MouseKind{term.MouseMove, term.MouseDown, term.MouseUp} {
					scene.Handle(term.MouseEvent{Kind: kind, X: step.At.X * 2, Y: step.At.Y * 2, Button: term.ButtonLeft})
				}
				if c.Popover == "" {
					panic("chip not activated: " + s.Name)
				}
			default:
				n := target(scene.Root, step.Click, step.HasText, step.Nth)
				if n == nil || n.Handler == nil {
					fmt.Fprintln(os.Stderr, s.Name, "missing click", step.Click)
					continue
				}
				if step.At.X != 0 || step.At.Y != 0 {
					pointer = &term.MouseEvent{Kind: term.MouseMove, X: step.At.X * 2, Y: step.At.Y * 2}
				}
				n.Handler(&ui.Event{Type: "click", Target: n, Current: n})
			}
		case step.Scroll != "" || step.ScrollIntoView != "":
			sc := find(scene.Root, "scroller")
			top, _ := step.Top.(float64)
			top *= 2
			if step.Top == "bottom" {
				top = 1e7
			}
			if step.ScrollIntoView != "" {
				n := target(scene.Root, step.ScrollIntoView, "", 0)
				if n == nil && step.ScrollIntoView == ".svg-preview" {
					n = target(scene.Root, ".code-block", "", 1)
				}
				if n == nil {
					fmt.Fprintln(os.Stderr, s.Name, "missing scroll", step.ScrollIntoView)
					continue
				}
				top = n.Y - sc.Y + sc.ScrollY
			}
			sc.ScrollBy(0, top-sc.ScrollY)
			sc.Handler(&ui.Event{Type: "scroll", Current: sc, Target: sc})
		case i > 0 && strings.HasPrefix(s.Name, "celebration-") && step.Run > 0:
			// Step the simulation on exact 30 Hz boundaries across captures.
			partyMS += step.Run + 400
			for partyTick < partyMS*30/1000 {
				partyTick++
				d.Tree()
			}
			now = c.Celebration.ID + 100 + partyMS
		default:
			if f == nil || i == 0 {
				continue
			}
		}
		if f != nil {
			// SidePanel.useNow samples on opening and then at whole seconds.
			// The click precedes the 400 ms settle in capture.mjs.
			if c.SidePanelOpen && panelStart == 0 {
				panelStart = stepStart
			}
			if !c.SidePanelOpen {
				panelStart = 0
			}
			if panelStart != 0 {
				c.Now = func() int64 { return panelStart + (now-panelStart)/1000*1000 }
			} else {
				c.Now = clock
			}
		}
		draw()
		// Intent-based PR clicks bypass the mouse. Re-hit-test at the recorded
		// pointer position after the new document has been laid out.
		if step.Click != "" && (s.Page == "pr" || strings.HasPrefix(s.Name, "side-panel-pr")) && (step.At.X != 0 || step.At.Y != 0) {
			scene.Handle(term.MouseEvent{Kind: term.MouseMove, X: step.At.X * 2, Y: step.At.Y * 2})
			draw()
		}
	}
	// Wait for offscreen browser frames and automatic height changes.
	if target(scene.Root, ".html-frame", "", 0) != nil ||
		target(scene.Root, ".bubble img", "", 0) != nil ||
		target(scene.Root, ".svg-preview img", "", 0) != nil {
		settle(4 * time.Second)
	}
	if dir := os.Getenv("UI_OUTPUT"); dir != "" {
		f, err := os.Create(filepath.Join(dir, s.Name+".png"))
		must(err)
		must(png.Encode(f, got))
		must(f.Close())
	}
	if os.Getenv("UI_LAYOUT") != "" {
		fmt.Println("STATE", s.Name)
		scene.Root.Walk(func(n *ui.Node) {
			if !n.IsText {
				fmt.Printf("box %s %s %g %g %g %g scroll=%g/%g\n", n.Tag, n.Cls, n.X/2, n.Y/2, n.W/2, n.H/2, n.ScrollY/2, n.MaxScrollY/2)
			}
		})
	}
	check(scene.Root, got)
}

// Golden actions use a small set of descendant, class and tool selectors.
func target(root *ui.Node, selector, text string, nth int) *ui.Node {
	var found *ui.Node
	parts := strings.Fields(selector)
	match := func(n *ui.Node, s string) bool {
		if strings.HasPrefix(s, "[data-tool=") {
			return n.Attr["data-tool"] == strings.Split(s, "'")[1]
		}
		if strings.HasPrefix(s, ".") {
			return strings.Contains(" "+n.Cls+" ", " "+s[1:]+" ")
		}
		return n.Tag == s
	}
	root.Walk(func(n *ui.Node) {
		if found != nil || !match(n, parts[len(parts)-1]) {
			return
		}
		parent := n.Parent
		for i := len(parts) - 2; i >= 0; i-- {
			for parent != nil && !match(parent, parts[i]) {
				parent = parent.Parent
			}
			if parent == nil {
				return
			}
			parent = parent.Parent
		}
		if text != "" {
			var b strings.Builder
			n.Walk(func(k *ui.Node) { b.WriteString(k.Text) })
			if !strings.Contains(b.String(), text) {
				return
			}
		}
		if nth == 0 {
			found = n
		}
		nth--
	})
	return found
}
