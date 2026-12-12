//go:build darwin && skia

package composer

import (
	"bytes"
	"embed"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

//go:generate sh -c "cp ../../../../../src/ui/agents/*.svg logos/"
//go:embed logos/*.svg
var assets embed.FS

type logo struct {
	doc  string
	mask bool
}

func mark(id, name string) *node {
	v := state.AgentLogo(id, name)
	if v.Asset == "" {
		return span("agent-mark", v.Initial)
	}
	data, err := assets.ReadFile("logos/" + v.Asset + ".svg")
	if err != nil {
		return span("agent-mark", name)
	}
	n := el("span", "agent-logo")
	doc := strings.ReplaceAll(string(data), "1em", "100%")
	if v.Asset == "antigravity" {
		// The white mask path never extends above y=1. Allow the full
		// viewBox for its offscreen surface so SkSVGDOM samples the
		// Gaussian filters before clipping, as Blink does.
		doc = strings.Replace(doc, `<mask height="23"`, `<mask height="24"`, 1)
		doc = strings.Replace(doc, `x="0" y="1"><path`, `x="0" y="0"><path`, 1)
	}
	n.Content = logo{doc, v.Mask}
	if v.Asset == "claude" {
		var svg struct {
			Path struct {
				D    string `xml:"d,attr"`
				Fill string `xml:"fill,attr"`
			} `xml:"path"`
		}
		if xml.Unmarshal(data, &svg) == nil {
			color := style.Color(svg.Path.Fill)
			n.Content = &paint.Background{SVG: &paint.SVG{ViewBox: [4]float64{0, 0, 24, 24}, Root: &paint.Shape{Kind: "path", D: svg.Path.D, Fill: &color}}}
		}
	}
	outer := el("span", "agent-mark", n)
	outer.Attr = attrs{"title": name}
	return outer
}

func bounds(n *node) gfx.Rect {
	x, y := math.Round(n.X), math.Round(n.Y)
	return gfx.Rect{float32(x), float32(y), float32(math.Round(n.X+n.W) - x), float32(math.Round(n.Y+n.H) - y)}
}

func (l logo) Paint(c paint.Canvas, n *node) {
	if s, ok := c.(interface{ SVG(string, gfx.Rect) bool }); ok {
		color := n.S.Color
		if l.mask {
			color = style.Color(n.Vars["--fg"])
			c.SaveLayerAlpha(1)
			defer c.Restore()
		}
		doc := strings.ReplaceAll(l.doc, "currentColor", fmt.Sprintf("#%02x%02x%02x", int(color.R*255), int(color.G*255), int(color.B*255)))
		r := bounds(n)
		c.ClipRRect(r, gfx.Radii{}, false, false)
		x, y, w, h := paint.BackgroundRect(n)
		s.SVG(doc, gfx.Rect{float32(x), float32(y), float32(w), float32(h)})
	}
}

// Lucide paths, with the stroke resolved on the retained node after cascade.
var paths = map[string]string{
	"x":                  "M18 6 6 18|M6 6l12 12",
	"arrow-up":           "m5 12 7-7 7 7|M12 19V5",
	"check":              "M20 6 9 17l-5-5",
	"sliders-horizontal": "M10 5H3|M12 19H3|M14 3v4|M16 17v4|M21 12h-9|M21 19h-5|M21 5h-7|M8 10v4|M8 12H3",
	"corner-down-left":   "M20 4v7a4 4 0 0 1-4 4H4m5-5-5 5 5 5",
	"refresh-cw":         "M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8m0-5v5h-5m5 4a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16m5 0H3v5",
	"download":           "M12 15V3|M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4|m7 10 5 5 5-5",
	"folder-kanban":      "M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.93a2 2 0 0 1-1.66-.9l-.82-1.2A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13c0 1.1.9 2 2 2Z|M8 10v4|M12 10v2|M16 10v6",
}

type glyph string

func icon(name string, size float64) *node {
	n := el("svg", "lucide lucide-"+name)
	n.Replaced, n.IW, n.IH, n.Aspect, n.Content = true, size, size, 1, glyph(name)
	return n
}

func (g glyph) Paint(c paint.Canvas, n *node) {
	r := bounds(n)
	scale := float32(min(n.W, n.H) / 24)
	c.Concat([6]float32{scale, 0, 0, scale, r[0], r[1]})
	color := gfx.Color(n.Parent.S.Color.Float32())
	if g == "square" {
		// Lucide's filled, stroked <rect x="3" y="3" width="18" height="18" rx="2">.
		c.FillRRect(gfx.Rect{3, 3, 18, 18}, gfx.Uniform(2), color, true)
		c.FillDRRect(gfx.Rect{2, 2, 20, 20}, gfx.Uniform(3), gfx.Rect{4, 4, 16, 16}, gfx.Uniform(1), color, true)
		return
	}
	for path := range strings.SplitSeq(paths[string(g)], "|") {
		c.Path(path, nil, &gfx.Stroke{Color: color, Width: 2, Cap: 1, Join: 1})
	}
}

type thumbnail struct{ pixels *image.NRGBA }

func decode(data string) *thumbnail {
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 32000000/cfg.Height {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	dst := image.NewNRGBA(src.Bounds())
	draw.Draw(dst, dst.Bounds(), src, src.Bounds().Min, draw.Src)
	return &thumbnail{dst}
}

func (t *thumbnail) Paint(c paint.Canvas, n *node) {
	if s, ok := c.(interface{ Bitmap(*image.NRGBA, gfx.Rect) }); ok {
		r := bounds(n)
		b := float32(n.S.Border[0] * layout.Zoom)
		r[0] += b
		r[1] += b
		r[2] -= 2 * b
		r[3] -= 2 * b
		c.ClipRRect(r, gfx.Uniform(float32(n.S.Radius*layout.Zoom)-b), true, false)
		s.Bitmap(t.pixels, r)
	}
}

func (w *Widget) attachments(parent *node, files []p.PromptImage) {
	if len(files) == 0 {
		w.thumbnails = nil
		return
	}
	list := div("attachments")
	parent.Add(list)
	cache := map[string]*thumbnail{}
	for i, file := range files {
		t, ok := w.thumbnails[file.Data]
		if !ok {
			t = decode(file.Data)
		}
		cache[file.Data] = t
		img := el("img", "")
		img.Replaced = true
		img.Aspect = 1
		if t != nil {
			r := t.pixels.Bounds()
			img.Aspect = float64(r.Dx()) / float64(r.Dy())
			img.Content = t
		}
		list.Add(div("attachment", img, button("icon-button", "Remove attachment", func() { w.chat.Composer.RemoveImage(i); w.Focus() }, icon("x", 12))))
	}
	w.thumbnails = cache
}
