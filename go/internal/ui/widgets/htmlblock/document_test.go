package htmlblock

import (
	"html"
	"strings"
	"testing"
)

func TestSandbox(t *testing.T) {
	raw := `"></iframe><script>alert(1)</script>&`
	d := document("html", raw)
	if strings.Count(d, "<iframe") != 1 || strings.Contains(d, "<script") || !strings.Contains(d, `sandbox="allow-scripts allow-forms"`) || !strings.Contains(html.UnescapeString(d), baseStyle+raw) {
		t.Fatal(d)
	}
	if strings.Contains(html.UnescapeString(document("svg", raw)), "<script") {
		t.Fatal("active SVG")
	}
}
