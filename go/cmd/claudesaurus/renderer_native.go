//go:build darwin && skia && native && cef

package main

import (
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/cef"
	"github.com/backyardbit/claudesaurus/go/internal/page/native"
	"os"
)

func init() {
	page.Renderer = native.Open
	if os.Getenv("CLAUDESAURUS_RENDERER") == "cef" {
		page.Renderer = cef.Open
	}
}
