//go:build cef

package main

import (
	"github.com/backyardbit/claudesaurus/go/internal/app"
	"github.com/backyardbit/claudesaurus/go/internal/launcher"
	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
)

// CEF needs the main thread, but only a child that opens a page needs CEF.
func main() {
	cef.Main(cef.Config{Lazy: true}, func() int { return launcher.Main(app.Apps()) })
}
