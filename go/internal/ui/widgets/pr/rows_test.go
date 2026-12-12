package pr

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"reflect"
	"testing"
)

func TestRows(t *testing.T) {
	f := state.ParsePatch("--- a/x\n+++ b/x\n@@ -3,3 +3,2 @@\n-a\n-b\n+c\n d\n")[0]
	m := Build(f, true, "", nil)
	if !reflect.DeepEqual(m.Rows, []Row{{-1, -1, 2}, {0, 2, 0}, {1, -1, 0}, {3, 3, 0}}) {
		t.Fatal(m.Rows)
	}
	m = Build(f, false, "x\ny\nc\nd\nz\n", map[int]int{1: 2, 5: 1})
	if len(m.Rows) != 7 || m.File.Rows[6].OldLine != 6 || m.File.Rows[6].Text != "z" {
		t.Fatal(m)
	}
	if m.File.Position(3, "right").Kind != "added" {
		t.Fatal(m)
	}
}
func TestWindow(t *testing.T) {
	m := Model{Rows: make([]Row, 100000)}
	a, b := m.Window(20000, 400, 20)
	if a != 994 || b != 1026 {
		t.Fatal(a, b)
	}
}

func TestInlineChanges(t *testing.T) {
	for _, split := range []bool{false, true} {
		f := state.ParsePatch("--- a/x\n+++ b/x\n@@ -1 +1 @@\n-import 猫 from 'a'\n+import β from 'b'\n")[0]
		m := Build(f, split, "", nil)
		if m.partners[0] != 1 || len(m.partners) != 2 {
			t.Fatal(m)
		}
		a, b := m.File.Rows[0].Text, m.File.Rows[1].Text
		mask := changes(a, b)
		var got []byte
		for i, v := range mask {
			if v {
				got = append(got, a[i])
			}
		}
		if string(got) != "猫a" {
			t.Fatalf("marked %q", got)
		}
	}
}

func TestContiguousEmphasis(t *testing.T) {
	a, b := `  const source = readFileSync(path, "utf8");`, `  return parseNative(path);`
	for _, test := range []struct{ line, other, want string }{{a, b, `const source = readFileSync, "utf8"`}, {b, a, "return parseNative"}} {
		var got []byte
		for i, changed := range changes(test.line, test.other) {
			if changed {
				got = append(got, test.line[i])
			}
		}
		if string(got) != test.want {
			t.Errorf("marked %q want %q", got, test.want)
		}
	}
}

func TestClosingBlockScope(t *testing.T) {
	f := state.DiffFile{Name: "example.ts", Rows: []state.DiffRow{{Kind: "remove", Text: "function f() {"}, {Kind: "add", Text: "}"}, {Kind: "remove", Text: "}"}}}
	for _, darkMode := range []bool{false, true} {
		palette := light()
		if darkMode {
			palette = dark()
		}
		if got := highlightRow(f, 1, darkMode); !reflect.DeepEqual(got, highlight(f.Name, "}", darkMode)) {
			t.Fatalf("scope crossed diff sides: %v", got)
		}
		if got := highlightRow(f, 2, darkMode); len(got) != 1 || got[0].Color != palette["punctuation"] {
			t.Fatalf("closing block: %v", got)
		}
	}
}
