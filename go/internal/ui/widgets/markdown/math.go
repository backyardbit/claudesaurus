package markdown

import (
	"bytes"
	"html"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Parse before emphasis and backslash escapes so TeX arrives at the math
// renderer unchanged. Goldmark has already excluded inline and fenced code.
type mathParser struct{}

func (mathParser) Trigger() []byte { return []byte{'$'} }
func (mathParser) Parse(_ ast.Node, r text.Reader, _ parser.Context) ast.Node {
	line, _ := r.PeekLine()
	delim := "$"
	class := "math-inline"
	if bytes.HasPrefix(line, []byte("$$")) {
		delim = "$$"
		class = "math-display"
	}
	row, seg := r.Position()
	r.Advance(len(delim))
	var buf strings.Builder
	for {
		line, _ = r.PeekLine()
		if line == nil {
			r.SetPosition(row, seg)
			return nil
		}
		if i := bytes.Index(line, []byte(delim)); i >= 0 {
			buf.Write(line[:i])
			r.Advance(i + len(delim))
			n := ast.NewString([]byte(`<code class="language-math ` + class + `">` + html.EscapeString(strings.TrimSpace(buf.String())) + `</code>`))
			n.SetCode(true)
			return n
		}
		buf.Write(line)
		r.AdvanceLine()
	}
}
