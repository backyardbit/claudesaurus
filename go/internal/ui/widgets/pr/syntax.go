package pr

//go:generate go run ../../../../cmd/ui-pierre

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	re "github.com/dlclark/regexp2"
)

// TextMate grammars use ordered include lists. Resolve only the active
// context and lazily compile the regexes it reaches.
type pattern struct {
	Name, ContentName, Include, Match, Begin, End string
	Patterns                                      []*pattern
	Captures, BeginCaptures, EndCaptures          map[string]*pattern
	once                                          sync.Once
	start, end                                    *re.Regexp
}
type grammar struct {
	pattern
	Repository map[string]*pattern
}
type theme map[string]string
type ink struct{ Text, Color string }

var syntax = sync.OnceValue(func() map[string]json.RawMessage {
	b, e := base64.StdEncoding.DecodeString(syntaxData)
	if e != nil {
		panic(e)
	}
	z, e := gzip.NewReader(bytes.NewReader(b))
	if e != nil {
		panic(e)
	}
	defer z.Close()
	var data map[string]json.RawMessage
	if e = json.NewDecoder(z).Decode(&data); e != nil {
		panic(e)
	}
	return data
})

func palette(name string) theme {
	var d struct {
		Colors      map[string]string
		TokenColors []struct {
			Scope    any
			Settings struct{ Foreground string }
		}
	}
	if e := json.Unmarshal(syntax()[name], &d); e != nil {
		panic(e)
	}
	result := theme{"": d.Colors["editor.foreground"]}
	for _, x := range d.TokenColors {
		add := func(s string) {
			if x.Settings.Foreground != "" {
				result[s] = x.Settings.Foreground
			}
		}
		switch v := x.Scope.(type) {
		case string:
			add(v)
		case []any:
			for _, s := range v {
				add(s.(string))
			}
		}
	}
	return result
}

var light = sync.OnceValue(func() theme { return palette("light") })
var dark = sync.OnceValue(func() theme { return palette("dark") })

// A qualified parent selector beats a generic capture scope.
func (t theme) childColor(parent, child string) string {
	for child != "" {
		if c := t[parent+" "+child]; c != "" {
			return c
		}
		i := strings.LastIndexByte(child, '.')
		if i < 0 {
			break
		}
		child = child[:i]
	}
	return ""
}

func (t theme) color(scope, base string) string {
	if strings.Contains(scope, " ") {
		for _, key := range strings.Fields(scope) {
			base = t.color(key, base)
		}
		return base
	}
	for scope != "" {
		if c := t[scope]; c != "" {
			return c
		}
		i := strings.LastIndexByte(scope, '.')
		if i < 0 {
			break
		}
		scope = scope[:i]
	}
	return base
}

// Parse each grammar on its first visible file. Aliases share compiled patterns.
var grammars = sync.OnceValue(func() map[string]func() *grammar {
	result := map[string]func() *grammar{}
	for name, exts := range map[string]string{
		"typescript": "ts mts cts", "javascript": "js mjs cjs", "go": "go", "python": "py pyi",
		"tsx": "tsx", "jsx": "jsx", "json": "json", "jsonc": "jsonc", "yaml": "yaml yml", "toml": "toml",
		"rust": "rs", "java": "java", "c": "c h", "cpp": "cc cpp cxx hpp hxx hh", "csharp": "cs",
		"css": "css", "sql": "sql", "ruby": "rb", "shellscript": "sh bash zsh",
	} {
		load := sync.OnceValue(func() *grammar {
			var g grammar
			if err := json.Unmarshal(syntax()[name], &g); err != nil {
				panic(err)
			}
			return &g
		})
		for _, ext := range strings.Fields(exts) {
			result[ext] = load
		}
	}
	return result
})

func compile(s string) *re.Regexp {
	if s == "" {
		return nil
	}
	// regexp2 has no Oniguruma subexpression calls. Expand Go's generic
	// type brackets up to four levels without introducing capture groups.
	if strings.Contains(s, `\g<brackets>`) {
		nested := `\[[^]\[]*]`
		for range 3 {
			nested = `\[(?:[^]\[]|` + nested + `)*]`
		}
		s = strings.ReplaceAll(s, `\g<brackets>`, nested)
	}
	s = strings.NewReplacer("+{0,1}", "*", `\h`, "[a-fA-F0-9]", "[:alnum:]", `\p{L}\p{N}`, "[:alpha:]", `\p{L}`, "[:digit:]", `\d`, "[:space:]", `\s`, "[:word:]", `\w`).Replace(s)
	// Oniguruma possessive whitespace and C-style comment repeats are atomic groups in regexp2.
	s = strings.NewReplacer(`(?:[^*]++|\*+(?!/))*+`, `(?>(?:(?>[^*]+)|\*+(?!/))*)`, `[\t ]++`, `(?>[\t ]+)`, `\s*+`, `(?>\s*)`, `\s++`, `(?>\s+)`).Replace(s)
	r, e := re.Compile(s, re.Multiline)
	if e != nil {
		return nil
	}
	r.MatchTimeout = 30 * time.Millisecond
	return r
}
func (p *pattern) prepare() {
	p.once.Do(func() {
		s := p.Match
		if s == "" {
			s = p.Begin
		}
		p.start = compile(s)
		p.end = compile(p.End)
	})
}

type scope struct {
	rule  *pattern
	color string
}

func (g *grammar) scan(line string, t theme) []ink {
	src := []rune(line + "\n")
	colors := make([]string, len(src))
	if !g.scanRange(src, colors, t, scope{&g.pattern, t[""]}, 0, 0) {
		return nil
	}
	var result []ink
	for i := 0; i < len(src)-1; {
		if colors[i] == "" {
			return nil
		}
		j := i + 1
		for j < len(src)-1 && colors[j] == colors[i] {
			j++
		}
		result = append(result, ink{string(src[i:j]), colors[i]})
		i = j
	}
	return result
}
func (g *grammar) scanRange(src []rune, colors []string, t theme, initial scope, pos, depth int) bool {
	stack := []scope{initial}
	// Limit zero-width begin/end recursion on unsupported Oniguruma patterns.
	for steps := 0; pos < len(src) && steps < 6*len(src)+24; steps++ {
		current := stack[len(stack)-1]
		var best *re.Match
		var hit *pattern
		consider := func(r *re.Regexp, p *pattern) {
			if r == nil || best != nil && best.Index == pos {
				return
			}
			if x, e := r.FindRunesMatchStartingAt(src, pos); e == nil && x != nil && (best == nil || x.Index < best.Index) {
				best = x
				hit = p
			}
		}
		consider(current.rule.end, nil)
		seen := map[*pattern]bool{}
		var walk func(*pattern)
		walk = func(x *pattern) {
			if x == nil || seen[x] || best != nil && best.Index == pos {
				return
			}
			seen[x] = true
			if x.Include != "" {
				if x.Include == "$self" || x.Include == "$base" {
					walk(&g.pattern)
				} else {
					walk(g.Repository[strings.TrimPrefix(x.Include, "#")])
				}
				return
			}
			if x.Match != "" || x.Begin != "" {
				x.prepare()
				consider(x.start, x)
				return
			}
			for _, y := range x.Patterns {
				walk(y)
			}
		}
		for _, r := range current.rule.Patterns {
			walk(r)
		}
		end := len(src)
		if best != nil {
			end = best.Index
		}
		for i := pos; i < end; i++ {
			colors[i] = current.color
		}
		if best == nil {
			break
		}
		pos = end + best.Length
		color := current.color
		var captures map[string]*pattern
		if hit == nil {
			captures = current.rule.EndCaptures
			if captures == nil {
				captures = current.rule.Captures
			}
			stack = stack[:len(stack)-1]
		} else {
			color = t.color(hit.Name, color)
			captures = hit.Captures
			if hit.Begin != "" {
				if hit.BeginCaptures != nil {
					captures = hit.BeginCaptures
				}
				stack = append(stack, scope{hit, t.color(hit.ContentName, color)})
			}
		}
		for i := end; i < pos; i++ {
			colors[i] = color
		}
		if len(captures) > 0 {
			for j, group := range best.Groups() {
				if rule := captures[strconv.Itoa(j)]; rule != nil && group.Length > 0 {
					if len(rule.Patterns) > 0 && depth < 5 {
						g.scanRange(src[:group.Index+group.Length], colors, t, scope{rule, t.color(rule.Name, color)}, group.Index, depth+1)
						continue
					}

					parent := current.rule.Name
					if hit != nil {
						parent = hit.Name
					}
					override := ""
					for _, key := range strings.Fields(parent) {
						if c := t.childColor(key, rule.Name); c != "" {
							override = c
						}
					}
					for k := group.Index; k < group.Index+group.Length; k++ {
						colors[k] = t.color(rule.Name, colors[k])
						if override != "" {
							colors[k] = override
						}
					}
				}
			}
		}
		if best.Length == 0 && hit != nil && hit.Begin == "" {
			return false
		}
	}
	return true
}
func highlight(name, line string, isDark bool) []ink {
	t := light()
	if isDark {
		t = dark()
	}
	if load := grammars()[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))]; load != nil && len(line) < 2048 {
		if spans := load().scan(line, t); spans != nil {
			return spans
		}
	}
	var spans []ink
	for _, token := range tokens(name, line) {
		color := t[""]
		for _, scope := range token.Scopes {
			key := strings.Split(scope, ".")[0]
			if alias := fallback[key]; alias != "" {
				key = alias
			}
			color = t.color(key, color)
		}
		spans = append(spans, ink{token.Text, color})
	}
	return spans
}

var fallback = map[string]string{"number": "constant.numeric", "literal": "constant.language", "title": "entity.name.function", "type": "support.type", "params": "variable.parameter", "built_in": "support.function"}

// A closing block by itself lacks the begin scope that a line-local
// TextMate scan needs. Carry the block punctuation scope across diff rows.
func highlightRow(f state.DiffFile, index int, isDark bool) []ink {
	line := expandTabs(f.Rows[index].Text)
	spans := highlight(f.Name, line, isDark)
	if len(spans) != 1 || strings.TrimSpace(line) != "}" {
		return spans
	}
	switch strings.ToLower(path.Ext(f.Name)) {
	case ".ts", ".tsx", ".js", ".jsx", ".go":
	default:
		return spans
	}
	t := light()
	if isDark {
		t = dark()
	}
	depth := 1
	for i := index - 1; i >= max(0, index-256); i-- {
		row := f.Rows[i]
		if row.Kind == "remove" && f.Rows[index].Kind == "add" || row.Kind == "add" && f.Rows[index].Kind == "remove" {
			continue
		}
		text := strings.TrimSpace(row.Text)
		if text == "}" {
			depth++
		}
		if !strings.HasSuffix(text, "{") {
			continue
		}
		depth--
		if depth == 0 {
			spans[0].Color = t.color("punctuation.definition.block", spans[0].Color)
			break
		}
	}
	return spans
}

func expandTabs(s string) string {
	if !strings.ContainsRune(s, '\t') {
		return s
	}
	var out strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			space := 2 - col%2
			out.WriteString(strings.Repeat(" ", space))
			col += space
		} else {
			out.WriteRune(r)
			col++
		}
	}
	return out.String()
}
