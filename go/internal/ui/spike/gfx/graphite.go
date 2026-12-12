//go:build skia && darwin && graphite

package gfx

/*
#cgo CXXFLAGS: -std=c++20 -DNDEBUG -DSK_GRAPHITE -DSK_DAWN -DSK_DAWN_HAS_METAL -DSK_CANVAS_SAVE_RESTORE_PREALLOC_COUNT=16 -DSK_R32_SHIFT=16 -DSK_GAMMA_SRGB -DSK_GAMMA_CONTRAST=0.0
#cgo CXXFLAGS: -I${SRCDIR}/../../../../../.tmp/skia160 -I${SRCDIR}/../../../../../.tmp/skia160/third_party/externals/dawn/include -I${SRCDIR}/../../../../../.tmp/skia160/out/Release/gen/third_party/dawn/include
#cgo LDFLAGS: -L${SRCDIR}/../../../../../.tmp/skia160/out/Release
#cgo LDFLAGS: -lsvg -lskresources -lskshaper -lskunicode_icu -lskunicode_core -lskia -lharfbuzz -licu -lexpat -lskcms -ldawn_combined
#cgo LDFLAGS: -framework IOSurface -framework QuartzCore -framework IOKit -framework CoreVideo
*/
import "C"

const GPUName = "graphite"
