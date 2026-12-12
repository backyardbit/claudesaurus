//go:build darwin && skia && native

package main

import "testing"

func TestFixtureRandom(t *testing.T) {
	random := fixtureRandom()
	for i, want := range []float64{0.7100320369936526, 0.286336648510769, 0.9519026265479624, 0.10175976227037609} {
		if got := random(); got != want {
			t.Fatalf("draw %d = %v, want %v", i, got, want)
		}
	}
}
