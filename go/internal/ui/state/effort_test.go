package state

import (
	"fmt"
	"testing"
)

var levels = []string{"default", "low", "medium", "high", "xhigh", "max"}

func TestEffortChip(t *testing.T) {
	t.Run("the default stop has no color", func(t *testing.T) {
		eq(t, EffortColor(levels, 0), "")
	})
	t.Run("runs from blue at the lowest effort to red at the highest", func(t *testing.T) {
		eq(t, EffortColor(levels, 1), "oklch(0.66 0.17 235)")
		eq(t, EffortColor(levels, 5), "oklch(0.66 0.17 25)")
	})
	t.Run("every step up is a warmer color", func(t *testing.T) {
		for i, h := range []int{235, 183, 130, 78, 25} {
			eq(t, EffortColor(levels, i+1), fmt.Sprintf("oklch(0.66 0.17 %d)", h))
		}
	})
	t.Run("a setting without a default stop uses the whole range", func(t *testing.T) {
		a := []string{"low", "high"}
		eq(t, EffortColor(a, 0), "oklch(0.66 0.17 235)")
		eq(t, EffortColor(a, 1), "oklch(0.66 0.17 25)")
	})
}
