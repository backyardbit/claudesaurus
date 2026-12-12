//go:build native && skia && darwin

package native

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/shell"
)

// Resolve relative sources against the same file URL used by the CEF page.
// The shell owns cancellation, decoding, concurrency and the pixel cache.
func imageLoader(o page.Options) shell.ImageLoader {
	path, err := filepath.Abs(filepath.Join(o.PagesDir, o.HTML))
	base := url.URL{Scheme: "file", Path: path}
	client := http.Client{Timeout: 15 * time.Second}
	return func(ctx context.Context, src string) ([]byte, error) {
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		u, err := base.Parse(src)
		if err != nil {
			return nil, err
		}
		var r io.ReadCloser
		switch u.Scheme {
		case "file":
			if u.Host != "" && u.Host != "localhost" {
				return nil, errors.New("nonlocal file URL")
			}
			info, err := os.Stat(u.Path)
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() {
				return nil, errors.New("image must be a regular file")
			}
			r, err = os.Open(u.Path)
			if err != nil {
				return nil, err
			}
		case "https", "http":
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
			if err != nil {
				return nil, err
			}
			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			if resp.StatusCode/100 != 2 {
				resp.Body.Close()
				return nil, fmt.Errorf("image request returned %s", resp.Status)
			}
			r = resp.Body
		default:
			return nil, errors.New("unsupported image URL")
		}
		defer r.Close()
		const limit = 32 << 20
		data, err := io.ReadAll(io.LimitReader(r, limit+1))
		if len(data) > limit {
			return nil, errors.New("image exceeds 32 MiB")
		}
		return data, err
	}
}
