//go:build darwin

// Command claudesaurus-cef is cmd/claudesaurus with the CEF page renderer: the same program,
// with CEF given the main thread (it starts only when a page opens). It is what
// cmd/claudesaurus's main becomes once the renderer is chosen:
//
//	import _ "github.com/backyardbit/claudesaurus/go/internal/page/cef"
//	func main() { cef.Main(cef.Config{Lazy: true}, func() int { return launcher.Main(app.Apps()) }) }
//
// Build it into its app bundle with go/internal/page/cef/build.sh claudesaurus ./internal/page/cef/cmd/claudesaurus-cef.
package main

import (
	"os"
	"path/filepath"

	"github.com/backyardbit/claudesaurus/go/internal/app"
	"github.com/backyardbit/claudesaurus/go/internal/launcher"
	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
)

func main() {
	logFile := filepath.Join(os.TempDir(), "claudesaurus-cef.log")
	cef.Main(cef.Config{Lazy: true, LogFile: logFile}, func() int {
		return launcher.Main(app.Apps())
	})
}
