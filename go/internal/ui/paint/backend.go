//go:build skia && darwin

package paint

import (
	"image"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
)

// Canvas separates widget painting from the Skia context and surface lifecycle.
type Canvas interface {
	Close()
	Clear(gfx.Color)
	Save()
	Restore()
	SaveLayerAlpha(float32)
	Concat([6]float32)
	ClipPath(string)
	ClipRRect(gfx.Rect, gfx.Radii, bool, bool)
	StepGradient(gfx.Rect, gfx.Color, gfx.Color, float32)
	FillRRect(gfx.Rect, gfx.Radii, gfx.Color, bool)
	FillDRRect(gfx.Rect, gfx.Radii, gfx.Rect, gfx.Radii, gfx.Color, bool)
	BlurRRect(gfx.Rect, gfx.Radii, gfx.Color, float32)
	Path(string, *gfx.Color, *gfx.Stroke)
	Oval(float32, float32, float32, float32, *gfx.Color, *gfx.Stroke)
	Image() *image.NRGBA
	SetImage(*image.NRGBA)
	BGRA([]byte, int, int, gfx.Rect)
	Text(gfx.Font, float32, float32, string, string, float32, float32, gfx.Color, gfx.TextStyle)
}

type Backend func(w, h int) (Canvas, error)

func Metal(w, h int) (Canvas, error) { return gfx.NewSurface(w, h, gfx.Metal) }

func CPU(w, h int) (Canvas, error) { return gfx.NewSurface(w, h, gfx.CPU) }
