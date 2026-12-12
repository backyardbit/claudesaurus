//go:build darwin && skia

package shell

import (
	"context"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/markdown"
)

// ImageLoader runs off the page loop. The host resolves relative URLs and
// enforces its own file and network policy before returning encoded bytes.
type ImageLoader func(context.Context, string) ([]byte, error)

type images struct {
	ctx     context.Context
	cancel  context.CancelFunc
	entries map[string]*ui.Node
	pixels  int
	active  int
}

func (a *App) media() markdown.Media {
	m := a.Slots.Media
	load, schedule := a.Slots.LoadImage, a.Slots.Schedule
	if load == nil || schedule == nil || a.closed {
		return m
	}
	custom := m.Image
	m.Image = func(src, alt, title string) *ui.Node {
		if custom != nil {
			if n := custom(src, alt, title); n != nil {
				return n
			}
		}
		if src == "" || strings.HasPrefix(src, "data:") || a.closed {
			return nil
		}
		cache := &a.images
		if cache.ctx == nil {
			cache.ctx, cache.cancel = context.WithCancel(context.Background())
			cache.entries = make(map[string]*ui.Node)
		}
		if pic, found := cache.entries[src]; found {
			if pic == nil {
				return nil
			}
			// Reconciliation mutates the node. Only share immutable decoded pixels.
			n := *pic
			n.Attr = map[string]string{"src": src, "alt": alt, "title": title}
			return &n
		}
		// Each completion requests another frame, which admits the next images.
		if cache.active >= 2 || len(cache.entries) >= 256 {
			return nil
		}
		cache.entries[src] = nil
		cache.active++
		ctx := cache.ctx
		go func() {
			data, err := load(ctx, src)
			var pic *ui.Node
			if err == nil && ctx.Err() == nil && len(data) <= 32<<20 {
				pic = markdown.Picture(data, "", "")
			}
			if ctx.Err() != nil {
				return
			}
			schedule(func() {
				cache.active--
				if a.closed || pic == nil || !pic.Replaced {
					return
				}
				pixels := int(pic.IW * pic.IH)
				if cache.pixels+pixels <= 32<<20 {
					cache.pixels += pixels
					cache.entries[src] = pic
				}
			})
		}()
		return nil
	}
	return m
}
