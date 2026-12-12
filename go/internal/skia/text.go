//go:build skia && darwin

// Package skia bridges a single left-to-right run to macOS Skia.
package skia

/*
#cgo CXXFLAGS: -std=c++20 -DNDEBUG
#cgo !ganesh CXXFLAGS: -I${SRCDIR}/../../../.tmp/skia160 -DSK_CANVAS_SAVE_RESTORE_PREALLOC_COUNT=16 -DSK_R32_SHIFT=16
#cgo !ganesh LDFLAGS: -L${SRCDIR}/../../../.tmp/skia160/out/Release -ldawn_combined -framework Metal -framework IOSurface -framework QuartzCore -framework IOKit -framework CoreVideo
#cgo ganesh CXXFLAGS: -I${SRCDIR}/../../../.tmp/skia
#cgo ganesh LDFLAGS: -L${SRCDIR}/../../../.tmp/skia/out/Release-macos-arm64
#cgo LDFLAGS: -lskia -lharfbuzz -framework CoreText -framework CoreGraphics -framework CoreFoundation -framework Foundation -framework ImageIO -framework CoreServices
#include <stdlib.h>
float run(unsigned char*,int,int,const char*,const char*,float,int,float,float,int,float*);
*/
import "C"
import (
	"image"
	"unsafe"
)

// Run shapes one run and returns advance and rounded ascent minus rounded descent.
// A nil destination measures only. An empty path selects Apple Color Emoji.
func Run(dst *image.RGBA, path, s string, size float32, weight int, x, y float32, gray byte) (float32, float32) {
	p, t := C.CString(path), C.CString(s)
	defer C.free(unsafe.Pointer(p))
	defer C.free(unsafe.Pointer(t))
	var pixels *C.uchar
	var w, h int
	if dst != nil {
		if dst.Stride != dst.Rect.Dx()*4 {
			panic("expected packed RGBA")
		}
		pixels = (*C.uchar)(&dst.Pix[0])
		w = dst.Rect.Dx()
		h = dst.Rect.Dy()
	}
	var height C.float
	advance := C.run(pixels, C.int(w), C.int(h), p, t, C.float(size), C.int(weight), C.float(x), C.float(y), C.int(gray), &height)
	if advance < 0 {
		panic("cannot render " + path)
	}
	return float32(advance), float32(height)
}
