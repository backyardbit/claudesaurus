//go:build darwin && skia

package math

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	"github.com/backyardbit/claudesaurus/go/internal/ui/katex"
)

func TestChromium(t *testing.T) {
	dir := os.Getenv("KATEX_ORACLE")
	if dir == "" {
		t.Skip("set KATEX_ORACLE=run with Python Playwright installed")
	}
	if dir == "run" {
		dir = t.TempDir()
		if out, err := exec.Command("python3", "testdata/oracle.py", dir).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		} else {
			t.Log(string(out))
		}
	}
	var corpus []struct {
		Tex                  string
		Display              bool
		Width, Height, Depth float64
	}
	data, err := os.ReadFile(filepath.Join(dir, "oracle.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	var img image.Image
	c, err := gfx.NewSurface(800, 224, gfx.Metal)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	boxes, pixels, total := 0, 0, 0
	for i, item := range corpus {
		if i%40 == 0 {
			file, err := os.Open(filepath.Join(dir, fmt.Sprintf("%d.png", i/40)))
			if err != nil {
				t.Fatal(err)
			}
			img, err = png.Decode(file)
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		const size = 15 * 1.21 * 2
		b, err := katex.Layout(item.Tex, item.Display, size, advance)
		if err != nil {
			t.Error(item.Tex, err)
			continue
		}
		w, h, d := dimensions(b, size)

		match := w == item.Width && h == item.Height && d == item.Depth
		if match {
			boxes++
		}
		c.Clear(gfx.Color{1, 1, 1, 1})
		draw(c, b, 16, 112, gfx.Color{0, 0, 0, 1})
		got := c.Image()
		diff := 0
		for y := range 224 {
			for x := range 800 {
				r, g, b, a := img.At(x, (i%40)*224+y).RGBA()
				j := y*got.Stride + x*4
				if [4]byte(got.Pix[j:j+4]) != [4]byte{byte(b >> 8), byte(g >> 8), byte(r >> 8), byte(a >> 8)} {
					diff++
				}
			}
		}
		if diff == 0 {
			pixels++
		}
		total += diff
		if !match || diff > 0 || i < 4 {
			t.Logf("%d %s: Δw,h,d %g %g %g diff %d", i, item.Tex, w-item.Width, h-item.Height, d-item.Depth, diff)
		}
	}
	if len(corpus) < 200 || boxes != len(corpus) || pixels != len(corpus) {
		t.Fail()
	}
	t.Logf("%d cases: %d exact boxes, %d exact images, %d different pixels", len(corpus), boxes, pixels, total)
}

// The checked-in golden pairs the currency dollar with the next dollar.
// Measure its actual KaTeX regions independently of paragraph wrapping.
// Slot origins are .base DOM positions in the 800x600, 2x Chromium capture.
// Display equations center within the 790 CSS px scrollport.
func TestMarkdownTableMath(t *testing.T) {
	f, err := os.Open("../../../../../spec/golden/markdown-table-math.png")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	want, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	c, err := gfx.NewSurface(1600, 1200, gfx.Metal)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Clear(gfx.Color{250. / 255, 250. / 255, 250. / 255, 1})
	for _, slot := range []struct {
		tex     string
		x, y    float64
		bounds  image.Rectangle
		display bool
	}{
		{"5 a month, and the fit is ", 288.625, 337.296875, image.Rect(287, 326, 635, 390), false},
		{"with error", 951.109375, 337.296875, image.Rect(951, 326, 1111, 390), false},
		{`\sum_{n=1}^{\infty} \frac{1}{n^2} = \frac{\pi^2}{6}`, 691.453125, 419.84375, image.Rect(670, 410, 910, 535), true},
		{`\nabla \cdot \mathbf{E} = \frac{\rho}{\varepsilon_0}`, 703.765625, 567.78125, image.Rect(670, 550, 910, 655), true},
	} {
		b, err := katex.Layout(slot.tex, slot.display, 36.3, advance)
		if err != nil {
			t.Fatal(err)
		}
		w, h, d := dimensions(b, 36.3)
		draw(c, b, slot.x, slot.y+h, gfx.Color{31. / 255, 35. / 255, 40. / 255, 1})
		got := c.Image()
		diff := 0
		bounds := image.Rectangle{}
		for y := slot.bounds.Min.Y; y < slot.bounds.Max.Y; y++ {
			for x := slot.bounds.Min.X; x < slot.bounds.Max.X; x++ {
				r, g, b, _ := want.At(x, y).RGBA()
				i := got.PixOffset(x, y)
				if [3]byte(got.Pix[i:i+3]) != [3]byte{byte(r >> 8), byte(g >> 8), byte(b >> 8)} {
					diff++
					bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		t.Log(slot.tex, w, h, d, diff, bounds)
		if diff != 0 {
			t.Errorf("%s: %d different pixels in %v", slot.tex, diff, bounds)
		}
	}
}
