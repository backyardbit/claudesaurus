# Native tool and prompt slots

Keep one set of views per chat on the page loop. Fill these fields on the
shell slots before calling `shell.New(chat, slots)`. The other slots can
already be populated. The stage callback reads the last laid-out scene,
the device viewport dimensions and the current zoom.

```go
controls := &code.Controls{Chat: chat, Preview: slots.Preview}
cards := &tools.Cards{Chat: chat, Controls: controls}
forms := &prompts.View{Chat: chat, Controls: controls}
anim := &celebration.View{
    Chat: chat, Reduced: scene.Env.Reduced, Schedule: slots.Schedule,
    Stage: func() celebration.Stage {
        return celebration.Measure(scene.Root, width, height, scene.Zoom)
    },
}
slots.Timeline.Tool = cards.ToolCall
slots.Timeline.Background = tools.Background
slots.Timeline.Notice = tools.Notice
slots.Timeline.Permission = forms.Permission
slots.Question = forms.Question
slots.Plan = forms.Plan
slots.Capture = append(slots.Capture, forms.Capture)
slots.Working = anim.Working
slots.Celebration = anim.Celebration
slots.Toast = tools.Toast
slots.UpdateToast = tools.UpdateToast
```

Use the native bridge scheduler for `slots.Schedule`. Call `anim.Close()`
and `app.Close()` at teardown. Route input through the scene. The form
editor handles single-line editing and Enter. The page capture hook handles
plan dismissal. Composer permission shortcuts use the chat key handler.

`ToolCall` takes a state row and the timeline's nested row renderer. The
chat owns expansion, feedback and answers. Diff text uses `tools.Syntax`
on each side. Set `Cards.Highlight` to a callback returning nil to reproduce
the plain React diff. Pass the sandbox preview host through `slots.Preview`.
Without it the fallback displays basic HTML text, tables and typography
without running scripts. Both views accept a custom Markdown renderer.

## Checking parity

After the frozen install and UI build, run from the repository root on
macOS with the core Graphite build and the golden Chromium tools installed.

```sh
nice node go/cmd/ui-tools/capture.mjs
cd go
nice go run -tags skia,native ./cmd/ui-tools
nice go run -tags skia,native ./cmd/ui-tools -plain-diff tool-diff
```

The capture script reuses the golden clock and steps and records the bridge
messages, hover, animation ticks and random values under `.tmp/widget-oracle`.
The native replay takes the outer allocation of each slot from the DOM
oracle. It compares descendant geometry at 1/64 device pixel and counts
RGB differences inside visible widget bounds at 2x. A second Graphite pass
without text separates pixels near glyphs from other changes. SVG and
iframe internals are compared as pixels. The jumping scroll button is
hidden and celebration frames use an isolated background. Offscreen slots
still contribute layout checks. These are widget measurements only.

Pass state names to either command to restrict the run. Use `DETAIL=1`
for geometry mismatches. With the three fixtures `tools-folded`,
`permission` and `question-form` captured, the native command's `-trace`
mode drives scene input in a live terminal using tiled updates and writes
`../.tmp/widgets.bgra` for `term-trace -replay ... -compare`.
