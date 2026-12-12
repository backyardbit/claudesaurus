package state

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

type Summary struct {
	Icon, Label, Detail, Badge string
	Mono                       bool
}

var guardian = rx(`^Status: (In progress|Approved|Denied|Aborted|Timed out)\r?\nAction: (.+)`)
var pageFile = rx(`(?i)\.(html?|svg)$`)

func (t *Tool) File() string {
	if path := first(t.Input.FilePath, t.Input.NotebookPath); path != nil {
		return *path
	}
	if len(t.Locations) > 0 {
		return t.Locations[0].Path
	}
	for _, c := range t.Content {
		if c.Type == "diff" {
			return c.Path
		}
	}
	return ""
}

func (t *Tool) WrittenPage() *string {
	if t.ToolName == "Write" && pageFile.MatchString(value(t.Input.FilePath)) {
		return t.Input.Content
	}
	return nil
}

func (t *Tool) isEdit() bool {
	return t.Kind == "edit" || slices.ContainsFunc(t.Content, func(c ToolContent) bool { return c.Type == "diff" })
}

func (t *Tool) isCommand() bool {
	return t.ToolName == "Bash" || t.Kind == "execute" && t.Input.Command != nil
}

func (t *Tool) ShowsChildren() bool {
	return !t.isEdit() && t.ToolName != "Bash" && len(t.Children) > 0
}

func (t *Tool) Summary() Summary {
	if strings.HasPrefix(t.ID, "guardian_assessment:") {
		for _, text := range t.Texts() {
			if m := guardian.FindStringSubmatch(text); m != nil && strings.TrimSpace(m[2]) != "" {
				label := m[1]
				if label == "In progress" {
					label = "Reviewing"
				}
				return Summary{"Shield", label, strings.TrimSpace(m[2]), "", true}
			}
		}
	}
	i := t.Input
	file := Basename(value(first(i.FilePath, i.NotebookPath)))
	switch t.ToolName {
	case "Read":
		return Summary{"FileText", "Read", file, "", true}
	case "Write":
		return Summary{"FilePlus", "Write", file, "", true}
	case "Edit", "MultiEdit", "NotebookEdit":
		return Summary{"Pencil", "Edit", file, "", true}
	case "Grep":
		return Summary{"Search", "Search", "“" + value(i.Pattern) + "”", "", true}
	case "Glob":
		return Summary{"Search", "Find", value(i.Pattern), "", true}
	case "WebFetch":
		return Summary{"Globe", "Fetch", value(i.URL), "", true}
	case "WebSearch":
		return Summary{"Globe", "Web search", value(i.Query), "", false}
	case "Task", "Agent":
		return Summary{"Bot", "Agent", value(first(i.Description, &t.Title)), value(i.SubagentType), false}
	case "Skill":
		return Summary{"Sparkles", "Skill", value(first(i.Skill, &t.Title)), "", false}
	case "TodoWrite":
		detail := ""
		if i.Todos != nil {
			n := 0
			for _, a := range i.Todos {
				if value(a.Status) == "completed" {
					n++
				}
			}
			detail = fmt.Sprintf("%d/%d", n, len(i.Todos))
		}
		return Summary{"ListTodo", "Todo", detail, "", false}
	}
	if t.isCommand() {
		label := "Shell"
		if t.ToolName == "Bash" {
			label = "Bash"
		}
		cmd, _, _ := strings.Cut(value(i.Command), "\n")
		return Summary{"SquareTerminal", label, value(first(i.Description, &cmd)), "", value(i.Description) == ""}
	}
	file = Basename(t.File())
	switch {
	case t.Kind == "read" && file != "":
		return Summary{"FileText", "Read", file, "", true}
	case t.Kind == "edit" && file != "":
		return Summary{"Pencil", "Edit", file, "", true}
	case t.Kind == "search":
		return Summary{"Search", "Search", value(first(i.Pattern, i.Query, &t.Title)), "", false}
	case t.Kind == "fetch":
		return Summary{"Globe", "Fetch", value(first(i.URL, i.Query, &t.Title)), "", false}
	}
	return Summary{"Wrench", cmp.Or(t.ToolName, "Tool"), t.Title, "", false}
}

type DiffRow struct {
	Kind, Text       string
	OldLine, NewLine int
}

type Edits struct{ Added, Removed, Files int }

type toolDiff struct {
	rows  []DiffRow
	stats Edits
}

func (t *Tool) Diff() ([]DiffRow, Edits) {
	if t.diff != nil {
		return t.diff.rows, t.diff.stats
	}
	var rows []DiffRow
	var e Edits
	if !t.isEdit() {
		return nil, e
	}
	old, next := 1, 1
	push := func(marker, text string) {
		r := DiffRow{Text: text}
		switch marker {
		case "+":
			r.Kind = "add"
			r.NewLine = next
			next++
			e.Added++
		case "-":
			r.Kind = "remove"
			r.OldLine = old
			old++
			e.Removed++
		default:
			r.Kind = "context"
			r.OldLine = old
			r.NewLine = next
			old++
			next++
		}
		rows = append(rows, r)
	}
	patch := value(t.Response).StructuredPatch
	for _, h := range patch {
		old, next = int(h.OldStart), int(h.NewStart)
		for _, l := range h.Lines {
			n := min(1, len(l))
			push(l[:n], l[n:])
		}
	}
	if len(patch) == 0 {
		for _, c := range t.Content {
			if c.Type == "diff" {
				old, next = 1, 1
				lineDiff(splitLines(value(c.OldText)), splitLines(c.NewText), push)
			}
		}
	}
	t.diff = &toolDiff{rows, e}
	return rows, e
}

func splitLines(s string) []string {
	a := strings.SplitAfter(s, "\n")
	if a[len(a)-1] == "" {
		return a[:len(a)-1]
	}
	return a
}

// Bisect the longest common subsequence, retaining only one row of scores.
func scores(a, b []string, reverse bool) []int {
	r := make([]int, len(b)+1)
	for i := range a {
		diag := 0
		for j := range b {
			x, y := i, j
			if reverse {
				x, y = len(a)-1-i, len(b)-1-j
			}
			prev := r[j+1]
			if a[x] == b[y] {
				r[j+1] = diag + 1
			} else {
				r[j+1] = max(r[j+1], r[j])
			}
			diag = prev
		}
	}
	return r
}

func linearDiff(a, b []string, push func(string, string)) {
	emit := func(mark, s string) { push(mark, strings.TrimSuffix(s, "\n")) }
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		emit(" ", a[0])
		a, b = a[1:], b[1:]
	}
	n := 0
	for n < len(a) && n < len(b) && a[len(a)-n-1] == b[len(b)-n-1] {
		n++
	}
	tail := a[len(a)-n:]
	a, b = a[:len(a)-n], b[:len(b)-n]
	if len(b) == 0 {
		for _, s := range a {
			emit("-", s)
		}
	} else if len(a) <= 1 {
		idx := -1
		if len(a) == 1 {
			idx = slices.Index(b, a[0])
			if idx < 0 {
				emit("-", a[0])
			}
		}
		for j, l := range b {
			if j == idx {
				emit(" ", l)
			} else {
				emit("+", l)
			}
		}
	} else {
		i := len(a) / 2
		left, right := scores(a[:i], b, false), scores(a[i:], b, true)
		best, k := 0, 0
		for j, x := range left {
			if score := x + right[len(b)-j]; score > best {
				best, k = score, j
			}
		}
		linearDiff(a[:i], b[:k], push)
		linearDiff(a[i:], b[k:], push)
	}
	for _, l := range tail {
		emit(" ", l)
	}
}

type Output struct {
	Text   string
	Hidden int
}

var ansi = rx("\x1b\\[[\\d;]*m")

func output(text string, more bool) Output {
	lines := strings.Split(strings.TrimSuffix(ansi.ReplaceAllString(text, ""), "\n"), "\n")
	n := len(lines)
	if !more {
		n = min(8, n)
	}
	return Output{strings.Join(lines[:n], "\n"), len(lines) - n}
}

type ToolView struct {
	Summary
	Active, Failed, Expanded, Disabled, Preview bool
	Page                                        *string
	Diff                                        []DiffRow
	Hidden                                      int
	Edits                                       Edits
	Meta, Duration, Command, Proposal           string
	Input, Stdout, Stderr                       Output
}

var strip = rx("(?s)^```[a-z]*\n(.*?)\n?```\\s*$")

func (s *State) ToolView(t *Tool, holds bool, open Expansion) ToolView {
	active := !t.Settled()
	v := ToolView{Summary: t.Summary(), Active: active, Failed: t.Status == "failed"}
	text := strings.Join(t.Texts(), "\n")
	if t.Kind == "switch_mode" {
		v.Proposal = strings.TrimSpace(text)
	}
	v.Expanded = open["tool:"+t.ID] || holds && v.Proposal == ""
	if m := strip.FindStringSubmatch(strings.TrimSpace(text)); m != nil {
		text = m[1]
	}
	text = value(first(t.Output, &text))
	r := value(t.Response)
	var stdout, stderr string
	switch {
	case t.isEdit():
		v.Diff, v.Edits = t.Diff()
		if !active {
			v.Page = t.WrittenPage()
		}
		v.Preview = v.Page != nil && open["preview:"+t.ID]
		v.Disabled = len(v.Diff) == 0 && !v.Preview
		if !open["diff:"+t.ID] && len(v.Diff) > 16 {
			v.Hidden = len(v.Diff) - 16
			v.Diff = v.Diff[:16]
		}
	case t.isCommand():
		v.Command = value(t.Input.Command)
		if r.Stdout != nil || r.Stderr != nil {
			stdout, stderr = value(r.Stdout), value(r.Stderr)
		} else if !active {
			if v.Failed {
				stderr = text
			} else {
				stdout = text
			}
		}
		if !active && t.EndedAt != nil {
			if v.Failed {
				v.Meta = "Failed"
			}
			if ms := *t.EndedAt - t.StartedAt; t.Timed && ms >= 10 {
				v.Duration = FormatDuration(ms)
			}
		}
		for _, c := range s.Background {
			if c.ID != t.ID {
				continue
			}
			v.Duration = ""
			if c.EndedAt != nil {
				v.Meta = "Ran in the background · " + FormatDuration(*c.EndedAt-c.StartedAt)
			} else {
				v.Active = true
				v.Meta = "In the background"
				if c.Awaited {
					v.Meta = "Waiting on it"
				}
			}
			break
		}
	case v.Proposal != "":
	case len(t.Children) > 0:
		v.Meta = fmt.Sprintf("%d steps", len(t.Children))
	default:
		if r.NumFiles != nil {
			v.Meta = fmt.Sprintf("%g file%s", *r.NumFiles, plural(int(*r.NumFiles)))
		} else if r.NumLines != nil {
			v.Meta = fmt.Sprintf("%g line%s", *r.NumLines, plural(int(*r.NumLines)))
		}
		switch t.ToolName {
		case "Read", "Grep", "Glob", "WebFetch", "WebSearch", "TodoWrite", "Skill":
		default:
			var b bytes.Buffer
			if json.Indent(&b, t.RawInput, "", "  ") == nil && b.String() != "{}" {
				v.Input = output(b.String(), open["input:"+t.ID])
			}
		}
		if v.Failed {
			stderr = text
		} else {
			stdout = text
		}
		v.Disabled = text == "" && v.Input.Text == ""
	}
	v.Stdout = output(stdout, open["stdout:"+t.ID])
	v.Stderr = output(stderr, open["stderr:"+t.ID])
	return v
}

// Like diffLines, prefer removing when both paths reach the same old
// position. Keep diagonal frontiers for backtracking only up to 4 MiB.
func lineDiff(a, b []string, push func(string, string)) {
	emit := func(mark, s string) { push(mark, strings.TrimSuffix(s, "\n")) }
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		linearDiff(a, b, push)
		return
	}
	i := 0
	for i < n && i < m && a[i] == b[i] {
		i++
	}
	if i == n && i == m {
		for _, s := range a {
			emit(" ", s)
		}
		return
	}
	trace := [][]int{{i}}
	// Index j of frontier d has diagonal x-y = 2*j-d.
	parent := func(prev []int, j, k int) (int, bool) {
		del, add := -1, -1
		if j > 0 && prev[j-1] < n {
			del = prev[j-1]
		}
		if j < len(prev) && prev[j] >= 0 && prev[j]-k-1 < m {
			add = prev[j]
		}
		if add > del {
			return add, true
		}
		return del, false
	}
	for d := 1; d <= min(n+m, 1000); d++ {
		curr := make([]int, d+1)
		for j := range curr {
			k := 2*j - d
			x, insert := parent(trace[d-1], j, k)
			if x < 0 {
				curr[j] = -1
				continue
			}
			if !insert {
				x++
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			curr[j] = x
			if x != n || y != m {
				continue
			}
			type edit struct {
				x      int
				insert bool
			}
			edits := make([]edit, d)
			for step := d; step > 0; step-- {
				k = x - y
				x, insert = parent(trace[step-1], (step+k)/2, k)
				y = x - k + 1
				if insert {
					y -= 2
				}
				edits[step-1] = edit{x, insert}
			}
			x, y = 0, 0
			for _, e := range edits {
				for x < e.x {
					emit(" ", a[x])
					x++
					y++
				}
				if e.insert {
					emit("+", b[y])
					y++
				} else {
					emit("-", a[x])
					x++
				}
			}
			for _, s := range a[x:] {
				emit(" ", s)
			}
			return
		}
		trace = append(trace, curr)
	}
	linearDiff(a, b, push)
}
