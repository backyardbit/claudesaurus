// Package htmlblock hosts the sandboxed content of native code blocks.
// The timeline's code widget owns the header, tabs, copy and pending state.
package htmlblock

import (
	"encoding/base64"
	"html"
)

const baseStyle = "<style>html{color-scheme:light;background:white}body{margin:12px;font:15px/1.5 system-ui,sans-serif}</style>"

func document(language, source string) string {
	if language == "svg" {
		// An image document, like React's <img>, disables SVG script execution.
		source = `<style>body{margin:13.5px;text-align:center;line-height:24px}img{max-width:100%;max-height:420px}</style><img alt="SVG preview" src="data:image/svg+xml;base64,` + base64.StdEncoding.EncodeToString([]byte(source)) + `">`
	}
	return `<!doctype html><style>*{margin:0;border:0}iframe{display:block;width:100%;height:100vh}</style><iframe title="HTML preview" sandbox="allow-scripts allow-forms" srcdoc="` + html.EscapeString(baseStyle+source) + `"></iframe>`
}
