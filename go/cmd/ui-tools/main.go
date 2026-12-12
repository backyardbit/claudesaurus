//go:build darwin && skia && native

// Command ui-tools replays golden bridge traffic in the native widgets.
// Run node go/cmd/ui-tools/capture.mjs first, then run from go/.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/celebration"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/prompts"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/tools"
)

const dir = "../.tmp/widget-oracle/"

type oracle struct {
	Tag, Cls, Text, ID string
	Hover              bool
	Box                [4]float64
	Lines              [][4]float64
	Children           []*oracle
}
type capture struct {
	Timers   [][2]float64
	Random   []float64
	Messages [][2]json.RawMessage
	Now      int64
	Root     *oracle
}
type fixture struct {
	*state.Chat
	cards   tools.Cards
	prompts prompts.View
	dump    capture
	name    string
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func load(name string, send func(p.UiMessage)) *fixture {
	f := &fixture{Chat: state.NewChat(send), name: name}
	data, err := os.ReadFile(dir + name + ".json")
	check(err)
	check(json.Unmarshal(data, &f.dump))
	if len(f.dump.Messages) == 0 {
		panic("missing bridge traffic: " + name)
	}
	now := int64(0)
	f.Now = func() int64 { return now }
	for _, pair := range f.dump.Messages {
		check(json.Unmarshal(pair[0], &now))
		msg, err := p.DecodeMainMessage(pair[1])
		check(err)
		f.Apply(msg)
	}
	now = f.dump.Now
	f.Word = 24 // seed 0x5eed, first working indicator
	controls := &code.Controls{Chat: f.Chat}
	f.cards = tools.Cards{Chat: f.Chat, Controls: controls}
	f.prompts = prompts.View{Chat: f.Chat, Controls: controls}
	return f
}
func (f *fixture) interact() {
	var spec struct {
		States []struct {
			Name  string
			Steps []struct{ Click, HasText string }
		}
	}
	raw, err := os.ReadFile("../spec/golden/states.json")
	check(err)
	check(json.Unmarshal(raw, &spec))
	for _, s := range spec.States {
		if s.Name != f.name {
			continue
		}
		for _, step := range s.Steps {
			switch step.Click {
			case ".turn-fold button", ".run-more":
				kind := "fold"
				if step.Click == ".run-more" {
					kind = "run"
				}
				for _, r := range f.View().Rows {
					if r.Kind == kind {
						f.Open.Toggle(r.Key)
						break
					}
				}
			case ".plan-pill .chip":
				f.TogglePopover("plan")
			case ".question-choice":
				for _, field := range f.View().Questions {
					for i, entry := range field.Fields {
						for _, c := range entry.Choices {
							if strings.Contains(c.Title, step.HasText) {
								field.Fields[i].Toggle(c.Value)
							}
						}
					}
				}
			default:
				if after, ok := strings.CutPrefix(step.Click, "[data-tool='"); ok {
					id, _, _ := strings.Cut(after, "']")
					if strings.HasSuffix(step.Click, "link-button") {
						f.Open.Preview(id)
					} else {
						f.Open.Toggle("tool:" + id)
					}
				}
			}
		}
	}
}
func (f *fixture) app() *shell.App {
	anim := &celebration.View{Chat: f.Chat, Stage: func() celebration.Stage { return celebration.Measure(nil, 1600, 1200, 2) }}
	slots := shell.Slots{
		Timeline: shell.TimelineSlots{Tool: f.cards.ToolCall, Notice: tools.Notice, Permission: f.prompts.Permission, Background: tools.Background},
		Question: f.prompts.Question, Plan: f.prompts.Plan, Working: anim.Working, Celebration: anim.Celebration,
		Toast: tools.Toast, UpdateToast: tools.UpdateToast, Capture: []func(*ui.Event){f.prompts.Capture},
	}
	return shell.New(f.Chat, slots)
}
func document(content *ui.Node) *ui.Node {
	root := ui.El("div", "", ui.El("div", "app", ui.El("div", "chat-main", content)))
	root.Attr = map[string]string{"id": "root"}
	return ui.El("html", "", ui.El("body", "", root))
}
func main() {
	live := flag.Bool("trace", false, "exercise controls in a real terminal")
	plain := flag.Bool("plain-diff", false, "match ToolCall.tsx without syntax highlighting")
	flag.Parse()
	env, err := style.Load("../dist/ui/assets")
	check(err)
	if *live {
		trace(env)
		return
	}
	names := flag.Args()
	if len(names) == 0 {
		files, err := filepath.Glob(dir + "*.json")
		check(err)
		for _, file := range files {
			names = append(names, strings.TrimSuffix(filepath.Base(file), ".json"))
		}
	}
	if len(names) == 0 {
		panic("no fixtures found, run capture.mjs first")
	}
	for _, name := range names {
		f := load(name, nil)
		if *plain {
			f.cards.Highlight = func(string, []state.DiffRow) [][]*ui.Node { return nil }
		}
		f.interact()
		result := f.measure(env)
		fmt.Printf("%-23s %d/%d boxes %d/%d fragments %d text %d other\n", name, result.exact, result.total, result.lines, result.fragments, result.ink, result.other)
	}
}
