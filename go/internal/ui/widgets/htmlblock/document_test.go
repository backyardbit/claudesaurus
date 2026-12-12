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

func TestSVGSize(t *testing.T) {
	for _, tc := range []struct {
		source string
		w, h   float64
	}{
		{`<?xml version="1.0"?><svg height="60px" width="220"/>`, 220, 60},
		{`<svg width="100%" height="60"/>`, 0, 0},
		{`<svg viewBox="0 0 20 40"/>`, 0, 0},
		{`<svg width="NaN" height="1"/>`, 0, 0},
	} {
		if w, h := svgSize(tc.source); w != tc.w || h != tc.h {
			t.Errorf("%s got %g x %g", tc.source, w, h)
		}
	}
}
