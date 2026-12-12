//go:build darwin && skia

package markdown

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/paint"
)

// Picture decodes bytes supplied by the page's image loader. Markdown never
// opens paths or issues network requests while building a tree.
func Picture(data []byte, alt, title string) *ui.Node {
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
	dst := gfx.Rect{float32(n.X), float32(n.Y), float32(n.W), float32(n.H)}
	if canvas, ok := c.(interface {
		BGRA([]byte, int, int, gfx.Rect)
	}); ok {
		canvas.BGRA(b.data, b.w, b.h, dst)
		return
	}
	// Older canvases have no bitmap operation. Limit their fallback to a
	// thumbnail and coalesce horizontal runs of the same color.
	scale := min(1, 128/math.Max(n.W, n.H))
	w, h := int(math.Round(n.W*scale)), int(math.Round(n.H*scale))
	if w < 1 || h < 1 {
		return
	}
	sample := func(x, y int) gfx.Color {
		i := 4 * ((y*b.h/h)*b.w + x*b.w/w)
		return gfx.Color{float32(b.data[i+2]) / 255, float32(b.data[i+1]) / 255, float32(b.data[i]) / 255, float32(b.data[i+3]) / 255}
	}
	dx, dy := n.W/float64(w), n.H/float64(h)
	for y := range h {
		for x := 0; x < w; {
			color := sample(x, y)
			end := x + 1
			for end < w && sample(end, y) == color {
				end++
			}
			if color[3] != 0 {
				c.FillRRect(gfx.Rect{float32(n.X + float64(x)*dx), float32(n.Y + float64(y)*dy), float32(float64(end-x) * dx), float32(dy)}, gfx.Radii{}, color, false)
			}
			x = end
		}
	}
}

func (r Renderer) Picture(src, alt, title string) *ui.Node {
	if r.Image != nil {
		if n := r.Image(src, alt, title); n != nil {
			return n
		}
	}
	if strings.HasPrefix(src, "data:image/") {
		if _, payload, ok := strings.Cut(src, ";base64,"); ok {
			data, err := base64.StdEncoding.DecodeString(payload)
			if err == nil {
				n := Picture(data, alt, title)
				if n.Replaced {
					scale := min(1, 240/n.IW, 180/n.IH)
					n.IW *= scale
					n.IH *= scale
				}
				return n
			}
		}
	}
	n := ui.El("img", "", ui.Text(alt))
	n.Attr = map[string]string{"src": src, "alt": alt, "title": title}
	return n
}
