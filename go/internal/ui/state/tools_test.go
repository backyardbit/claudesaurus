package state

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func TestToolDiff(t *testing.T) {
	for _, c := range []struct{ old, next, want string }{
		{"a\nb\nc", "", "-a-b-c"},
		{"a\nb\n", "b\na\n", "-a b+a"},
		{"a\na\nb\n", "b\na\na\n", "+b a a-b"},
		{"a\nb\n", "c\nd\n", "-a-b+c+d"},
	} {
		var got string
		lineDiff(splitLines(c.old), splitLines(c.next), func(k, s string) { got += k + s })
		eq(t, got, c.want)
	}
}

func TestReconstructDiff(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	lines := func() string {
		var b strings.Builder
		for range rng.IntN(40) {
			b.WriteByte(byte('a' + rng.IntN(5)))
			b.WriteByte('\n')
		}
		return b.String()
	}
	for range 500 {
		a, b := lines(), lines()
		var left, right strings.Builder
		lineDiff(splitLines(a), splitLines(b), func(k, s string) {
			if k != "+" {
				left.WriteString(s + "\n")
			}
			if k != "-" {
				right.WriteString(s + "\n")
			}
		})
		eq(t, left.String(), a)
		eq(t, right.String(), b)
	}
}
