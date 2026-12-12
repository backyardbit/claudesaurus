// Package pr implements the native pull request viewer.
package pr

import (
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
	"github.com/backyardbit/claudesaurus/go/internal/ui/widgets/code"
	"path"
	"strings"
)

// Row addresses source lines by index into File.Rows. A negative index
// is a blank cell. Context has both coordinates but only one source row.
type Row struct {
	Left, Right int
	Hidden      int
}
type Model struct {
	File     state.DiffFile
	Rows     []Row
	partners map[int]int
}

func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// Build pairs adjacent runs of removals/additions within a hunk. Complete
// source is optional and only used to reveal unchanged lines on demand.
func Build(f state.DiffFile, split bool, source string, revealed map[int]int) Model {
	m := Model{File: f, partners: map[int]int{}}
	m.File.Rows = nil
	src := lines(source)
	old, next := 1, 1
	context := func(n int) {
		show := min(n, revealed[next])
		for show > 0 && next <= len(src) {
			i := len(m.File.Rows)
			m.File.Rows = append(m.File.Rows, state.DiffRow{Kind: "context", OldLine: old, NewLine: next, Text: src[next-1]})
			m.Rows = append(m.Rows, Row{i, i, 0})
			old++
			next++
			n--
			show--
			if show == 0 {
				show = min(n, revealed[next])
			}
		}
		if n > 0 {
			m.Rows = append(m.Rows, Row{-1, -1, n})
			old += n
			next += n
		}
	}
	for i := 0; i < len(f.Rows); {
		r := f.Rows[i]
		if r.OldLine > old {
			context(r.OldLine - old)
		} else if r.NewLine > next {
			context(r.NewLine - next)
		}
		index := len(m.File.Rows)
		if r.Kind == "context" {
			m.File.Rows = append(m.File.Rows, r)
			m.Rows = append(m.Rows, Row{index, index, 0})
			old = r.OldLine + 1
			next = r.NewLine + 1
			i++
			continue
		}
		var left, right []int
		for i < len(f.Rows) {
			r = f.Rows[i]
			if r.Kind == "context" || r.OldLine > old || r.NewLine > next {
				break
			}
			j := len(m.File.Rows)
			m.File.Rows = append(m.File.Rows, r)
			if r.Kind == "remove" {
				left = append(left, j)
				old = r.OldLine + 1
			} else {
				right = append(right, j)
				next = r.NewLine + 1
			}
			i++
		}
		for k := 0; k < min(len(left), len(right)); k++ {
			m.partners[left[k]] = right[k]
			m.partners[right[k]] = left[k]
		}
		if !split {
			for _, j := range left {
				m.Rows = append(m.Rows, Row{j, -1, 0})
			}
			for _, j := range right {
				m.Rows = append(m.Rows, Row{-1, j, 0})
			}
			continue
		}
		for k := 0; k < max(len(left), len(right)); k++ {
			row := Row{-1, -1, 0}
			if k < len(left) {
				row.Left = left[k]
			}
			if k < len(right) {
				row.Right = right[k]
			}
			m.Rows = append(m.Rows, row)
		}
	}
	if len(src) >= next {
		context(len(src) - next + 1)
	}
	return m
}

// Window returns half-open row bounds, with a guard band on both sides.
func (m Model) Window(scroll, height, line int) (int, int) {
	line = max(1, line)
	n := len(m.Rows)
	return min(n, max(0, scroll/line-6)), min(n, max(0, (scroll+height+line-1)/line+6))
}
func tokens(name, s string) []code.Token {
	lang := strings.TrimPrefix(path.Ext(name), ".")
	if lang == "tsx" {
		lang = "ts"
	} else if lang == "jsx" {
		lang = "js"
	}
	return code.Highlight(lang, s)
}
