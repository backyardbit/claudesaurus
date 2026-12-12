// Package code renders highlighted source using the compiled lowlight common grammars.
package code

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	re "github.com/dlclark/regexp2"
)

type grammar struct {
	Aliases []string
	Classes map[string]string
	Fold    bool
	Modes   []mode
	once    sync.Once
	err     error
}
type mode struct {
	Relevance                                                                                                 float64
	Scores                                                                                                    map[string]int
	Scope, Begin, End, Keyword                                                                                string
	Words                                                                                                     map[string]string
	Contains                                                                                                  []int
	Starts                                                                                                    int
	Dot, First, Same, JSX, ExcludeBegin, ExcludeEnd, ReturnBegin, ReturnEnd, Skip, EndsParent, EndsWithParent bool
	BeginScope, EndScope                                                                                      map[string]any
	SubLanguage                                                                                               any
	begin, end, keyword                                                                                       *re.Regexp
}

var languages = sync.OnceValue(func() map[string]*grammar {
	var table map[string]*grammar
	if err := json.Unmarshal([]byte(grammars), &table); err != nil {
		panic(err)
	}
	for _, g := range table {
		for _, a := range g.Aliases {
			table[a] = g
		}
	}
	return table
})

func (g *grammar) compile() {
	flags := re.RegexOptions(re.ECMAScript | re.Multiline)
	if g.Fold {
		flags |= re.IgnoreCase
	}
	compile := func(s string) *re.Regexp {
		if s == "" {
			return nil
		}
		s = strings.NewReplacer(`\p{XID_Start}`, `\p{L}\p{Nl}`, `\p{XID_Continue}`, `[\p{L}\p{Nl}\p{Mn}\p{Mc}\p{Nd}\p{Pc}]`).Replace(s)
		r, err := re.Compile(s, flags)
		if err != nil {
			g.err = err
			return nil
		}
		r.MatchTimeout = 100 * time.Millisecond
		return r
	}
	for i := range g.Modes {
		m := &g.Modes[i]
		m.begin = compile(m.Begin)
		m.end = compile(m.End)
		m.keyword = compile(m.Keyword)
	}
}

// Token represents one leaf of the emitter tree. Scopes are outermost first.
type Token struct {
	Text   string
	Scopes []string
}
type frame struct {
	*mode
	delimiter string
}
type scanner struct {
	score float64
	hits  map[string]int
	*grammar
	source []rune
	stack  []frame
	scopes []string
	tokens []Token
	buf    strings.Builder
	depth  int
	// An unanchored child pattern need only search again once we pass
	// its previous match, even when a sibling won the preceding round.
	next   map[*re.Regexp]*re.Match
	failed bool
}

func Highlight(lang, source string) []Token { tokens, _ := highlight(lang, source, 0); return tokens }
func highlight(lang, source string, depth int) ([]Token, float64) {
	g := languages()[strings.ToLower(lang)]
	if g != nil && depth < 8 {
		g.once.Do(g.compile)
		s := scanner{grammar: g, hits: map[string]int{}, source: []rune(source), stack: []frame{{&g.Modes[0], ""}}, depth: depth, next: map[*re.Regexp]*re.Match{}}
		if g.err == nil && s.run() {
			return s.tokens, s.score
		}
	}
	return []Token{{Text: source}}, 0
}

func (s *scanner) emit(v, scope string) {
	if v == "" {
		return
	}
	scopes := append([]string(nil), s.scopes...)
	if scope != "" {
		scopes = append(scopes, scope)
	}
	s.tokens = append(s.tokens, Token{v, scopes})
}

func (s *scanner) alias(v string) string {
	if a := s.Classes[v]; a != "" {
		return a
	}
	return v
}

func (s *scanner) flush(m *mode) {
	v := s.buf.String()
	s.buf.Reset()
	if v == "" {
		return
	}
	if m.SubLanguage != nil {
		var tokens []Token
		var score float64
		lang, _ := m.SubLanguage.(string)
		if lang != "" && languages()[lang] != nil {
			tokens, score = highlight(lang, v, s.depth+1)
		} else if choices, ok := m.SubLanguage.([]any); ok {
			// Only XML's style and script modes request language detection.
			for _, candidate := range choices {
				name := candidate.(string)
				if languages()[name] == nil {
					continue
				}
				result, r := highlight(name, v, s.depth+1)
				if r > score {
					tokens, score, lang = result, r, name
				}
			}
		}
		if len(tokens) == 0 {
			s.emit(v, "")
			return
		}
		if m.Relevance > 0 {
			s.score += score
		}
		for _, t := range tokens {
			scopes := append(append([]string(nil), s.scopes...), "language:"+lang)
			s.tokens = append(s.tokens, Token{t.Text, append(scopes, t.Scopes...)})
		}
		return
	}
	if m.keyword == nil {
		s.emit(v, "")
		return
	}
	runes := []rune(v)
	at := 0
	for x, err := m.keyword.FindRunesMatch(runes); x != nil || err != nil; x, err = m.keyword.FindNextMatch(x) {
		if err != nil {
			s.failed = true
			return
		}
		key := x.String()
		if s.Fold {
			key = strings.ToLower(key)
		}
		if scope := m.Words[key]; scope != "" {
			s.hits[key]++
			if s.hits[key] <= 7 {
				weight, ok := m.Scores[key]
				if !ok {
					weight = 1
				}
				s.score += float64(weight)
			}
			if strings.HasPrefix(scope, "_") {
				s.emit(string(runes[at:x.Index]), "")
				at = x.Index
				continue
			}
			s.emit(string(runes[at:x.Index]), "")
			s.emit(x.String(), s.alias(scope))
			at = x.Index + x.Length
		}
	}
	s.emit(string(runes[at:]), "")
}

func (s *scanner) multi(scope map[string]any, x *re.Match, m *mode) {
	if wrap, ok := scope["_wrap"].(string); ok {
		s.emit(x.String(), s.alias(wrap))
		return
	}
	emit, _ := scope["_emit"].(map[string]any)
	for _, part := range x.Groups() {
		if emit[part.Name] != true {
			continue
		}
		if name, _ := scope[part.Name].(string); name != "" {
			s.emit(part.String(), s.alias(name))
		} else {
			s.buf.WriteString(part.String())
			s.flush(m)
		}
	}
}

func (s *scanner) find(r *re.Regexp, pos int) *re.Match {
	if r == nil {
		return nil
	}
	x, ok := s.next[r]
	if ok && (x == nil || x.Index >= pos) {
		return x
	}
	x, err := r.FindRunesMatchStartingAt(s.source, pos)
	if err != nil {
		s.failed = true
	}
	s.next[r] = x
	return x
}

func group(x *re.Match, i int) string {
	if g := x.GroupByNumber(i); g != nil {
		return g.String()
	}
	return ""
}

func (s *scanner) push(m *mode, x *re.Match) {
	if m.Scope != "" {
		s.scopes = append(s.scopes, s.alias(m.Scope))
	}
	if m.BeginScope != nil {
		s.buf.Reset()
		s.multi(m.BeginScope, x, s.stack[len(s.stack)-1].mode)
	}
	f := frame{mode: m}
	if m.Same {
		f.delimiter = group(x, 1)
		if f.delimiter == "" {
			f.delimiter = group(x, 2)
		}
	}
	s.stack = append(s.stack, f)
}

func (s *scanner) run() bool {
	pos := 0
	for steps := 0; steps < 1000+len(s.source)*8 && len(s.stack) < 256 && !s.failed; steps++ {
		top := len(s.stack) - 1
		m := s.stack[top].mode
		var best *re.Match
		var begin *mode
		end := top
		for _, id := range m.Contains {
			child := &s.Modes[id]
			x := s.find(child.begin, pos)
			for x != nil && (best == nil || x.Index < best.Index) {
				ignore := child.Dot && x.Index > 0 && s.source[x.Index-1] == '.' || child.First && x.Index != 0
				if child.JSX {
					tail := string(s.source[x.Index+x.Length:])
					ignore = strings.HasPrefix(tail, "<") || strings.HasPrefix(tail, ",") || strings.HasPrefix(tail, ">") && !strings.Contains(tail, "</"+strings.TrimPrefix(x.String(), "<")+">")
				}
				if !ignore {
					best = x
					begin = child
					break
				}
				if x.Index >= len(s.source) {
					break
				}
				x = s.find(child.begin, x.Index+1)
			}
			if best != nil && best.Index == pos {
				break
			}
		}
		for i := top; i > 0; i-- {
			f := s.stack[i]
			x := s.find(f.end, pos)
			for x != nil && f.Same && group(x, 1) != f.delimiter {
				if x.Index == len(s.source) {
					x = nil
					break
				}
				x = s.find(f.end, x.Index+1)
			}
			if x != nil && (best == nil || x.Index < best.Index) {
				best = x
				end = i
				begin = nil
			}
			if !f.EndsWithParent {
				break
			}
		}
		if best == nil {
			s.buf.WriteString(string(s.source[pos:]))
			s.flush(m)
			return !s.failed
		}
		s.buf.WriteString(string(s.source[pos:best.Index]))
		lex := best.String()
		pos = best.Index + best.Length
		if begin != nil {
			if begin.Skip || begin.ExcludeBegin {
				s.buf.WriteString(lex)
			}
			if !begin.Skip {
				s.flush(m)
				if !begin.ReturnBegin && !begin.ExcludeBegin {
					s.buf.WriteString(lex)
				}
			}
			s.push(begin, best)
			if begin.ReturnBegin {
				pos = best.Index
			}
			continue
		}
		switch {
		case m.EndScope != nil:
			s.flush(m)
			s.multi(m.EndScope, best, m)
		case m.Skip:
			s.buf.WriteString(lex)
		default:
			if !m.ReturnEnd && !m.ExcludeEnd {
				s.buf.WriteString(lex)
			}
			s.flush(m)
			if m.ExcludeEnd {
				s.buf.WriteString(lex)
			}
		}
		for end > 1 && s.stack[end].EndsParent {
			end--
		}
		starts := s.stack[end].Starts
		for _, f := range s.stack[end:] {
			if !f.Skip && f.SubLanguage == nil {
				s.score += f.Relevance
			}
			if f.Scope != "" {
				s.scopes = s.scopes[:len(s.scopes)-1]
			}
		}
		s.stack = s.stack[:end]
		if starts >= 0 {
			s.push(&s.Modes[starts], best)
		}
		if m.ReturnEnd {
			pos = best.Index
		}
	}
	return false
}
