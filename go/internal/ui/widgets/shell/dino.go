//go:build skia && darwin

package shell

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

// standingDino is Dinosaur.tsx's <Rex pose={STANDING}/> with .dino's fills.
func standingDino(n *layout.Node) *paint.SVG {
	accent := style.Color(n.Vars["--accent"])
	skinDark := style.Color(n.Vars["--skin-dark"])
	skinLight := style.Color(n.Vars["--skin-light"])
	white := css.White
	eye := style.Color(n.Vars["--eye"])
	blush := css.Hex("#ff8fa0")
	fg := style.Color(n.Vars["--fg"])
	c := func(x css.Color) *css.Color { return &x }
	return &paint.SVG{ViewBox: [4]float64{1, 1, 59, 39}, Root: &paint.Shape{Kind: "g", Kids: []*paint.Shape{
		{Kind: "ellipse", Cx: 32, Cy: 37.3, Rx: 12, Ry: 1.5, Fill: c(fg), Opacity: 0.12},
		{Kind: "g", Kids: []*paint.Shape{
			{Kind: "g", Kids: []*paint.Shape{
				{Kind: "rect", X: 26.5, Y: 23, W: 6, H: 12, Rx: 3, Fill: c(skinDark)},
				{Kind: "ellipse", Cx: 31, Cy: 35.2, Rx: 4.2, Ry: 1.9, Fill: c(skinDark)},
			}},
			{Kind: "g", Kids: []*paint.Shape{
				{Kind: "path", D: "M27 16.5C19 17 9.5 21 3 26.5C10 26 18 26.5 27 26.5Z", Fill: c(accent)},
				{Kind: "ellipse", Cx: 32, Cy: 21.5, Rx: 9.5, Ry: 8.2, Transform: paint.Rotate(-25, 32, 21.5), Fill: c(accent)},
				{Kind: "ellipse", Cx: 35.2, Cy: 24, Rx: 4.6, Ry: 5, Fill: c(skinLight)},
				{Kind: "path", D: "M38.6 21.4l3 1.6l.9 -1.3", Stroke: c(skinDark), StrokeWidth: 1.7, Cap: 1, Join: 1},
				{Kind: "g", Kids: []*paint.Shape{
					{Kind: "path", D: "M41.5 13.5H53.5C55 13.5 55.4 16.2 53.6 16.8L44.5 17.6C41 17.6 39.6 14.2 41.5 13.5Z", Fill: c(skinDark)},
					{Kind: "path", D: "M45 14.2l.7 1.2l.7 -1.2ZM49.4 14.2l.7 1.2l.7 -1.2Z", Fill: c(white)},
					{Kind: "path", D: "M37 11.5C37 6 41.5 3 48 3C54.5 3 57.8 5.6 57.8 9.6C57.8 12.8 55.6 14.5 52.5 14.5H43.5C39.5 14.5 37 14 37 11.5Z", Fill: c(accent)},
					{Kind: "ellipse", Cx: 50.8, Cy: 11.6, Rx: 1.9, Ry: 1, Fill: c(blush), Opacity: 0.5},
					{Kind: "circle", Cx: 47.5, Cy: 8, R: 2.10, Fill: c(white)},
					{Kind: "ellipse", Cx: 48.2, Cy: 8.1, Rx: 1.15, Ry: 1.15, Fill: c(eye)},
					{Kind: "circle", Cx: 56, Cy: 7.2, R: .45, Fill: c(eye)},
				}},
			}},
			{Kind: "g", Kids: []*paint.Shape{
				{Kind: "rect", X: 30, Y: 24, W: 6.4, H: 11.5, Rx: 3.2, Fill: c(accent)},
				{Kind: "ellipse", Cx: 34.8, Cy: 35.3, Rx: 4.4, Ry: 2, Fill: c(accent)},
			}},
		}},
	}}}
}
