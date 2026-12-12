package state

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/pr"
	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

type DiffFile struct {
	Name, OldPath, Kind, Key string
	Rows                     []DiffRow
	Added, Removed           int
	Folded                   bool
	Threads                  []pr.ReviewThread
	Pending                  []PendingReview
}

var (
	hunk      = rx(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)
	gitFile   = rx(`^diff --git a/(.+) b/(.+)$`)
	generated = rx(`(?:^|/)(?:__snapshots__|__generated__|dist|build|vendor)/|(?:^|/)(?:pnpm-lock\.yaml|yarn\.lock|package-lock\.json|bun\.lockb|Cargo\.lock|go\.sum|composer\.lock|Gemfile\.lock)$|\.(?:snap|min\.js|min\.css)$|\.generated\.[^/]*$`)
	testPath  = rx(`(?:^|/)(?:__tests__|tests|test)/|\.(?:test|spec)\.[^/]*$`)
	moduleExt = rx(`\.(?:[cm]?[jt]s|[jt]sx)$`)
	imports   = rx(`(?:\bfrom|\bimport|\brequire\s*\()\s*\(?\s*["']([^"']+)["']`)
	testExt   = rx(`\.(?:test|spec)\..*$`)
)

func patchPath(s string) string {
	s, _, _ = strings.Cut(s, "\t")
	if name, e := strconv.Unquote(s); e == nil {
		s = name
	}
	if strings.HasPrefix(s, "a/") || strings.HasPrefix(s, "b/") {
		return s[2:]
	}
	if s == "/dev/null" {
		return ""
	}
	return s
}

// ParsePatch keeps one file per patch occurrence and both original line numbers.
func ParsePatch(patch string) []DiffFile {
	var files []DiffFile
	var f *DiffFile
	old, next := 0, 0
	inside, git := false, false
	lines := strings.Split(strings.TrimSuffix(patch, "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSuffix(lines[i], "\r")
		if strings.HasPrefix(l, "diff --git ") {
			git = true
			inside = false
			files = append(files, DiffFile{})
			f = &files[len(files)-1]
			if m := gitFile.FindStringSubmatch(l); m != nil {
				f.OldPath = m[1]
				f.Name = m[2]
			}
			continue
		}
		if (!git || !inside) && strings.HasPrefix(l, "--- ") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "+++ ") {
			if !git {
				files = append(files, DiffFile{})
				f = &files[len(files)-1]
			}
			f.OldPath = patchPath(l[4:])
			i++
			f.Name = patchPath(strings.TrimSuffix(lines[i][4:], "\r"))
			inside = false
			continue
		}
		if f == nil {
			continue
		}
		if m := hunk.FindStringSubmatch(l); m != nil {
			old, next = count(m[1]), count(m[3])
			inside = true
			continue
		}
		if !inside {
			if strings.HasPrefix(l, "rename from ") {
				f.OldPath = l[12:]
			} else if strings.HasPrefix(l, "rename to ") {
				f.Name = l[10:]
			}
			continue
		}
		if l == "" {
			continue
		}
		r := DiffRow{Text: l[1:]}
		switch l[0] {
		case '+':
			r.Kind = "add"
			r.NewLine = next
			next++
			f.Added++
		case '-':
			r.Kind = "remove"
			r.OldLine = old
			old++
			f.Removed++
		case ' ':
			r.Kind = "context"
			r.OldLine = old
			r.NewLine = next
			old++
			next++
		default:
			continue
		}
		f.Rows = append(f.Rows, r)
	}
	for i := range files {
		f := &files[i]
		switch {
		case f.Name == "":
			f.Kind = "deleted"
			f.Name = f.OldPath
		case f.OldPath == "":
			f.Kind = "new"
			f.OldPath = f.Name
		case f.Name == f.OldPath:
			f.Kind = "change"
		case len(f.Rows) == 0:
			f.Kind = "rename-pure"
		default:
			f.Kind = "rename-changed"
		}
		f.Key = fmt.Sprintf("%d:%s", i, f.Name)
	}
	return slices.DeleteFunc(files, func(f DiffFile) bool { return f.Name == "" })
}

func DiffFileTier(s string) string {
	if generated.MatchString(s) {
		return "generated"
	}
	if testPath.MatchString(s) {
		return "test"
	}
	return "source"
}

func stripExt(s string) string { return strings.TrimSuffix(s, path.Ext(s)) }
func base(s string) string     { return stripExt(path.Base(s)) }
func OrderDiffFiles(files []DiffFile) []DiffFile {
	by := map[string][]DiffFile{}
	mods, names := map[string]string{}, map[string]string{}
	var src, tests, gen []string
	for _, f := range files {
		k := f.Name
		by[k] = append(by[k], f)
		if len(by[k]) > 1 {
			continue
		}
		switch DiffFileTier(k) {
		case "generated":
			gen = append(gen, k)
		case "test":
			tests = append(tests, k)
		default:
			src = append(src, k)
			mods[stripExt(k)] = k
			b := base(k)
			if _, ok := names[b]; ok {
				names[b] = ""
			} else {
				names[b] = k
			}
		}
	}
	deps := map[string][]string{}
	left := map[string]bool{}
	for _, k := range src {
		left[k] = true
		for _, f := range by[k] {
			for _, l := range f.Rows {
				for _, m := range imports.FindAllStringSubmatch(l.Text, -1) {
					spec := m[1]
					if strings.HasPrefix(spec, ".") {
						spec = strings.TrimPrefix(path.Join("/", path.Dir(k), spec), "/")
					}
					spec = moduleExt.ReplaceAllString(spec, "")
					if target := cmp.Or(mods[spec], mods[spec+"/index"], names[base(spec)]); target != "" && target != k {
						deps[k] = append(deps[k], target)
					}
				}
			}
		}
	}
	alpha := func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	}
	slices.SortFunc(src, alpha)
	slices.SortFunc(gen, alpha)
	pos := map[string]int{}
	var out []DiffFile
	for len(left) > 0 {
		next := ""
		for _, k := range src {
			if !left[k] {
				continue
			}
			next = cmp.Or(next, k)
			if !slices.ContainsFunc(deps[k], func(d string) bool { return left[d] }) {
				next = k
				break
			}
		}
		delete(left, next)
		b := base(next)
		if pos[b] == 0 {
			pos[b] = len(out) + 1
		}
		out = append(out, by[next]...)
	}
	idx := func(s string) int { return cmp.Or(pos[base(testExt.ReplaceAllString(path.Base(s), ""))], len(files)+1) }
	slices.SortFunc(tests, func(a, b string) int { return cmp.Or(cmp.Compare(idx(a), idx(b)), alpha(a, b)) })
	for _, k := range append(tests, gen...) {
		out = append(out, by[k]...)
	}
	return out
}

type LineRange struct {
	Start, End    int
	Side, EndSide string
}

func (f DiffFile) find(n int, side string) int {
	if n <= 0 {
		return -1
	}
	left := side == "left" || side == "deletions"
	for range 2 {
		for i, r := range f.Rows {
			if left && r.OldLine == n || !left && r.NewLine == n {
				return i
			}
		}
		left = !left
	}
	return -1
}

func (f DiffFile) Position(n int, side string) *pr.ReviewPosition {
	i := f.find(n, side)
	if i < 0 {
		return nil
	}
	r := f.Rows[i]
	v := pr.ReviewPosition{OldLine: r.OldLine, NewLine: r.NewLine}
	switch r.Kind {
	case "add":
		v.Kind = "added"
	case "remove":
		v.Kind = "deleted"
	default:
		v.Kind = "context"
		v.Side = "right"
		if side == "deletions" || side == "left" {
			v.Side = "left"
		}
	}
	return &v
}

func (f DiffFile) Excerpt(sel LineRange) string {
	a, b := f.find(sel.Start, sel.Side), f.find(sel.End, cmp.Or(sel.EndSide, sel.Side))
	if a < 0 || b < 0 {
		return ""
	}
	var lines []string
	old, next, n, m := 0, 0, 0, 0
	for _, r := range f.Rows[min(a, b) : max(a, b)+1] {
		if r.OldLine != 0 {
			old = cmp.Or(old, r.OldLine)
			n++
		}
		if r.NewLine != 0 {
			next = cmp.Or(next, r.NewLine)
			m++
		}
		lines = append(lines, map[string]string{"context": " ", "add": "+", "remove": "-"}[r.Kind]+r.Text)
	}
	return fmt.Sprintf("@@ -%d,%d +%d,%d @@\n%s", old, n, next, m, strings.Join(lines, "\n"))
}

func (f DiffFile) Draft(sel LineRange, body string) *pr.ReviewCommentDraft {
	pos := f.Position(sel.End, cmp.Or(sel.EndSide, sel.Side))
	if pos == nil {
		return nil
	}
	d := pr.ReviewCommentDraft{Path: f.Name, Position: *pos, Body: strings.TrimSpace(body)}
	if f.OldPath != f.Name {
		d.OldPath = p.Ptr(f.OldPath)
	}
	return &d
}
