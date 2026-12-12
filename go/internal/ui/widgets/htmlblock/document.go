// Package htmlblock hosts the sandboxed content of native code blocks.
// The timeline's code widget owns the header, tabs, copy and pending state.
package htmlblock

import (
	"encoding/base64"
	"encoding/xml"
	"html"
	"math"
	"strconv"
	"strings"
)

const baseStyle = "<style>html{color-scheme:light;background:white}body{margin:12px;font:15px/1.5 system-ui,sans-serif}</style>"

func document(language, source string) string {
	if language == "svg" || language == "svg-image" {
		// An image document, like React's <img>, disables SVG script execution.
		css := "body{margin:13.5px;text-align:center;line-height:24px}img{max-width:100%;max-height:420px}"
		if language == "svg-image" {
			css = "body{margin:0}img{display:block;width:100vw;height:100vh}"
		}
		source = `<style>` + css + `</style><img alt="SVG preview" src="data:image/svg+xml;base64,` + base64.StdEncoding.EncodeToString([]byte(source)) + `">`
	}
	return `<!doctype html><style>*{margin:0;border:0}iframe{display:block;width:100%;height:100vh}</style><iframe title="HTML preview" sandbox="allow-scripts allow-forms" srcdoc="` + html.EscapeString(baseStyle+source) + `"></iframe>`
}

// svgSize reads only the outer element. Relative, omitted or CSS-dependent
// lengths still need the browser's containing block and intrinsic sizing.
func svgSize(source string) (width, height float64) {
	d := xml.NewDecoder(strings.NewReader(source))
	for {
		tok, err := d.Token()
		if err != nil {
			return 0, 0
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if start.Name.Local != "svg" {
			return 0, 0
		}
		for _, a := range start.Attr {
			if a.Name.Space != "" {
				continue
			}
			if a.Name.Local == "style" && (strings.Contains(a.Value, "width") || strings.Contains(a.Value, "height")) {
				return 0, 0
			}
			if a.Name.Local != "width" && a.Name.Local != "height" {
				continue
			}
			v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(a.Value), "px"), 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
				return 0, 0
			}
			if a.Name.Local == "width" {
				width = v
			} else {
				height = v
			}
		}
		if width == 0 || height == 0 {
			return 0, 0
		}
		return width, height
	}
}
