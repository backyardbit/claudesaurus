//go:build darwin && skia && native

// ui-chat replays React's golden messages through native widgets. Run from
// the go module. Use -oracle DIR to compare Chromium dumps and captures.
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/native"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/parity"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
)

// mock.json contains script() from src/ui/mock.ts without the ANSWER chunks.
//
//go:embed mock.json
var mock []byte

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func read(path string) []byte { data, err := os.ReadFile(path); must(err); return data }
func replay(name string) *state.Chat {
	now := int64(1796126400000)
	c := state.NewChat(nil)
	c.Now = func() int64 { return now }
	var load func(string)
	step := func(raw []byte) int64 {
		var pair [2]json.RawMessage
		must(json.Unmarshal(raw, &pair))
		d, err := strconv.ParseInt(string(pair[0]), 10, 64)
		must(err)
		now += d
		m, err := p.DecodeMainMessage(pair[1])
		must(err)
		c.Apply(m)
		return d
	}
	load = func(file string) {
		var f struct{ Messages []json.RawMessage }
		must(json.Unmarshal(read("../spec/golden/fixtures/"+file+".json"), &f))
		for _, msg := range f.Messages {
			if include := p.OptionalString(p.Field(msg, "$include")); include != nil {
				load(strings.TrimSuffix(*include, ".json"))
			} else {
				step(msg)
			}
		}
	}
	switch {
	case name == "connecting" || name == "auth" || name == "failed":
		load(name)
	case strings.HasPrefix(name, "markdown-"):
		load("markdown")
		if name == "markdown-html-source" {
			for _, r := range c.View().Rows {
				for _, b := range r.Blocks {
					if b.Language == "html" {
						c.Open[b.Key] = true
					}
				}
			}
		}
	default:
		load("session")
		c.Session.SessionID = "mock"
		c.Usage = nil
		if name == "update-toast" {
			c.Apply(p.MainUpdateReady{Version: "0.4.0"})
		}
		if name == "streaming" || strings.HasPrefix(name, "conversation") {
			var steps []json.RawMessage
			must(json.Unmarshal(mock, &steps))
			start := now
			for _, msg := range steps[:len(steps)-2] {
				step(msg)
			}
			_, src, ok := strings.Cut(string(read("../src/ui/mock.ts")), "const ANSWER = "+string(rune(96)))
			if !ok {
				panic("missing mock answer")
			}
			answer, _, _ := strings.Cut(src, string(rune(96))+";")
			answer = strings.NewReplacer("\\`", "`", "\\\\", "\\").Replace(answer)
			for _, chunk := range regexp.MustCompile(`\S*\s|\S+$`).FindAllString(answer, -1) {
				if name == "streaming" && now-start >= 8000 {
					c.Word = 24
					return c
				}
				step([]byte(fmt.Sprintf(`[25,{"type":"update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":%s}}}]`, strconv.Quote(chunk))))
			}
			for _, msg := range steps[len(steps)-2:] {
				step(msg)
			}
			if name == "conversation-unfolded" || name == "conversation-jump-latest" {
				c.Open["turn:"+c.Items[0].ID] = true
			}
		}
	}
	return c
}

func find(n *ui.Node, cls string) *ui.Node {
	var match *ui.Node
	n.Walk(func(k *ui.Node) {
		if k.Cls == cls {
			match = k
		}
	})
	return match
}

// Until the composer lands, plug the core fixture into its slot. Cold
// sessions have no chips or path. Leave the rest of the page to shell.
func app(c *state.Chat, env style.Env) *shell.App {
	return shell.New(c, shell.Slots{Composer: func(v state.ChatView) *ui.Node {
		w := find(parity.Build(env, false), "composer-wrap")
		if c.Session != nil && c.Session.SessionID == "golden" {
			effort := find(w, "status-button effort")
			effort.Kids[0].Text = "High"
			effort.Inline["--effort-color"] = "oklch(0.66 0.17 130)"
		}
		if v.Folder == "" {
			s := find(w, "composer-status")
			s.Kids = []*ui.Node{s.Kids[0], s.Kids[len(s.Kids)-2], s.Kids[len(s.Kids)-1]}
			find(w, "status-cwd mono").Kids = nil
		}
		w.Walk(func(n *ui.Node) {
			if ph, ok := n.Content.(*paint.Placeholder); ok {
				ph.Text = v.Composer.Placeholder
			}
		})
		if v.Composer.Stop {
			find(w, "send").Cls = "send stop"
		}
		if c.Usage != nil {
			ctx := find(w, "status-button context")
			ctx.Add(ui.El("span", "context-percent", ui.Text(fmt.Sprint(int(100*c.Usage.Used/c.Usage.Size))), ui.Text("%")))
		}
		return w
	}})
}

type traceView struct {
	*shell.App
	scroller *ui.Node
}

func (v *traceView) Tree() *ui.Node {
	root := v.App.Tree()
	s := find(root, "scroller")
	before := s.BeforeScroll
	s.BeforeScroll = func(current *ui.Node) { before(current); v.scroller = current }
	return root
}

var launch = run

func main() { launch() }
func run() {
	refresh := flag.Bool("capture", false, "capture headless Chromium oracles in -oracle directory first")
	oracle := flag.String("oracle", "", "directory of matching Chromium PNG and JSON pairs")
	fixture := flag.String("state", "markdown-blocks", "golden name")
	trace := flag.Bool("trace", false, "exercise follow and quit automatically")
	integrated := flag.Bool("integrated", false, "replay every golden through the production native document")
	flag.Parse()
	env, err := style.Load("../dist/ui/assets")
	must(err)
	env.Width, env.Height = 800, 600
	if *refresh {
		if *oracle == "" {
			panic("-capture requires -oracle")
		}
		all := *integrated && os.Getenv("UI_STATE") == ""
		if all {
			must(os.Setenv("UI_STATE", strings.Join(goldenNames(), ",")))
		}
		capture(*oracle)
		if all {
			os.Unsetenv("UI_STATE")
		}
	}
	if *oracle != "" {
		if *integrated {
			sweep(*oracle, env)
			return
		}
		compare(*oracle, env)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	native.NewView = func(_ page.Options, b native.Bridge) native.View {
		if *integrated && *trace {
			return traceDocument(b, cancel)
		}
		c := replay(*fixture)
		view := app(c, env)
		if !*trace {
			epoch, started := c.Now(), time.Now()
			c.Now = func() int64 { return epoch + time.Since(started).Milliseconds() }
			view.Slots.Schedule = b.Schedule
		}
		if *trace {
			v := &traceView{App: view}
			var away, latest float64
			time.AfterFunc(time.Second, func() {
				b.Schedule(func() {
					s := v.scroller
					if s == nil {
						panic("no first frame")
					}
					input := ui.Input{Scale: 2}
					input.Handle(s, term.WheelEvent{X: 15, Y: 15, Precise: true, DeltaY: -400})
					if !c.Scroll.Away {
						panic("wheel did not leave the end")
					}
					away = s.ScrollY
					c.Items = append(c.Items, state.Item{Kind: "user", Text: "A new message while scrolled away", ID: "trace-1"})
				})
			})
			time.AfterFunc(2*time.Second, func() {
				b.Schedule(func() {
					if v.scroller.ScrollY != away {
						panic("new message stole scroll")
					}
					b := find(v.scroller.Parent, "chip jump")
					if b == nil {
						panic("jump button missing")
					}
					b.Handler(&ui.Event{Type: "click", Current: b})
				})
			})
			time.AfterFunc(3*time.Second, func() {
				b.Schedule(func() {
					latest = v.scroller.ScrollY
					if latest <= away {
						panic("jump failed")
					}
					c.Items = append(c.Items, state.Item{Kind: "assistant", Text: "The latest reply.\n\nFollowing the end.", ID: "trace-2"})
				})
			})
			time.AfterFunc(5*time.Second, func() {
				b.Schedule(func() {
					if v.scroller.ScrollY <= latest {
						panic("follow failed")
					}
					cancel()
				})
			})
			return v
		}
		return view
	}
	pane, err := native.Open(page.Options{Name: "Native chat replay", HTML: "ui/index.html", PagesDir: "../dist"})
	must(err)
	must(pane.Run(ctx, page.Handler{}))
}
