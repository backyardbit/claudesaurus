package state

import (
	"testing"
)

func TestMath(t *testing.T) {
	t.Run("leaves inline dollar math alone", func(t *testing.T) {
		s := "so $a^2 + b^2 = c^2$ holds"
		eq(t, NormalizeMath(s), s)
	})
	t.Run("turns a one-line $$…$$ into a display block", func(t *testing.T) {
		eq(t, NormalizeMath("before\n$$x = 1$$\nafter"), "before\n$$\nx = 1\n$$\nafter")
	})
	t.Run("converts LaTeX bracket delimiters", func(t *testing.T) {
		eq(t, NormalizeMath("inline \\(x^2\\) here"), "inline $x^2$ here")
		eq(t, NormalizeMath("\\[ x = 1 \\]"), "\n$$\nx = 1\n$$\n")
	})
	t.Run("keeps amounts of money out of math", func(t *testing.T) {
		eq(t, NormalizeMath("it costs $5 and $10 a month"), "it costs \\$5 and \\$10 a month")
		eq(t, NormalizeMath("that was $0.04."), "that was \\$0.04.")
	})
	t.Run("keeps math that starts with a number", func(t *testing.T) {
		for _, s := range []string{"so $2 + 2 = 4$ then", "exactly $5$ items"} {
			eq(t, NormalizeMath(s), s)
		}
	})
	t.Run("does not touch code", func(t *testing.T) {
		for _, s := range []string{"```sh\necho $5 \\(x\\)\n```", "run `echo $5 and $6` now"} {
			eq(t, NormalizeMath(s), s)
		}
	})
}
