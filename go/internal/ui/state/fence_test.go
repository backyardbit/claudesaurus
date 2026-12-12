package state

import (
	"testing"
)

func TestFence(t *testing.T) {
	t.Run("a fence is open until a closer at least as long as its opener", func(t *testing.T) {
		for s, w := range map[string]bool{"```html": true, "```html\n<div>": true, "```html\n<div>\n```": false, "````html\n<div>\n```": true, "```html\n<div>\n~~~": true, "> ```html\n> <div>\n> ```": false, "    indented code": false} {
			eq(t, FenceIsOpen(s), w)
		}
	})
	t.Run("an HTML block still being written shows a placeholder, not its source", func(t *testing.T) {
		c := CodeBlocks("Here:\n\n```html\n<h1>Hi</h1>\n<p>there", true)[0]
		eq(t, c.Placeholder, "Writing HTML…")
		eq(t, c.LineLabel, "2 lines")
		eq(t, c.Preview, "")
	})
	t.Run("an HTML block renders once its fence closes, while the message streams on", func(t *testing.T) {
		for _, tail := range []string{"", "\n\nAnd more text"} {
			c := CodeBlocks("```html\n<h1>Hi</h1>\n```"+tail, true)[0]
			eq(t, c.Preview, "html")
			eq(t, c.Writing, false)
		}
	})
	t.Run("only the last block can still be open", func(t *testing.T) {
		a := CodeBlocks("```svg\n<svg></svg>\n```\n\n```html\n<p>", true)
		eq(t, a[0].Preview, "svg")
		eq(t, a[1].Placeholder, "Writing HTML…")
	})
	t.Run("a finished message renders a block even if its fence never closed", func(t *testing.T) {
		eq(t, CodeBlocks("```html\n<h1>Hi</h1>", false)[0].Preview, "html")
	})
	t.Run("a block inside a list is tracked too", func(t *testing.T) {
		s := "- item\n\n  ```html\n  <p>"
		eq(t, CodeBlocks(s, true)[0].Writing, true)
		eq(t, CodeBlocks(s+"\n  ```", true)[0].Preview, "html")
	})
}
