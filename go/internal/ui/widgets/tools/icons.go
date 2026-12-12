//go:build darwin && skia

package tools

import (
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

func Icon(name string, size float64, class string) *ui.Node {
	data := icons[name]
	n := ui.El("svg", strings.TrimSpace("lucide lucide-"+data.name+" "+class))
	if name == "Info" || name == "TriangleAlert" || name == "CircleAlert" {
		n.Inline = map[string]string{"align-self": "flex-start"}
	}
	n.Replaced, n.IW, n.IH, n.Aspect = true, size, size, 1
	g := &paint.Shape{Kind: "g"}
	for _, shape := range data.parts {
		child := ui.El(shape.Kind, "")
		child.Inline = map[string]string{"stroke": "currentColor"}
		n.Add(child)
		shape.UseStyle, shape.Cap, shape.Join, shape.StrokeWidth = true, 1, 1, 2
		g.Kids = append(g.Kids, &shape)
	}
	n.Content = &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: g}
	return n
}

// Lucide geometry from the pinned lucide-react dependency (ISC license).
var icons = map[string]struct {
	name  string
	parts []paint.Shape
}{
	"Bot": {"bot", []paint.Shape{
		{Kind: "path", D: "M12 8V4H8"},
		{Kind: "path", D: "M6 8h12a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-12a2 2 0 0 1 -2 -2v-8a2 2 0 0 1 2 -2Z"},
		{Kind: "path", D: "M2 14h2"},
		{Kind: "path", D: "M20 14h2"},
		{Kind: "path", D: "M15 13v2"},
		{Kind: "path", D: "M9 13v2"},
	}},
	"ChevronDown": {"chevron-down", []paint.Shape{
		{Kind: "path", D: "m6 9 6 6 6-6"},
	}},
	"ChevronRight": {"chevron-right", []paint.Shape{
		{Kind: "path", D: "m9 18 6-6-6-6"},
	}},
	"FilePlus": {"file-plus", []paint.Shape{
		{Kind: "path", D: "M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z"},
		{Kind: "path", D: "M14 2v5a1 1 0 0 0 1 1h5"},
		{Kind: "path", D: "M9 15h6"},
		{Kind: "path", D: "M12 18v-6"},
	}},
	"FileText": {"file-text", []paint.Shape{
		{Kind: "path", D: "M6 22a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h8a2.4 2.4 0 0 1 1.704.706l3.588 3.588A2.4 2.4 0 0 1 20 8v12a2 2 0 0 1-2 2z"},
		{Kind: "path", D: "M14 2v5a1 1 0 0 0 1 1h5"},
		{Kind: "path", D: "M10 9H8"},
		{Kind: "path", D: "M16 13H8"},
		{Kind: "path", D: "M16 17H8"},
	}},
	"Globe": {"globe", []paint.Shape{
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
		{Kind: "path", D: "M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"},
		{Kind: "path", D: "M2 12h20"},
	}},
	"ListTodo": {"list-todo", []paint.Shape{
		{Kind: "path", D: "M13 5h8"},
		{Kind: "path", D: "M13 12h8"},
		{Kind: "path", D: "M13 19h8"},
		{Kind: "path", D: "m3 17 2 2 4-4"},
		{Kind: "path", D: "M4 4h4a1 1 0 0 1 1 1v4a1 1 0 0 1 -1 1h-4a1 1 0 0 1 -1 -1v-4a1 1 0 0 1 1 -1Z"},
	}},
	"Pencil": {"pencil", []paint.Shape{
		{Kind: "path", D: "M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z"},
		{Kind: "path", D: "m15 5 4 4"},
	}},
	"Search": {"search", []paint.Shape{
		{Kind: "path", D: "m21 21-4.34-4.34"},
		{Kind: "circle", Cx: 11, Cy: 11, R: 8},
	}},
	"Shield": {"shield", []paint.Shape{
		{Kind: "path", D: "M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"},
	}},
	"Sparkles": {"sparkles lucide-stars", []paint.Shape{
		{Kind: "path", D: "M11.017 2.814a1 1 0 0 1 1.966 0l1.051 5.558a2 2 0 0 0 1.594 1.594l5.558 1.051a1 1 0 0 1 0 1.966l-5.558 1.051a2 2 0 0 0-1.594 1.594l-1.051 5.558a1 1 0 0 1-1.966 0l-1.051-5.558a2 2 0 0 0-1.594-1.594l-5.558-1.051a1 1 0 0 1 0-1.966l5.558-1.051a2 2 0 0 0 1.594-1.594z"},
		{Kind: "path", D: "M20 2v4"},
		{Kind: "path", D: "M22 4h-4"},
		{Kind: "circle", Cx: 4, Cy: 20, R: 2},
	}},
	"SquareTerminal": {"square-terminal lucide-terminal-square", []paint.Shape{
		{Kind: "path", D: "m7 11 2-2-2-2"},
		{Kind: "path", D: "M11 13h4"},
		{Kind: "rect", X: 3, Y: 3, W: 18, H: 18, Rx: 2, Ry: 2},
	}},
	"Wrench": {"wrench", []paint.Shape{
		{Kind: "path", D: "M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.106-3.105c.32-.322.863-.22.983.218a6 6 0 0 1-8.259 7.057l-7.91 7.91a1 1 0 0 1-2.999-3l7.91-7.91a6 6 0 0 1 7.057-8.259c.438.12.54.662.219.984z"},
	}},
	"Copy": {"copy", []paint.Shape{
		{Kind: "rect", X: 8, Y: 8, W: 14, H: 14, Rx: 2, Ry: 2},
		{Kind: "path", D: "M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"},
	}},
	"Check": {"check", []paint.Shape{
		{Kind: "path", D: "M20 6 9 17l-5-5"},
	}},
	"ShieldQuestion": {"shield-question-mark lucide-shield-question", []paint.Shape{
		{Kind: "path", D: "M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 01-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 011-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 011.52 0C14.51 3.81 17 5 19 5a1 1 0 011 1z"},
		{Kind: "path", D: "M9 9.5a3 2.5 0 016 0c0 2-2 2-3 3.5"},
		{Kind: "path", D: "M12 17h.01"},
	}},
	"Circle": {"circle", []paint.Shape{
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
	}},
	"CircleDot": {"circle-dot", []paint.Shape{
		{Kind: "circle", Cx: 12, Cy: 12, R: 1},
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
	}},
	"ExternalLink": {"external-link", []paint.Shape{
		{Kind: "path", D: "M15 3h6v6"},
		{Kind: "path", D: "M10 14 21 3"},
		{Kind: "path", D: "M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"},
	}},
	"MessageCircleQuestionMark": {"message-circle-question-mark lucide-message-circle-question", []paint.Shape{
		{Kind: "path", D: "M2.992 16.342a2 2 0 0 1 .094 1.167l-1.065 3.29a1 1 0 0 0 1.236 1.168l3.413-.998a2 2 0 0 1 1.099.092 10 10 0 1 0-4.777-4.719"},
		{Kind: "path", D: "M9 9.5a3 2.5 0 016 0c0 2-2 2-3 3.5"},
		{Kind: "path", D: "M12 17h.01"},
	}},
	"Square": {"square", []paint.Shape{
		{Kind: "rect", X: 3, Y: 3, W: 18, H: 18, Rx: 2, Ry: 2},
	}},
	"SquareCheck": {"square-check", []paint.Shape{
		{Kind: "rect", X: 3, Y: 3, W: 18, H: 18, Rx: 2, Ry: 2},
		{Kind: "path", D: "m16 9-5.5 5.5L8 12"},
	}},
	"CircleCheck": {"circle-check lucide-check-circle-2", []paint.Shape{
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
		{Kind: "path", D: "m16 9-5.5 5.5L8 12"},
	}},
	"CircleDashed": {"circle-dashed", []paint.Shape{
		{Kind: "path", D: "M10.1 2.182a10 10 0 0 1 3.8 0"},
		{Kind: "path", D: "M13.9 21.818a10 10 0 0 1-3.8 0"},
		{Kind: "path", D: "M17.609 3.721a10 10 0 0 1 2.69 2.7"},
		{Kind: "path", D: "M2.182 13.9a10 10 0 0 1 0-3.8"},
		{Kind: "path", D: "M20.279 17.609a10 10 0 0 1-2.7 2.69"},
		{Kind: "path", D: "M21.818 10.1a10 10 0 0 1 0 3.8"},
		{Kind: "path", D: "M3.721 6.391a10 10 0 0 1 2.7-2.69"},
		{Kind: "path", D: "M6.391 20.279a10 10 0 0 1-2.69-2.7"},
	}},
	"CircleAlert": {"circle-exclamation-point lucide-alert-circle lucide-circle-alert", []paint.Shape{
		{Kind: "circle", Cx: 12, Cy: 12, R: 10},
		{Kind: "path", D: "M12 8v4"}, {Kind: "path", D: "M12 16h.01"}}},
	"TriangleAlert": {"triangle-exclamation-point lucide-alert-triangle lucide-triangle-alert", []paint.Shape{{Kind: "path", D: "m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3"}, {Kind: "path", D: "M12 9v4"}, {Kind: "path", D: "M12 17h.01"}}},
	"Info":          {"info", []paint.Shape{{Kind: "circle", Cx: 12, Cy: 12, R: 10}, {Kind: "path", D: "M12 16v-4"}, {Kind: "path", D: "M12 8h.01"}}},
	"RefreshCw":     {"refresh-cw", []paint.Shape{{Kind: "path", D: "M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"}, {Kind: "path", D: "M21 3v5h-5"}, {Kind: "path", D: "M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"}, {Kind: "path", D: "M8 16H3v5"}}},
	"X":             {"x", []paint.Shape{{Kind: "path", D: "M18 6 6 18"}, {Kind: "path", D: "m6 6 12 12"}}},
}
