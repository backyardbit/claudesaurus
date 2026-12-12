package katex

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

func TestExpressions(t *testing.T) {
	data, err := os.ReadFile("../widgets/math/testdata/corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var expressions []struct {
		Tex     string
		Display bool
	}
	if err := json.Unmarshal(data, &expressions); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range expressions {
		seen[e.Tex] = true
		b, err := Layout(e.Tex, e.Display, 18.15, nil)
		if err != nil || len(b.Marks) == 0 || math.IsNaN(b.Width) || math.IsInf(b.Width, 0) || b.Width <= 0 {
			t.Errorf("%q: width=%g, marks=%d: %v", e.Tex, b.Width, len(b.Marks), err)
		}
	}
	if len(seen) < 200 {
		t.Errorf("only %d distinct expressions", len(seen))
	}
}

func TestRejectsInvalid(t *testing.T) {
	for _, src := range []string{`\unknown`, `\frac{1}`, `\sqrt{`, `\begin{matrix}a&b`, `\left(x`, `x^2^3`, strings.Repeat("{", 256)} {
		if _, err := Layout(src, true, 15, nil); err == nil {
			t.Errorf("accepted %q", src)
		}
	}
}

func FuzzLayout(f *testing.F) {
	for _, s := range []string{`{x}^{2}`, `\begin{array}{lr}x&y\\a&b\end{array}`, `\sqrt[3]{\frac{1}{x}}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { _, _ = Layout(s, true, 18, nil) })
}
