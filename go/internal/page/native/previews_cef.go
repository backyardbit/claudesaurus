//go:build native && skia && darwin && cef

package native

import "github.com/backyardbit/claudesaurus/go/internal/ui/widgets/htmlblock"

func init() {
	openPreviews = func(wake func()) previews { return &htmlblock.Manager{Wake: wake} }
}
