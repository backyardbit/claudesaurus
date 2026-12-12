//go:build native && skia && darwin && cef

package main

import "github.com/backyardbit/claudesaurus/go/internal/page/cef"

func init() {
	launch = func() { cef.Main(cef.Config{Lazy: true}, func() int { run(); return 0 }) }
}
