//go:build darwin && skia

package markdown

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

// Picture decodes bytes supplied by the page's image loader. Markdown never
// opens paths or issues network requests while building a tree.
func Picture(data []byte, alt, title string) *ui.Node {
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		if n := svgImage(data, alt, title); n != nil {
			return n
		}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > 16000000/cfg.Height {
		return ui.El("img", "", ui.Text(alt))
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ui.El("img", "", ui.Text(alt))
	}
	b := img.Bounds()
	pixels := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(pixels, pixels.Bounds(), img, b.Min, draw.Src)
	for i := 0; i < len(pixels.Pix); i += 4 {
		pixels.Pix[i], pixels.Pix[i+2] = pixels.Pix[i+2], pixels.Pix[i]
	}
	n := ui.El("img", "")
	n.Attr = map[string]string{"alt": alt, "title": title}
	n.Replaced = true
	n.IW, n.IH = float64(b.Dx()), float64(b.Dy())
	n.Aspect = n.IW / n.IH
	n.Content = bitmap{pixels.Pix, b.Dx(), b.Dy()}
	return n
}

type bitmap struct {
	data []byte
	w, h int
}

func (b bitmap) Paint(c paint.Canvas, n *ui.Node) {
	c.BGRA(b.data, b.w, b.h, imageBounds(c, n))
}

func imageBounds(c paint.Canvas, n *ui.Node) gfx.Rect {
	x, y, w, h := paint.SnapRect(n.X, n.Y, n.W, n.H)
	r := gfx.Rect{float32(x), float32(y), float32(w), float32(h)}
	c.ClipRRect(r, gfx.Uniform(float32(n.S.Radius*layout.Zoom)), true, false)
	return r
}

type vector struct {
	doc  string
	w, h float64
}

// SVG attachments are image documents. Skia draws their static contents
// without opening a browser or executing embedded scripts.
func svgImage(data []byte, alt, title string) *ui.Node {
	var root struct {
		XMLName xml.Name `xml:"svg"`
		Width   string   `xml:"width,attr"`
		Height  string   `xml:"height,attr"`
		ViewBox string   `xml:"viewBox,attr"`
	}
	if xml.Unmarshal(data, &root) != nil {
		return nil
	}
	parse := func(v string) float64 {
		x, _ := strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64)
		if !(x > 0 && x <= 1e6) {
			return 0
		}
		return x
	}
	w, h := parse(root.Width), parse(root.Height)
	if fields := strings.Fields(strings.ReplaceAll(root.ViewBox, ",", " ")); len(fields) == 4 {
		vw, vh := parse(fields[2]), parse(fields[3])
		if vw > 0 && vh > 0 {
			if w == 0 && h == 0 {
				w, h = vw, vh
			} else if w == 0 {
				w = h * vw / vh
			} else if h == 0 {
				h = w * vh / vw
			}
		}
	}
	if !(w > 0 && h > 0 && w <= 1e6 && h <= 1e6) {
		return nil
	}
	n := ui.El("img", "")
	n.Attr = map[string]string{"alt": alt, "title": title}
	n.Replaced, n.IW, n.IH, n.Aspect = true, w, h, w/h
	n.Content = vector{string(data), w, h}
	return n
}
func (v vector) Paint(c paint.Canvas, n *ui.Node) {
	if s, ok := c.(interface{ SVG(string, gfx.Rect) bool }); ok {
		r := imageBounds(c, n)
		w, h := float32(v.w), float32(v.h)
		c.Concat([6]float32{r[2] / w, 0, 0, r[3] / h, r[0], r[1]})
		s.SVG(v.doc, gfx.Rect{0, 0, w, h})
	}
}

func (r Renderer) Picture(src, alt, title string) *ui.Node {
	if scheme, rest, ok := strings.Cut(src, ":"); ok && strings.EqualFold(scheme, "data") {
		header, payload, ok := strings.Cut(rest, ",")
		header = strings.ToLower(header)
		if ok && strings.HasPrefix(header, "image/") && len(payload) <= 48<<20 {
			raw, err := url.PathUnescape(payload)
			if err == nil {
				data := []byte(raw)
				if strings.HasSuffix(header, ";base64") {
					raw = strings.NewReplacer(" ", "", "\t", "", "\n", "", "\r", "", "\f", "").Replace(raw)
					if strings.Contains(raw, "=") {
						data, err = base64.StdEncoding.DecodeString(raw)
					} else {
						data, err = base64.RawStdEncoding.DecodeString(raw)
					}
				}
				if err == nil {
					return Picture(data, alt, title)
				}
			}
		}
	} else if r.Image != nil {
		if n := r.Image(src, alt, title); n != nil {
			return n
		}
	}
	n := ui.El("img", "", ui.Text(alt))
	n.Attr = map[string]string{"src": src, "alt": alt, "title": title}
	return n
}

// Attachment decodes locally. For opaque SVGs with text, let the existing SVG
// image-document slot resolve system fonts, shaping and text anchors. Its
// white background is unsuitable for transparent images, which stay in Skia.
func (r Renderer) Attachment(key, src string) *ui.Node {
	n := r.Picture(src, "Attachment", "")
	v, ok := n.Content.(vector)
	if !ok || r.Controls == nil || r.Preview == nil || !v.opaqueLabels() {
		return n
	}
	view := r.Preview("attachment:"+key, "svg", v.doc)
	if view != nil && len(view.Kids) == 1 && view.Kids[0].Tag == "img" {
		if image, ok := view.Kids[0].Content.(paint.Content); ok {
			n.Content = clippedImage{image}
		}
	}
	return n
}

func (v vector) opaqueLabels() bool {
	if !strings.Contains(v.doc, "<text") || strings.Contains(v.doc, "<style") {
		return false
	}
	d := xml.NewDecoder(strings.NewReader(v.doc))
	for {
		t, err := d.Token()
		if err != nil {
			return false
		}
		start, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local != "svg" && start.Name.Local != "rect" {
			return false
		}
		width, height := false, false
		covers := func(s string, target float64) bool {
			value, err := strconv.ParseFloat(strings.TrimSuffix(s, "px"), 64)
			return s == "100%" || (err == nil && value >= target)
		}
		for _, a := range start.Attr {
			switch a.Name.Local {
			case "width":
				width = covers(a.Value, v.w)
			case "height":
				height = covers(a.Value, v.h)
			case "xmlns":
			case "fill":
				if len(a.Value) != 7 || a.Value[0] != '#' {
					return false
				}
				if _, err := strconv.ParseUint(a.Value[1:], 16, 24); err != nil {
					return false
				}
			default:
				return false
			}
		}
		if start.Name.Local == "rect" {
			return width && height
		}
	}
}

type clippedImage struct{ image paint.Content }

func (pic clippedImage) Paint(c paint.Canvas, n *ui.Node) {
	imageBounds(c, n)
	pic.image.Paint(c, n)
}
