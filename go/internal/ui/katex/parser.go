package katex

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type parser struct {
	rest  string
	depth int
	err   error
}

// Layout takes the KaTeX font size (1.21 times the surrounding font).
func Layout(tex string, display bool, size float64, advance Advance) (Box, error) {
	if len(tex) > 65536 {
		return Box{}, fmt.Errorf("formula too long")
	}
	p := parser{rest: tex}
	s := style{root: size, level: 1, advance: advance}
	if display {
		s.level = 0
	}
	b := p.row(s, "")
	if p.peek() != "" {
		p.fail("unexpected delimiter")
	}
	return b, p.err
}

func (p *parser) fail(reason string) {
	if p.err == nil {
		p.err = fmt.Errorf("%s near %.32q", reason, p.rest)
	}
	p.rest = ""
}

func (p *parser) next() string {
	for {
		p.rest = strings.TrimLeftFunc(p.rest, unicode.IsSpace)
		if !strings.HasPrefix(p.rest, "%") {
			break
		}
		_, p.rest, _ = strings.Cut(p.rest, "\n")
	}
	src := p.rest
	if src == "" {
		return ""
	}
	_, n := utf8.DecodeRuneInString(src)
	if src[0] == '\\' && len(src) > 1 {
		if isAlpha(src[1]) {
			for n < len(src) && isAlpha(src[n]) {
				n++
			}
		} else {
			_, k := utf8.DecodeRuneInString(src[1:])
			n += k
		}
	}
	p.rest = src[n:]
	return src[:n]
}

func isAlpha(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

func (p *parser) peek() string { rest := p.rest; t := p.next(); p.rest = rest; return t }

func (p *parser) expect(token string) {
	if p.next() != token {
		p.fail("expected " + token)
	}
}

func (p *parser) raw() string {
	p.expect("{")
	body := p.rest
	depth := 1
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				p.rest = body[i+1:]
				return body[:i]
			}
		}
	}
	p.fail("missing }")
	return ""
}

func (p *parser) row(s style, stop string) Box {
	var parts []Box
	for {
		t := p.peek()
		if t == "" || t == stop || t == "}" || t == "&" || t == `\\` || t == `\end` || t == `\right` {
			break
		}
		switch t {
		case `\displaystyle`, `\textstyle`, `\scriptstyle`, `\scriptscriptstyle`:
			s.level = map[string]int{`\displaystyle`: 0, `\textstyle`: 1, `\scriptstyle`: 2, `\scriptscriptstyle`: 3}[p.next()]
			continue
		}
		a := p.atom(s)
		var sub, sup Box
		var low, high bool
	scripts:
		for {
			switch p.peek() {
			case `\limits`:
				p.next()
				a.limits = true
			case `\nolimits`:
				p.next()
				a.limits = false
			case "_":
				p.next()
				if low {
					p.fail("double subscript")
				}
				sub = p.atom(s.script(true))
				low = true
			case "^":
				p.next()
				if high {
					p.fail("double superscript")
				}
				sup = p.atom(s.script(false))
				high = true
			case "'":
				p.next()
				sup.place(s.script(false).symbol(`\prime`), sup.Width, 0)
				high = true
			default:
				break scripts
			}
		}
		if low || high {
			a = s.scripts(a, sub, sup, low, high)
		}
		parts = append(parts, a)
	}
	return s.row(parts)
}

var fonts = map[string]string{`\mathbb`: "AMS-Regular", `\mathbf`: "Main-Bold", `\mathrm`: "Main-Regular", `\mathit`: "Main-Italic", `\mathcal`: "Caligraphic-Regular", `\mathfrak`: "Fraktur-Regular", `\mathsf`: "SansSerif-Regular", `\mathtt`: "Typewriter-Regular", `\boldsymbol`: "Math-BoldItalic", `\mathscr`: "Script-Regular"}
var spaces = map[string]float64{`\,`: 3, `\:`: 4, `\;`: 5, `\!`: -3, `\quad`: 18, `\qquad`: 36, `\ `: 4.5, "~": 4.5, `\enspace`: 9}
var accents = map[string]string{`\hat`: "^", `\tilde`: "~", `\bar`: "ˉ", `\dot`: "˙", `\ddot`: "¨", `\vec`: "→", `\widehat`: "^", `\widetilde`: "~", `\check`: "ˇ", `\breve`: "˘"}

func (p *parser) atom(s style) Box {
	if p.depth >= 128 {
		p.fail("formula nested too deeply")
		return Box{}
	}
	p.depth++
	defer func() { p.depth-- }()
	t := p.next()
	if f, ok := fonts[t]; ok {
		s.font = f
		b := p.atom(s)
		if len(b.Marks) == 1 && b.Marks[0].Font != "" {
			for _, r := range b.Marks[0].Text {
				b.italic = css(s.em(), metrics[b.Marks[0].Font][int(r)][2])
			}
		}
		return b
	}
	if mu, ok := spaces[t]; ok {
		if mu <= 5 {
			mu *= s.metric(1, 1.171, 1.472) / s.em()
		}
		return Box{class: "space", Width: css(s.em(), mu/18)}
	}
	if c, ok := accents[t]; ok {
		s.cramped = true
		a := p.atom(s)
		accent := s.glyph("Main-Regular", c, "ord")
		w := a.Width
		width := metrics["Main-Regular"][int([]rune(c)[0])][4]
		if t == `\vec` {
			width = .471
			accent = Box{Height: .714 * s.em(), Marks: []Mark{{Path: paths[714], ViewHeight: 714, Size: s.em(), Width: width * s.em(), Height: .714 * s.em(), Y: -.714 * s.em()}}}
		}
		a.place(accent, lu(w/2)+css(s.em(), a.skew/s.em()-width/2), -max(0, a.Height-.431*s.em())-accent.Depth)
		a.Width = w
		return a.nested()
	}
	switch t {
	case "", "}", "^", "_":
		p.fail("expected atom")
		return Box{}
	case "{":
		b := p.row(s, "}")
		p.expect("}")
		return b
	case `\text`, `\textrm`, `\textbf`, `\textit`, `\mbox`, `\operatorname`:
		f := "Main-Regular"
		if t == `\textbf` {
			f = "Main-Bold"
		} else if t == `\textit` {
			f = "Main-Italic"
		}
		a := s.glyph(f, p.raw(), "ord")
		if t == `\operatorname` {
			a.class = "op"
		}
		return a
	case `\lim`, `\max`, `\min`, `\sup`, `\inf`, `\sin`, `\cos`, `\tan`, `\cot`, `\arctan`, `\log`, `\ln`, `\exp`, `\det`, `\gcd`, `\sec`, `\csc`, `\sinh`, `\cosh`, `\tanh`, `\arcsin`, `\arccos`:
		a := Box{class: "op"}
		// In tight styles KaTeX emits separate inner spans. In text
		// style the italic correction after g interrupts the text run.
		sep := "g"
		if s.level >= 2 {
			sep = ""
		}
		for _, part := range strings.SplitAfter(t[1:], sep) {
			if part != "" {
				a.place(s.glyph("Main-Regular", part, "op"), a.Width, 0)
			}
		}
		a.limits = strings.Contains(" lim max min sup inf det gcd ", " "+t[1:]+" ")
		return a
	case `\frac`, `\dfrac`, `\tfrac`, `\binom`, `\dbinom`, `\tbinom`:
		if t[1] == 'd' {
			s.level = 0
		} else if t[1] == 't' {
			s.level = 1
		}
		small := s
		small.level = min(3, s.level+1)
		num := p.atom(small)
		small.cramped = true
		return s.fraction(num, p.atom(small), strings.HasSuffix(t, "frac"))
	case `\sqrt`:
		var index Box
		if p.peek() == "[" {
			p.next()
			small := s
			small.level = 3
			index = p.row(small, "]")
			p.expect("]")
		}
		s.cramped = true
		return s.radical(p.atom(s), index)
	case `\overline`, `\underline`:
		a := p.atom(s)
		y := -a.Height - 4*s.rule()
		if t == `\underline` {
			y = a.Depth + 3*s.rule()
		}
		a.line(0, y, a.Width, s.rule())
		return a.nested()
	case `\left`:
		l := p.next()
		a := p.row(s, `\right`)
		p.expect(`\right`)
		return s.delimit(l, a, p.next())
	case `\begin`:
		return p.environment(s)
	case `\ne`, `\neq`:
		a := s.symbol("=")
		a.place(s.symbol(`\not`), 0, 0)
		return a
	case `\colon`:
		a := Box{class: "ord"}
		a.place(s.glyph("Main-Regular", ":", "ord"), css(s.em(), 2./18), 0)
		a.Width += css(s.em(), 6./18)
		return a
	case `\to`:
		t = `\rightarrow`
	case `\gets`:
		t = `\leftarrow`
	case `\le`:
		t = `\leq`
	case `\ge`:
		t = `\geq`
	case `\iff`:
		t = `\Longleftrightarrow`
	case `\implies`:
		t = `\Longrightarrow`
	}
	if _, ok := symbols[t]; !ok && strings.HasPrefix(t, `\`) {
		p.fail("unknown command " + t)
		return Box{}
	}
	return s.symbol(t)
}

func (p *parser) environment(s style) Box {
	name := p.raw()
	align := ""
	cell := s
	cell.level = 1
	switch name {
	case "array":
		align = strings.ReplaceAll(p.raw(), "|", "")
	case "aligned", "align", "align*", "gathered":
		cell.level = 0
		align = strings.Repeat("rl", 16)
	case "cases":
		align = "ll"
	case "matrix", "pmatrix", "bmatrix", "Bmatrix", "vmatrix", "Vmatrix":
	default:
		p.fail("unknown environment " + name)
		return Box{}
	}
	rows := [][]Box{{}}
	for {
		i := len(rows) - 1
		if cell.level == 0 && len(rows[i])%2 == 1 {
			p.rest = "{}" + p.rest
		}
		rows[i] = append(rows[i], p.row(cell, ""))
		switch p.next() {
		case "&":
			continue
		case `\\`:
			if p.peek() != `\end` {
				rows = append(rows, []Box{})
				continue
			}
			p.next()
		case `\end`:
		default:
			p.fail("unclosed environment")
			return Box{}
		}
		break
	}
	if p.raw() != name {
		p.fail("unmatched environment")
	}
	b := s.matrix(rows, align, name)
	if name == "array" {
		pad := css(s.root, .5)
		outer := Box{class: "ord"}
		outer.place(b, pad, 0)
		outer.Width += pad
		b = outer
	}
	if pair, ok := map[string][2]string{"pmatrix": {"(", ")"}, "bmatrix": {"[", "]"}, "Bmatrix": {"{", "}"}, "vmatrix": {"|", "|"}, "Vmatrix": {"∥", "∥"}, "cases": {"{", "."}}[name]; ok {
		return s.delimit(pair[0], b, pair[1])
	}
	return b
}
