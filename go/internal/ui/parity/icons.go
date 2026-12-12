//go:build skia && darwin

package parity

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

// Lucide icons (lucide-react): 24x24, fill none, stroke currentColor, width 2, round caps/joins.
var (
	lucideArrowUp           = []string{"m5 12 7-7 7 7", "M12 19V5"}
	lucideCheck             = []string{"M20 6 9 17l-5-5"}
	lucideSlidersHorizontal = []string{"M10 5H3", "M12 19H3", "M14 3v4", "M16 17v4", "M21 12h-9", "M21 19h-5", "M21 5h-7", "M8 10v4", "M8 12H3"}
)

// icon appends a lucide <svg width=size height=size>, a flex item of its parent.
func icon(parent *layout.Node, size float64, name string, paths []string) *layout.Node {
	n := el(parent, "svg", "lucide lucide-"+name)
	n.Replaced, n.IW, n.IH, n.Aspect = true, size, size, 1
	g := &paint.Shape{Kind: "g"}
	for _, d := range paths {
		g.Kids = append(g.Kids, &paint.Shape{Kind: "path", D: d, Stroke: &parent.S.Color, StrokeWidth: 2, Cap: 1, Join: 1})
	}
	n.Content = &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: g}
	return n
}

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

// claudeLogo is src/ui/agents/claude.svg.
func claudeLogo() *paint.SVG {
	fill := css.Hex("#D97757")
	return &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: &paint.Shape{Kind: "path", Fill: &fill, D: claudePath}}
}

const claudePath = "M4.709 15.955l4.72-2.647.08-.23-.08-.128H9.2l-.79-.048-2.698-.073-2.339-.097-2.266-.122-.571-.121L0 11.784l.055-.352.48-.321.686.06 1.52.103 2.278.158 1.652.097 2.449.255h.389l.055-.157-.134-.098-.103-.097-2.358-1.596-2.552-1.688-1.336-.972-.724-.491-.364-.462-.158-1.008.656-.722.881.06.225.061.893.686 1.908 1.476 2.491 1.833.365.304.145-.103.019-.073-.164-.274-1.355-2.446-1.446-2.49-.644-1.032-.17-.619a2.97 2.97 0 01-.104-.729L6.283.134 6.696 0l.996.134.42.364.62 1.414 1.002 2.229 1.555 3.03.456.898.243.832.091.255h.158V9.01l.128-1.706.237-2.095.23-2.695.08-.76.376-.91.747-.492.584.28.48.685-.067.444-.286 1.851-.559 2.903-.364 1.942h.212l.243-.242.985-1.306 1.652-2.064.73-.82.85-.904.547-.431h1.033l.76 1.129-.34 1.166-1.064 1.347-.881 1.142-1.264 1.7-.79 1.36.073.11.188-.02 2.856-.606 1.543-.28 1.841-.315.833.388.091.395-.328.807-1.969.486-2.309.462-3.439.813-.042.03.049.061 1.549.146.662.036h1.622l3.02.225.79.522.474.638-.079.485-1.215.62-1.64-.389-3.829-.91-1.312-.329h-.182v.11l1.093 1.068 2.006 1.81 2.509 2.33.127.578-.322.455-.34-.049-2.205-1.657-.851-.747-1.926-1.62h-.128v.17l.444.649 2.345 3.521.122 1.08-.17.353-.608.213-.668-.122-1.374-1.925-1.415-2.167-1.143-1.943-.14.08-.674 7.254-.316.37-.729.28-.607-.461-.322-.747.322-1.476.389-1.924.315-1.53.286-1.9.17-.632-.012-.042-.14.018-1.434 1.967-2.18 2.945-1.726 1.845-.414.164-.717-.37.067-.662.401-.589 2.388-3.036 1.44-1.882.93-1.086-.006-.158h-.055L4.132 18.56l-1.13.146-.487-.456.061-.746.231-.243 1.908-1.312-.006.006z"
