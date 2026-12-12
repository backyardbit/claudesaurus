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
chat owns expansion, feedback and answers. Diff rows preserve the plain text and whitespace of ToolCall.tsx. Pass the sandbox preview host through `slots.Preview`.
Without it the fallback displays basic HTML text, tables and typography
without running scripts. Both views accept a custom Markdown renderer.

## Checking parity

After the frozen install and UI build, run from the repository root on
macOS with the core Graphite build and the golden Chromium tools installed.

```sh
nice node go/cmd/ui-tools/capture.mjs
cd go
nice go run -tags skia,native ./cmd/ui-tools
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
mode drives scene input in a live terminal using the automatic update strategy and writes
`../.tmp/widgets.bgra` for `term-trace -replay ... -compare`.

## Integrated Graphite results

Each pixel pair counts text / other RGB differences over the whole page.
The first two comparisons use the original Chromium captures with hidden
scrollbars. They compare `7cbd354` to `c8f2db9`, once with the native
10 px gutter and once with `UI_HIDE_SCROLLBARS=1`. The integrated harness
subsequently retired that switch. The last two columns use `5cb1595` with
the production scrollbar on both sides. Geometry counts exact boxes and
exact text fragments, including offscreen content, in strict tree order.

| State                 | Native gutter before → after | Both hidden before → after | Both visible | Boxes · fragments |
| --------------------- | ---------------------------: | -------------------------: | -----------: | ----------------: |
| update-toast          |                    0/4 → 0/4 |                  0/4 → 0/4 |          0/4 |     51/51 · 25/25 |
| conversation-unfolded |    11976/15054 → 11976/15054 |      1434/1453 → 1434/1453 |    1434/1490 |  128/311 · 80/136 |
| permission            |    44542/333998 → 9800/19785 |        44533/324103 → 0/87 |        0/134 |     90/90 · 39/39 |
| permission-dark       |    44487/333916 → 9778/19740 |        44478/324021 → 0/42 |         0/89 |     90/90 · 39/39 |
| plan-popover          |    13794/27739 → 10773/14657 |       3223/13297 → 202/215 |      202/258 |     85/85 · 35/35 |
| tools-folded          |                   85/0 → 0/0 |                 85/0 → 0/0 |          0/0 |     57/57 · 28/28 |
| tools-unfolded-top    |    13216/17119 → 11600/17119 |       1796/1297 → 180/1297 |     180/1337 |   203/203 · 73/73 |
| tools-unfolded-bottom |        3779/9987 → 3694/9987 |             85/150 → 0/150 |        0/177 |   201/201 · 72/72 |
| tool-bash             |      2569/21454 → 2569/21469 |            1/1612 → 1/1460 |       1/1512 |   223/223 · 90/90 |
| tool-diff             |    10379/26656 → 10294/26656 |               85/60 → 0/60 |         0/92 |   109/109 · 58/58 |
| tool-agent            |        4284/9699 → 4199/9699 |               85/78 → 0/78 |        0/113 |   218/218 · 77/77 |
| tool-mcp              |      5500/15229 → 2250/14018 |           3250/1302 → 0/91 |        0/129 |   205/205 · 80/80 |
| tool-write-preview    |               85/312 → 0/312 |             85/312 → 0/312 |        0/292 |     59/59 · 28/28 |
| notices               |    27046/28175 → 14339/17566 |     22472/11236 → 1215/678 |     1215/703 |     71/78 · 23/28 |
| notices-top           |   42314/201777 → 15686/36311 |   42358/192380 → 3553/3855 |    3529/3888 |     80/87 · 28/33 |
| question-form         |                    0/0 → 0/0 |                  0/0 → 0/0 |          0/0 |     60/60 · 15/15 |
| question-preview      |            0/41848 → 0/41855 |               0/127 → 0/51 |        0/113 |     70/70 · 20/20 |
| question-link         |                    0/0 → 0/0 |                  0/0 → 0/0 |          0/0 |     43/43 · 10/10 |
| plan-approval         |                  0/189 → 0/0 |                0/189 → 0/0 |          0/0 |     65/65 · 23/23 |
| celebration-enter     |           2525/46168 → 0/287 |         2525/46578 → 0/287 |        0/287 |       38/39 · 8/8 |
| celebration-roar      |            297/54638 → 1/778 |          153/56043 → 1/778 |        1/778 |       37/39 · 6/8 |

All tool and prompt trees match strict geometry. ToolCall.tsx includes
a trailing space on the base tool, icon and detail classes when their
modifier is empty. Preserve that space for the strict DOM comparison.
Remaining whole-page differences include the floating Latest button,
the plan strikethrough, timeline compaction summaries and image text,
and transformed celebration artwork. The celebration and working clocks
are injected only in unscheduled replay documents.
