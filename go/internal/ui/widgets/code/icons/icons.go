//go:build darwin && skia

// Package icons contains the shell's Lucide geometry (see LICENSE.lucide).
package icons

import (
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

func New(name string, size float64, class string) *ui.Node {
	n := ui.El("svg", strings.TrimSpace("lucide lucide-"+name+" "+class))
	n.Replaced, n.IW, n.IH, n.Aspect = true, size, size, 1
	group := &paint.Shape{Kind: "g"}
	for _, shape := range shapes[name] {
		shape.StrokeWidth, shape.Join, shape.Cap = 2, 1, 1
		group.Kids = append(group.Kids, &shape)
	}
	n.BeforeScroll = func(current *ui.Node) {
		for _, p := range group.Kids {
			p.Stroke = &current.S.Color
			if name == "key-round" && p.Kind == "circle" {
				p.Fill = &current.S.Color
			}
		}
	}
	n.Content = &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: group}
	return n
}

var shapes = map[string][]paint.Shape{
	"copy": {
		{Kind: "rect", W: 14, H: 14, X: 8, Y: 8, Rx: 2, Ry: 2},
		{Kind: "path", D: "M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"},
	},
	"check": {
		{Kind: "path", D: "M20 6 9 17l-5-5"},
	},
	"chevron-down": {
		{Kind: "path", D: "m6 9 6 6 6-6"},
	},
	"chevron-right": {
		{Kind: "path", D: "m9 18 6-6-6-6"},
	},
	"circle-exclamation-point": {
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
		{Kind: "path", D: "M12 8L12 12"},
		{Kind: "path", D: "M12 16L12.01 16"},
	},
	"file-diff": {
		{Kind: "path", D: "M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z"},
		{Kind: "path", D: "M9 10h6"},
		{Kind: "path", D: "M12 13V7"},
		{Kind: "path", D: "M9 17h6"},
	},
	"info": {
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
		{Kind: "path", D: "M12 16v-4"},
		{Kind: "path", D: "M12 8h.01"},
	},
	"triangle-exclamation-point": {
		{Kind: "path", D: "m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"},
		{Kind: "path", D: "M12 9v4"},
		{Kind: "path", D: "M12 17h.01"},
	},
	"corner-down-left": {
		{Kind: "path", D: "M20 4v7a4 4 0 0 1-4 4H4"},
		{Kind: "path", D: "m9 10-5 5 5 5"},
	},
	"hand": {
		{Kind: "path", D: "M18 11V6a2 2 0 0 0-2-2a2 2 0 0 0-2 2"},
		{Kind: "path", D: "M14 10V4a2 2 0 0 0-2-2a2 2 0 0 0-2 2v2"},
		{Kind: "path", D: "M10 10.5V6a2 2 0 0 0-2-2a2 2 0 0 0-2 2v8"},
		{Kind: "path", D: "M18 8a2 2 0 1 1 4 0v6a8 8 0 0 1-8 8h-2c-2.8 0-4.5-.86-5.99-2.34l-3.6-3.6a2 2 0 0 1 2.83-2.82L7 15"},
	},
	"circle-question-mark": {
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
		{Kind: "path", D: "M9 9.5a3 2.5 0 016 0c0 2-2 2-3 3.5"},
		{Kind: "path", D: "M12 17h.01"},
	},
	"square-terminal": {
		{Kind: "path", D: "m7 11 2-2-2-2"},
		{Kind: "path", D: "M11 13h4"},
		{Kind: "rect", W: 18, H: 18, X: 3, Y: 3, Rx: 2, Ry: 2},
	},
	"arrow-down": {
		{Kind: "path", D: "M12 5v14"},
		{Kind: "path", D: "m19 12-7 7-7-7"},
	},
	"circle": {
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
	},
	"circle-check": {
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
		{Kind: "path", D: "m16 9-5.5 5.5L8 12"},
	},
	"circle-dashed": {
		{Kind: "path", D: "M10.1 2.182a10 10 0 0 1 3.8 0"},
		{Kind: "path", D: "M13.9 21.818a10 10 0 0 1-3.8 0"},
		{Kind: "path", D: "M17.609 3.721a10 10 0 0 1 2.69 2.7"},
		{Kind: "path", D: "M2.182 13.9a10 10 0 0 1 0-3.8"},
		{Kind: "path", D: "M20.279 17.609a10 10 0 0 1-2.7 2.69"},
		{Kind: "path", D: "M21.818 10.1a10 10 0 0 1 0 3.8"},
		{Kind: "path", D: "M3.721 6.391a10 10 0 0 1 2.7-2.69"},
		{Kind: "path", D: "M6.391 20.279a10 10 0 0 1-2.69-2.7"},
	},
	"key-round": {
		{Kind: "path", D: "M2.586 17.414A2 2 0 0 0 2 18.828V21a1 1 0 0 0 1 1h3a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h1a1 1 0 0 0 1-1v-1a1 1 0 0 1 1-1h.172a2 2 0 0 0 1.414-.586l.814-.814a6.5 6.5 0 1 0-4-4z"},
		{Kind: "circle", Cx: 16.5, Cy: 7.5, R: .5},
	},
	"refresh-cw": {
		{Kind: "path", D: "M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"},
		{Kind: "path", D: "M21 3v5h-5"},
		{Kind: "path", D: "M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"},
		{Kind: "path", D: "M8 16H3v5"},
	},
	"rotate-cw": {
		{Kind: "path", D: "M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"},
		{Kind: "path", D: "M21 3v5h-5"},
	},
	"x": {
		{Kind: "path", D: "M18 6 6 18"},
		{Kind: "path", D: "m6 6 12 12"},
	},
	"pencil-line": {
		{Kind: "path", D: "M13 21h8"},
		{Kind: "path", D: "m15 5 4 4"},
		{Kind: "path", D: "M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z"},
	},
}
