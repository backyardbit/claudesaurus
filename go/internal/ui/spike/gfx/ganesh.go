//go:build skia && darwin && !graphite

package gfx

/*
#cgo CXXFLAGS: -std=c++17 -I${SRCDIR}/../../../../../.tmp/skia -DSK_METAL -DSK_GANESH -Wno-deprecated-declarations
#cgo LDFLAGS: -L${SRCDIR}/../../../../../.tmp/skia/out/Release-macos-arm64
#cgo LDFLAGS: -lsvg -lskshaper -lskunicode_icu -lskunicode_core -lskia -lharfbuzz -licu -lexpat -lpng -lzlib -lwuffs -ljpeg -lwebp -lwebp_sse41 -lskcms
*/
import "C"

const GPUName = "metal"
