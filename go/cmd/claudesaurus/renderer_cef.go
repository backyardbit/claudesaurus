//go:build cef

package main

// The CEF renderer draws the pages. It is linked in with `go build -tags cef`, which needs cgo,
// and makes itself page.Renderer when it is; without the tag the program has no renderer and
// its pages can only be driven as JSON lines (see internal/page/README.md).
import _ "github.com/backyardbit/claudesaurus/go/internal/page/cef"
