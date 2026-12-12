package term

import (
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/term/kittysim"
)

// The protocol's own example: "a=c,i=1,r=7,c=9,w=23,h=27,X=4,Y=8,x=1,y=3 will compose a 23x27
// rectangle located at (4, 8) in the 7th frame onto the rectangle located at (1, 3) in the 9th
// frame". X,Y is the source and x,y the destination; Rex follows that. With them swapped, every
// scroll moved rows the wrong way and left copies of them down the pane.
func TestComposeFollowsTheProtocol(t *testing.T) {
	var g graphicsWriter
	g.compose(1, Rect{X: 4, Y: 8, W: 23, H: 27}, 1, 3)
	cmd := string(g.out)
	for _, want := range []string{"a=c", "X=4,Y=8", "w=23,h=27", "x=1,y=3", "C=1"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("%q lacks %q", cmd, want)
		}
	}

	// The simulator must read it the same way: a 1x4 column of distinct pixels, row 0 copied
	// onto row 3.
	sim := kittysim.New(10, 10, 10, 10)
	pix := []byte{1, 1, 1, 255, 2, 2, 2, 255, 3, 3, 3, 255, 4, 4, 4, 255}
	g = graphicsWriter{}
	g.transmitAndPlace(7, 1, 1, 4, 0, 0, 0, MediumDirect, pix, QuietNone)
	sim.Write(g.out)
	g = graphicsWriter{}
	g.compose(7, Rect{X: 0, Y: 0, W: 1, H: 1}, 0, 3)
	sim.Write(g.out)
	if len(sim.Errors) > 0 {
		t.Fatal(sim.Errors)
	}
	got := sim.Images[7].Pix
	if got[12] != 1 || got[0] != 1 {
		t.Fatalf("after composing row 0 onto row 3: %v", got)
	}
}
