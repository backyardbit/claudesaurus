package pr

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// Shiki 4.6.0 codeToTokens output for PR fixture lines and language samples in both Pierre themes.
func TestPierre(t *testing.T) {
	raw, e := os.ReadFile("testdata/pierre.golden")
	if e != nil {
		t.Fatal(e)
	}
	var tests []struct {
		File, Line string
		Dark       bool
		Spans      []ink
	}
	if e = json.Unmarshal(raw, &tests); e != nil || len(tests) == 0 {
		t.Fatal(e)
	}
	colors := func(tokens []ink) []string {
		var out []string
		for _, s := range tokens {
			for _, r := range s.Text {
				if r != ' ' && r != '\t' {
					out = append(out, string(r)+s.Color)
				}
			}
		}
		return out
	}
	for _, x := range tests {
		got := highlight(x.File, x.Line, x.Dark)
		var b strings.Builder
		for _, span := range got {
			b.WriteString(span.Text)
		}
		if b.String() != x.Line || !reflect.DeepEqual(colors(got), colors(x.Spans)) {
			t.Errorf("%s %q: got %v want %v", x.File, x.Line, got, x.Spans)
		}
	}
}
