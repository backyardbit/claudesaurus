package jsfmt

import "testing"

// Characters that are awkward to keep literally in a source file.
var (
	lineSep = string(rune(0x2028))
	paraSep = string(rune(0x2029))
	bom     = string(rune(0xfeff))
	nbsp    = string(rune(0xa0))
	nel     = string(rune(0x85))
)

func TestQuoteMatchesJSONStringify(t *testing.T) {
	cases := map[string]string{
		"plain":                       `"plain"`,
		"a \"b\" \\ c":                `"a \"b\" \\ c"`,
		"<subagent-update> & more":    `"<subagent-update> & more"`,
		"line\nbreak\ttab\r":          `"line\nbreak\ttab\r"`,
		"\b\f\x01\x1f\x7f":            "\"\\b\\f\\u0001\\u001f\x7f\"",
		"…" + lineSep + paraSep + "🦖": "\"…" + lineSep + paraSep + "🦖\"",
	}
	for in, want := range cases {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestNumberMatchesJavaScript(t *testing.T) {
	cases := map[float64]string{
		0: "0", 1: "1", -7: "-7", 1.5: "1.5", 1000: "1000", 1e20: "100000000000000000000",
		1e21: "1e+21", 1.25e22: "1.25e+22", 0.000001: "0.000001", 1e-7: "1e-7", 1.5e-7: "1.5e-7",
		123456.789: "123456.789", 9007199254740991: "9007199254740991",
	}
	for in, want := range cases {
		if got := Number(in); got != want {
			t.Errorf("Number(%v) = %s, want %s", in, got, want)
		}
	}
}

func TestClipCountsUTF16Units(t *testing.T) {
	if got := Clip("abcdef", 5); got != "abcd…" {
		t.Errorf("Clip = %q", got)
	}
	if got := Clip("abcde", 5); got != "abcde" {
		t.Errorf("Clip = %q", got)
	}
	if Len("a🦖b") != 4 {
		t.Errorf("Len = %d", Len("a🦖b"))
	}
	if got := Slice("a🦖b", 3); got != "a🦖" {
		t.Errorf("Slice = %q", got)
	}
	// Half a pair is what Node writes for a lone surrogate: U+FFFD.
	if got := Slice("a🦖b", 2); got != "a\uFFFD" {
		t.Errorf("Slice = %q", got)
	}
}

func TestTrimAndCollapseUseJavaScriptWhiteSpace(t *testing.T) {
	if got := Trim(bom + nbsp + " hi" + lineSep + "\n"); got != "hi" {
		t.Errorf("Trim = %q", got)
	}
	if got := Trim(nel + "hi"); got != nel+"hi" {
		t.Errorf("Trim = %q", got)
	}
	if got := CollapseSpace("a \t\n b" + nbsp + "c"); got != "a b c" {
		t.Errorf("CollapseSpace = %q", got)
	}
}
